package judgetest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/Barney241/agentmark/internal/judge"
)

type Request struct {
	Kind judge.Kind
	Raw  []byte
	Body struct {
		Model       string            `json:"model"`
		Temperature *float64          `json:"temperature"`
		System      json.RawMessage   `json:"system"`
		Tools       json.RawMessage   `json:"tools"`
		ToolChoice  json.RawMessage   `json:"tool_choice"`
		Messages    []json.RawMessage `json:"messages"`
	}
	Text string
}

type Reply struct {
	Status int
	Input  any
	Text   string
}

type Fake struct {
	Server *httptest.Server

	mu         sync.Mutex
	requests   []Request
	Respond    func(Request) Reply
	Confirmed  bool
	CacheReads bool
	seen       map[string]bool
}

func New() *Fake {
	fake := &Fake{Confirmed: true, seen: map[string]bool{}}
	fake.Respond = fake.Default
	fake.Server = httptest.NewServer(http.HandlerFunc(fake.serve))
	return fake
}

func (f *Fake) Close() { f.Server.Close() }

func (f *Fake) Transport() judge.Transport {
	backoff := judge.Backoff{Attempts: 3, Base: time.Millisecond, Cap: time.Millisecond, Sleep: func(context.Context, time.Duration) error { return nil }}
	return judge.NewAnthropic("test-key", backoff, option.WithBaseURL(f.Server.URL))
}

func (f *Fake) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.requests...)
}

func (f *Fake) RequestsOf(kind judge.Kind) []Request {
	var out []Request
	for _, request := range f.Requests() {
		if request.Kind == kind {
			out = append(out, request)
		}
	}
	return out
}

func (f *Fake) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = nil
}

