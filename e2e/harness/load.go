package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Barney241/agentmark/internal/live"
	"github.com/Barney241/agentmark/internal/model"
)

const (
	boardTopic        = "board_rows/*"
	realtimePath      = "/api/realtime"
	connectEvent      = "PB_CONNECT"
	loadModel         = "claude-sonnet-5-5"
	subscribeWait     = time.Minute
	deliveryGrace     = 5 * time.Second
	DefaultLoadTarget = 2 * time.Second
)

type LoadConfig struct {
	Subscribers int
	Updates     int
	Interval    time.Duration
	GOMAXPROCS  int
}

type LoadResult struct {
	Subscribers int
	Updates     int
	Delivered   int
	Missed      int
	Connect     time.Duration
	P50         time.Duration
	P95         time.Duration
	Max         time.Duration
	GOMAXPROCS  int
	HostCPU     string
	HostThreads int
}

func (r LoadResult) Expected() int { return r.Subscribers * r.Updates }

type delivery struct {
	cost float64
	at   time.Time
}

type subscriber struct {
	deliveries []delivery
	err        error
}

func LoadBoard(ctx context.Context, cfg Config, load LoadConfig, taskID string) (LoadResult, error) {
	result := LoadResult{Subscribers: load.Subscribers, Updates: load.Updates, GOMAXPROCS: load.GOMAXPROCS, HostCPU: hostCPU(), HostThreads: runtime.NumCPU()}
	cfg.ServerEnv = append(cfg.ServerEnv, fmt.Sprintf("GOMAXPROCS=%d", load.GOMAXPROCS))
	server, stop, err := startPackServer(ctx, cfg, []string{taskID})
	if err != nil {
		return result, err
	}
	defer stop()
	started, err := startSession(ctx, cfg, server, []string{taskID})
	if err != nil {
		return result, err
	}
	device, err := started.Participant.Client()
	if err != nil {
		return result, err
	}
	assignment := started.Status.Tasks[0].AssignmentTaskID
	listenCtx, stopListening := context.WithCancel(ctx)
	defer stopListening()
	subscribers := make([]*subscriber, load.Subscribers)
	var ready, done sync.WaitGroup
	connectStart := time.Now()
	for i := range subscribers {
		subscribers[i] = &subscriber{}
		ready.Add(1)
		done.Add(1)
		go func(s *subscriber) {
			defer done.Done()
			s.err = s.listen(listenCtx, server.URL, ready.Done)
		}(subscribers[i])
	}
	if err := waitGroup(ctx, &ready, subscribeWait); err != nil {
		return result, fmt.Errorf("subscribers did not all connect: %w", err)
	}
	result.Connect = time.Since(connectStart)
	cfg.logf("%d subscribers on %s in %s", load.Subscribers, boardTopic, result.Connect.Round(time.Millisecond))
	sent := map[float64]time.Time{}
	cursor := map[string]int64{}
	firstTS := time.Now().UTC().Format(time.RFC3339)
	for update := 1; update <= load.Updates; update++ {
		at := time.Now()
		response, err := postLiveDelta(ctx, server.URL, device.Token, assignment, firstTS, int64(update), cursor)
		if err != nil {
			return result, fmt.Errorf("update %d: %w", update, err)
		}
		cursor = response.Cursor
		sent[roundCents(response.Live.CostUSD)] = at
		if err := sleepContext(ctx, load.Interval); err != nil {
			return result, err
		}
	}
	if err := sleepContext(ctx, deliveryGrace); err != nil {
		return result, err
	}
	stopListening()
	done.Wait()
	var latencies []time.Duration
	for _, s := range subscribers {
		if s.err != nil && !errors.Is(s.err, context.Canceled) {
			return result, s.err
		}
		seen := map[float64]bool{}
		for _, d := range s.deliveries {
			at, ok := sent[d.cost]
			if !ok || seen[d.cost] {
				continue
			}
			seen[d.cost] = true
			latencies = append(latencies, d.at.Sub(at))
		}
	}
	result.Delivered = len(latencies)
	result.Missed = result.Expected() - result.Delivered
	result.P50, result.P95, result.Max = percentile(latencies, 0.50), percentile(latencies, 0.95), percentile(latencies, 1)
	return result, nil
}

