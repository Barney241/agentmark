package fakeanthropic

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	KindInjectionConfirm = "injection_confirm"
	upstreamTimeout      = 3 * time.Minute
)

var callKinds = []string{"quality", "process", "correctness"}

var recordedName = regexp.MustCompile(`^([a-z_]+)-(\d+)\.json$`)

func KindOf(system string) string {
	for _, kind := range callKinds {
		if strings.Contains(system, "Call: "+kind) {
			return kind
		}
	}
	return KindInjectionConfirm
}

type Set struct {
	Marker string
	Dir    string
}

type replySet struct {
	marker  string
	replies map[string][][]byte
}

type Call struct {
	Task   string
	Kind   string
	Status int
}

type Server struct {
	URL      string
	server   *httptest.Server
	mu       sync.Mutex
	calls    []Call
	served   map[string]int
	sets     []replySet
	upstream string
	record   string
	client   *http.Client
}

func Replay(sets []Set) (*Server, error) {
	server := &Server{}
	for _, set := range sets {
		replies, err := loadReplies(set.Dir)
		if err != nil {
			return nil, err
		}
		if len(replies) == 0 {
			return nil, fmt.Errorf("no recorded judge responses in %s", set.Dir)
		}
		server.sets = append(server.sets, replySet{marker: set.Marker, replies: replies})
	}
	if len(server.sets) == 0 {
		return nil, errors.New("no judge reply sets")
	}
	return start(server), nil
}

func Record(upstream, dir string) (*Server, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return start(&Server{upstream: strings.TrimRight(upstream, "/"), record: dir, client: &http.Client{Timeout: upstreamTimeout}}), nil
}

func start(s *Server) *Server {
	s.served = map[string]int{}
	s.server = httptest.NewServer(http.HandlerFunc(s.serve))
	s.URL = s.server.URL
	return s
}

func (s *Server) Close() { s.server.Close() }

func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

func loadReplies(dir string) (map[string][][]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	type numbered struct {
		n    int
		body []byte
	}
	byKind := map[string][]numbered{}
	for _, entry := range entries {
		match := recordedName.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		n, _ := strconv.Atoi(match[2])
		byKind[match[1]] = append(byKind[match[1]], numbered{n: n, body: body})
	}
	replies := map[string][][]byte{}
	for kind, list := range byKind {
		sort.Slice(list, func(i, j int) bool { return list[i].n < list[j].n })
		for _, item := range list {
			replies[kind] = append(replies[kind], item.body)
		}
	}
	return replies, nil
}

type textBlock struct {
	Text string `json:"text"`
}

func systemText(raw []byte) string {
	var body struct {
		System json.RawMessage `json:"system"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return ""
	}
	var blocks []textBlock
	if json.Unmarshal(body.System, &blocks) == nil {
		var out strings.Builder
		for _, block := range blocks {
			out.WriteString(block.Text + "\n")
		}
		return out.String()
	}
	var plain string
	_ = json.Unmarshal(body.System, &plain)
	return plain
}

func (s *Server) pick(system, body, kind string) (int, error) {
	if len(s.sets) == 1 {
		return 0, nil
	}
	for _, text := range []string{system, body} {
		for i, set := range s.sets {
			if set.marker != "" && strings.Contains(text, set.marker) {
				return i, nil
			}
		}
	}
	var holders []int
	for i, set := range s.sets {
		if len(set.replies[kind]) > 0 {
			holders = append(holders, i)
		}
	}
	if len(holders) == 1 {
		return holders[0], nil
	}
	return 0, errors.New("no recorded task matches the judge request")
}

func errorBody(kind, message string) []byte {
	raw, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]string{"type": kind, "message": message}})
	return raw
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	w.Header().Set("Content-Type", "application/json")
	if err != nil || r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/messages") {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write(errorBody("invalid_request_error", "unexpected request "+r.Method+" "+r.URL.Path))
		return
	}
	system := systemText(raw)
	kind := KindOf(system)
	status, reply, task := s.answer(r, raw, system, kind)
	s.mu.Lock()
	s.calls = append(s.calls, Call{Task: task, Kind: kind, Status: status})
	s.mu.Unlock()
	w.WriteHeader(status)
	_, _ = w.Write(reply)
}

func (s *Server) next(key string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.served[key]
	s.served[key] = n + 1
	return n
}

func (s *Server) answer(r *http.Request, raw []byte, system, kind string) (int, []byte, string) {
	if s.upstream != "" {
		status, reply, err := s.forward(r, raw)
		if err != nil {
			return http.StatusBadGateway, errorBody("api_error", err.Error()), ""
		}
		if status == http.StatusOK {
			if err := s.save(kind, s.next(kind), reply); err != nil {
				return http.StatusInternalServerError, errorBody("api_error", err.Error()), ""
			}
		}
		return status, reply, ""
	}
	index, err := s.pick(system, string(raw), kind)
	if err != nil {
		return http.StatusInternalServerError, errorBody("api_error", err.Error()), ""
	}
	set := s.sets[index]
	replies := set.replies[kind]
	if len(replies) == 0 {
		return http.StatusInternalServerError, errorBody("api_error", "no recorded "+kind+" response"), set.marker
	}
	n := s.next(strconv.Itoa(index) + "/" + kind)
	return http.StatusOK, replies[min(n, len(replies)-1)], set.marker
}

var forwardedHeaders = []string{"X-Api-Key", "Anthropic-Version", "Anthropic-Beta", "Content-Type"}

func (s *Server) forward(r *http.Request, raw []byte) (int, []byte, error) {
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, s.upstream+r.URL.Path, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, err
	}
	for _, name := range forwardedHeaders {
		if value := r.Header.Get(name); value != "" {
			request.Header.Set(name, value)
		}
	}
	response, err := s.client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	reply, err := io.ReadAll(response.Body)
	return response.StatusCode, reply, err
}

func (s *Server) save(kind string, n int, reply []byte) error {
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, reply, "", "  "); err != nil {
		return errors.New("upstream answered non-JSON")
	}
	pretty.WriteByte('\n')
	return os.WriteFile(filepath.Join(s.record, fmt.Sprintf("%s-%d.json", kind, n+1)), pretty.Bytes(), 0o644)
}

func Usage(dir string) (map[string]int64, error) {
	replies, err := loadReplies(dir)
	if err != nil {
		return nil, err
	}
	totals := map[string]int64{}
	for _, list := range replies {
		for _, reply := range list {
			var message struct {
				Usage map[string]any `json:"usage"`
			}
			if err := json.Unmarshal(reply, &message); err != nil {
				return nil, err
			}
			for name, value := range message.Usage {
				if number, ok := value.(float64); ok {
					totals[name] += int64(number)
				}
			}
		}
	}
	return totals, nil
}