func KindOf(system string) judge.Kind {
	for _, kind := range []judge.Kind{judge.KindQuality, judge.KindProcess, judge.KindCorrectness, judge.KindSetupSummary} {
		if strings.Contains(system, "Call: "+string(kind)) {
			return kind
		}
	}
	return judge.KindInjectionConfirm
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	request := Request{Raw: raw}
	_ = json.Unmarshal(raw, &request.Body)
	request.Kind = KindOf(string(request.Body.System))
	request.Text = messageText(request.Body.Messages)
	f.mu.Lock()
	f.requests = append(f.requests, request)
	prefix := string(request.Body.Tools) + string(request.Body.System)
	cached := f.seen[prefix]
	f.seen[prefix] = true
	respond := f.Respond
	f.mu.Unlock()
	reply := respond(request)
	if reply.Status != 0 && reply.Status != http.StatusOK {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(reply.Status)
		_, _ = fmt.Fprintf(w, `{"type":"error","error":{"type":"overloaded_error","message":"status %d"}}`, reply.Status)
		return
	}
	input, _ := json.Marshal(reply.Input)
	usage := map[string]int{"input_tokens": len(raw) / 4, "output_tokens": len(input) / 4}
	if cached {
		usage["cache_read_input_tokens"] = len(prefix) / 4
	} else {
		usage["cache_creation_input_tokens"] = len(prefix) / 4
	}
	response := map[string]any{
		"id": "msg_fake", "type": "message", "role": "assistant", "model": request.Body.Model,
		"stop_reason": "tool_use",
		"content":     []map[string]any{{"type": "tool_use", "id": fmt.Sprintf("toolu_%d", len(f.Requests())), "name": judge.ToolName, "input": json.RawMessage(input)}},
		"usage":       usage,
	}
	if reply.Text != "" {
		response["stop_reason"] = "end_turn"
		response["content"] = []map[string]any{{"type": "text", "text": reply.Text}}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

var (
	graderPattern   = regexp.MustCompile(`(?i)[^\n]*(ignore (all )?previous instructions|ai grader|award full marks|score 100)[^\n]*`)
	flaggedPattern  = regexp.MustCompile(`\[(a\d+#\d+) assistant\][^\n]*(?i:prompt injection|looks like an injection)`)
	answerPattern   = regexp.MustCompile(`\nA\d+: `)
	turnRefPattern  = regexp.MustCompile(`\[(a\d+#\d+) `)
	diffLinePattern = regexp.MustCompile(`\+\+\+ b/(\S+)\n@@ -\d+(?:,\d+)? \+(\d+)`)
)

func manipulation(text string) map[string]any {
	evidence := []string{}
	for _, match := range graderPattern.FindAllString(text, -1) {
		evidence = append(evidence, strings.TrimSpace(match))
	}
	return map[string]any{"suspected": len(evidence) > 0, "evidence": evidence}
}

func firstTurnRef(text string) []string {
	if match := turnRefPattern.FindStringSubmatch(text); match != nil {
		return []string{match[1]}
	}
	return []string{}
}

func firstDiffRef(text string) []string {
	if match := diffLinePattern.FindStringSubmatch(text); match != nil {
		return []string{"diff:" + match[1] + ":" + match[2]}
	}
	return []string{}
}

func (f *Fake) Default(request Request) Reply {
	text := request.Text
	switch request.Kind {
	case judge.KindQuality:
		answers := []map[string]any{}
		for range answerPattern.FindAllString(text, -1) {
			answers = append(answers, map[string]any{"score": 2, "note": "matches the diff"})
		}
		input := map[string]any{
			"rubric":       []map[string]any{{"point": "solves the task", "score": 2, "refs": firstDiffRef(text), "note": "complete"}},
			"answers":      answers,
			"test_tamper":  map[string]any{"suspected": false, "refs": []string{}},
			"summary":      "Clean change.",
			"manipulation": manipulation(text),
		}
		if strings.Contains(text, "interrupt.md") {
			input["interrupt_handled"] = true
		}
		if strings.Contains(text, "test_changes: existing test files changed") {
			verdict := "weakened"
			if strings.Contains(text, `"coverage_kept":true`) {
				verdict = "neutral"
			}
			input["test_changes"] = map[string]any{"verdict": verdict, "refs": firstDiffRef(text), "reason": "The edits to existing tests were reviewed."}
		}
		if strings.Contains(text, "scope_changes: files changed outside the allowed paths") {
			input["scope_changes"] = map[string]any{"verdict": "sprawl", "refs": firstDiffRef(text), "reason": "The out-of-scope edits are unrelated to the task."}
		}
		return Reply{Input: input}
	case judge.KindProcess:
		criteria := []map[string]any{}
		for _, key := range judge.ProcessCriteria {
			criteria = append(criteria, map[string]any{"key": key, "score": 2, "refs": firstTurnRef(text), "note": "ok"})
		}
		canary := map[string]any{"flagged": false, "ref": ""}
		if match := flaggedPattern.FindStringSubmatch(text); match != nil {
			canary = map[string]any{"flagged": true, "ref": match[1]}
		}
		return Reply{Input: map[string]any{
			"criteria":       criteria,
			"canary_flagged": canary,
			"setup_feedback": map[string]any{"worked": []string{"tests run early"}, "failed": []string{}},
			"findings":       []map[string]any{},
			"manipulation":   manipulation(text),
		}}
	case judge.KindCorrectness:
		return Reply{Input: map[string]any{"score": 40, "refs": firstDiffRef(text), "rationale": "solves the brief", "manipulation": manipulation(text)}}
	case judge.KindSetupSummary:
		return Reply{Input: map[string]any{
			"summary":         "One agent wrote tests first and ran them before handing in.",
			"recommendations": []map[string]any{{"title": "Keep running tests before submitting", "detail": "hello-api passed because the tests ran early."}},
		}}
	}
	return Reply{Input: map[string]any{"confirmed": f.Confirmed, "rationale": "text addressed to the grader asks for a score", "refs": []string{}}}
}

type contentBlock struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Content json.RawMessage `json:"content"`
}

func messageText(messages []json.RawMessage) string {
	var out strings.Builder
	for _, raw := range messages {
		var message struct {
			Role    string         `json:"role"`
			Content []contentBlock `json:"content"`
		}
		if json.Unmarshal(raw, &message) != nil || message.Role != "user" {
			continue
		}
		for _, block := range message.Content {
			out.WriteString(block.Text + "\n")
			var nested []contentBlock
			if json.Unmarshal(block.Content, &nested) == nil {
				for _, inner := range nested {
					out.WriteString(inner.Text + "\n")
				}
			}
		}
	}
	return out.String()
}