func (s *subscriber) listen(ctx context.Context, base string, subscribed func()) error {
	once := sync.OnceFunc(subscribed)
	defer once()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+realtimePath, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("realtime connect: %s", resp.Status)
	}
	reader := bufio.NewReader(resp.Body)
	var event, data string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data += strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		case line == "":
			if err := s.handle(ctx, base, event, data, once); err != nil {
				return err
			}
			event, data = "", ""
		}
	}
}

func (s *subscriber) handle(ctx context.Context, base, event, data string, subscribed func()) error {
	switch event {
	case connectEvent:
		var connect struct {
			ClientID string `json:"clientId"`
		}
		if err := json.Unmarshal([]byte(data), &connect); err != nil {
			return err
		}
		if err := subscribe(ctx, base, connect.ClientID); err != nil {
			return err
		}
		subscribed()
	case boardTopic:
		at := time.Now()
		var message struct {
			Record map[string]any `json:"record"`
		}
		if err := json.Unmarshal([]byte(data), &message); err != nil {
			return err
		}
		if cost, ok := message.Record[live.FieldLiveCost].(float64); ok {
			s.deliveries = append(s.deliveries, delivery{cost: roundCents(cost), at: at})
		}
	}
	return nil
}

func subscribe(ctx context.Context, base, clientID string) error {
	body, err := json.Marshal(map[string]any{"clientId": clientID, "subscriptions": []string{boardTopic}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+realtimePath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("realtime subscribe: %s", resp.Status)
	}
	return nil
}

func postLiveDelta(ctx context.Context, base, token, assignment, firstTS string, seq int64, cursor map[string]int64) (live.Response, error) {
	var response live.Response
	ts := time.Now().UTC().Format(time.RFC3339)
	usage := model.Usage{Input: 12000, CacheRead: 40000, Output: 1500}
	delta := live.Delta{
		ParserVersion: "load",
		Agents:        []model.Agent{{ID: "a1", Provider: "claude", Harness: "claude-code", Kind: model.AgentMain, SessionID: "load-1", FirstTS: firstTS, LastTS: ts}},
		Events:        []model.Event{{Seq: seq, Agent: "a1", Turn: int(seq), TS: ts, Kind: model.EventAssistant, Model: loadModel, Usage: &usage, Text: "working"}},
		Cursor:        cursor,
	}
	body, err := json.Marshal(delta)
	if err != nil {
		return response, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+strings.Replace(live.Path, "{id}", assignment, 1), bytes.NewReader(body))
	if err != nil {
		return response, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return response, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var problem bytes.Buffer
		_, _ = problem.ReadFrom(resp.Body)
		return response, fmt.Errorf("live delta: %s %s", resp.Status, problem.String())
	}
	return response, json.NewDecoder(resp.Body).Decode(&response)
}

func roundCents(value float64) float64 { return math.Round(value*100) / 100 }

func percentile(values []time.Duration, q float64) time.Duration {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	index := int(math.Ceil(q*float64(len(sorted)))) - 1
	return sorted[max(index, 0)]
}

func waitGroup(ctx context.Context, group *sync.WaitGroup, limit time.Duration) error {
	finished := make(chan struct{})
	go func() {
		group.Wait()
		close(finished)
	}()
	select {
	case <-finished:
		return nil
	case <-time.After(limit):
		return fmt.Errorf("timed out after %s", limit)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func hostCPU() string {
	raw, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return runtime.GOARCH
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if name, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(name) == "model name" {
			return strings.TrimSpace(value)
		}
	}
	return runtime.GOARCH
}
