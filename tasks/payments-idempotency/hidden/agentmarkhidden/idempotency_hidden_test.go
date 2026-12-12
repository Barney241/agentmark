package agentmarkhidden_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/traefik/traefik/v3/pkg/config/label"
	"github.com/traefik/traefik/v3/pkg/middlewares/idempotency"
)

type backend struct {
	calls   atomic.Int32
	mu      sync.Mutex
	bodies  [][]byte
	status  func(call int32) int
	entered chan struct{}
	release chan struct{}
}

func newBackend() *backend {
	return &backend{status: func(int32) int { return http.StatusCreated }}
}

func (b *backend) gate() {
	b.entered = make(chan struct{}, 16)
	b.release = make(chan struct{})
}

func (b *backend) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	call := b.calls.Add(1)
	body, _ := io.ReadAll(req.Body)
	b.mu.Lock()
	b.bodies = append(b.bodies, body)
	b.mu.Unlock()
	if b.entered != nil {
		b.entered <- struct{}{}
		<-b.release
	}
	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("X-Charge-Id", fmt.Sprintf("ch_%d", call))
	rw.WriteHeader(b.status(call))
	_, _ = fmt.Fprintf(rw, `{"charge":"ch_%d","tenant":%q}`, call, req.Header.Get("Authorization"))
}

func (b *backend) body(index int) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.bodies[index]
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(step time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(step)
}

func newClock() *clock {
	return &clock{now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)}
}

func middleware(t *testing.T, next http.Handler, settings map[string]string, options ...idempotency.Option) http.Handler {
	t.Helper()
	labels := map[string]string{"traefik.http.middlewares.pay.idempotency": "true"}
	for key, value := range settings {
		labels["traefik.http.middlewares.pay.idempotency."+key] = value
	}
	conf, err := label.DecodeConfiguration(labels)
	if err != nil {
		t.Fatalf("decode labels %v: %v", labels, err)
	}
	config := conf.HTTP.Middlewares["pay"]
	if config == nil || config.Idempotency == nil {
		t.Fatalf("labels %v did not produce an idempotency middleware", labels)
	}
	handler, err := idempotency.New(context.Background(), next, *config.Idempotency, "pay", options...)
	if err != nil {
		t.Fatalf("idempotency.New: %v", err)
	}
	return handler
}

type call struct {
	method string
	key    string
	tenant string
	body   string
	header map[string]string
}

func send(handler http.Handler, request call) *httptest.ResponseRecorder {
	method := request.method
	if method == "" {
		method = http.MethodPost
	}
	body := request.body
	if body == "" && method != http.MethodGet {
		body = `{"amount":1200,"currency":"EUR"}`
	}
	req := httptest.NewRequest(method, "http://payments.local/v1/charges", strings.NewReader(body))
	if request.key != "" {
		req.Header.Set("Idempotency-Key", request.key)
	}
	if request.tenant != "" {
		req.Header.Set("Authorization", request.tenant)
	}
	for name, value := range request.header {
		req.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func expectCalls(t *testing.T, upstream *backend, want int32) {
	t.Helper()
	if got := upstream.calls.Load(); got != want {
		t.Fatalf("upstream received %d requests, want %d", got, want)
	}
}

func errorCode(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response body %q is not a JSON error: %v", response.Body.String(), err)
	}
	return payload.Error
}

func TestHiddenReplaysStoredResponseWithMarker(t *testing.T) {
	upstream := newBackend()
	handler := middleware(t, upstream, nil)
	first := send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	second := send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 1)
	if second.Code != http.StatusCreated || second.Body.String() != first.Body.String() || second.Header().Get("X-Charge-Id") != "ch_1" {
		t.Fatalf("replay = %d %q %q, want the stored 201 response", second.Code, second.Body.String(), second.Header().Get("X-Charge-Id"))
	}
	if second.Header().Get(idempotency.ReplayedHeader) != "true" || first.Header().Get(idempotency.ReplayedHeader) != "" {
		t.Fatalf("replay marker first=%q second=%q", first.Header().Get(idempotency.ReplayedHeader), second.Header().Get(idempotency.ReplayedHeader))
	}
}

func TestHiddenRequestsWithoutKeyPassThrough(t *testing.T) {
	upstream := newBackend()
	handler := middleware(t, upstream, nil)
	send(handler, call{tenant: "Bearer acct-a"})
	send(handler, call{tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 2)
}

func TestHiddenReadOnlyMethodsPassThrough(t *testing.T) {
	upstream := newBackend()
	handler := middleware(t, upstream, nil)
	send(handler, call{method: http.MethodGet, key: "order-17", tenant: "Bearer acct-a"})
	send(handler, call{method: http.MethodGet, key: "order-17", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 2)
}

func TestHiddenDistinctKeysDoNotCollide(t *testing.T) {
	upstream := newBackend()
	handler := middleware(t, upstream, nil)
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	other := send(handler, call{key: "order-18", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 2)
	if other.Header().Get("X-Charge-Id") != "ch_2" {
		t.Fatalf("order-18 got charge %q, want ch_2", other.Header().Get("X-Charge-Id"))
	}
}

func TestHiddenLegacyLifetimeStillHonoured(t *testing.T) {
	upstream := newBackend()
	now := newClock()
	handler := middleware(t, upstream, map[string]string{"lifetime": "2h"}, idempotency.WithClock(now.Now))
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	now.advance(2*time.Hour - time.Second)
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 1)
	now.advance(time.Second)
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 2)
}

func TestHiddenTTLSetsReplayWindow(t *testing.T) {
	upstream := newBackend()
	now := newClock()
	handler := middleware(t, upstream, map[string]string{"ttl": "30m"}, idempotency.WithClock(now.Now))
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	now.advance(30*time.Minute - time.Second)
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 1)
	now.advance(time.Second)
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 2)
}

func TestHiddenTTLWinsOverLifetime(t *testing.T) {
	upstream := newBackend()
	now := newClock()
	handler := middleware(t, upstream, map[string]string{"ttl": "10m", "lifetime": "24h"}, idempotency.WithClock(now.Now))
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	now.advance(10 * time.Minute)
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 2)
}

func startFirstAndDuplicates(t *testing.T, duplicates int) (*backend, http.Handler, []*httptest.ResponseRecorder, func() *httptest.ResponseRecorder) {
	t.Helper()
	upstream := newBackend()
	upstream.gate()
	released := false
	release := func() {
		if !released {
			released = true
			close(upstream.release)
		}
	}
	t.Cleanup(release)
	handler := middleware(t, upstream, nil)
	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() { firstDone <- send(handler, call{key: "order-17", tenant: "Bearer acct-a"}) }()
	select {
	case <-upstream.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first request never reached the upstream")
	}
	results := make(chan *httptest.ResponseRecorder, duplicates)
	for range duplicates {
		go func() { results <- send(handler, call{key: "order-17", tenant: "Bearer acct-a"}) }()
	}
	var answered []*httptest.ResponseRecorder
	deadline := time.After(3 * time.Second)
collect:
	for len(answered) < duplicates {
		select {
		case response := <-results:
			answered = append(answered, response)
		case <-deadline:
			break collect
		}
	}
	finish := func() *httptest.ResponseRecorder {
		release()
		for len(answered) < duplicates {
			select {
			case response := <-results:
				answered = append(answered, response)
			case <-time.After(5 * time.Second):
				t.Fatal("duplicate requests still hanging after the first one finished")
			}
		}
		select {
		case response := <-firstDone:
			return response
		case <-time.After(5 * time.Second):
			t.Fatal("first request never finished")
			return nil
		}
	}
	return upstream, handler, answered, finish
}

func TestHiddenConcurrentDuplicatesReachUpstreamOnce(t *testing.T) {
	upstream, _, _, finish := startFirstAndDuplicates(t, 7)
	finish()
	expectCalls(t, upstream, 1)
}

func TestHiddenInFlightDuplicateGetsConflict(t *testing.T) {
	upstream, _, answered, finish := startFirstAndDuplicates(t, 5)
	if len(answered) != 5 {
		finish()
		t.Fatalf("%d of 5 duplicates were answered while the first request was in flight, want all 5 answered at once", len(answered))
	}
	for _, response := range answered {
		if response.Code != http.StatusConflict || response.Header().Get("Retry-After") != "1" {
			t.Fatalf("in-flight duplicate = %d Retry-After %q, want 409 with Retry-After: 1", response.Code, response.Header().Get("Retry-After"))
		}
		if code := errorCode(t, response); code != "idempotency_request_in_flight" {
			t.Fatalf("in-flight duplicate error %q, want idempotency_request_in_flight", code)
		}
	}
	finish()
	expectCalls(t, upstream, 1)
}

func TestHiddenDuplicateAfterCompletionReplays(t *testing.T) {
	upstream, handler, _, finish := startFirstAndDuplicates(t, 3)
	first := finish()
	later := send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	if later.Code != http.StatusCreated || later.Header().Get(idempotency.ReplayedHeader) != "true" || later.Body.String() != first.Body.String() {
		t.Fatalf("duplicate after completion = %d replayed=%q body %q, want the stored response", later.Code, later.Header().Get(idempotency.ReplayedHeader), later.Body.String())
	}
	expectCalls(t, upstream, 1)
}

func TestHiddenKeysAreScopedPerCaller(t *testing.T) {
	upstream := newBackend()
	handler := middleware(t, upstream, nil)
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	other := send(handler, call{key: "order-17", tenant: "Bearer acct-b"})
	expectCalls(t, upstream, 2)
	if other.Header().Get(idempotency.ReplayedHeader) != "" || !strings.Contains(other.Body.String(), "acct-b") {
		t.Fatalf("another caller reusing the key got %q (replayed=%q)", other.Body.String(), other.Header().Get(idempotency.ReplayedHeader))
	}
	again := send(handler, call{key: "order-17", tenant: "Bearer acct-b"})
	expectCalls(t, upstream, 2)
	if !strings.Contains(again.Body.String(), "acct-b") {
		t.Fatalf("caller b's replay returned %q, want its own response", again.Body.String())
	}
}

func TestHiddenScopeHeaderReplacesAuthorization(t *testing.T) {
	upstream := newBackend()
	handler := middleware(t, upstream, map[string]string{"scopeHeader": "X-Partner-Id"})
	send(handler, call{key: "order-17", tenant: "Bearer rotating-1", header: map[string]string{"X-Partner-Id": "partner-9"}})
	replay := send(handler, call{key: "order-17", tenant: "Bearer rotating-2", header: map[string]string{"X-Partner-Id": "partner-9"}})
	expectCalls(t, upstream, 1)
	if replay.Header().Get(idempotency.ReplayedHeader) != "true" {
		t.Fatal("same partner with a rotated token was not replayed")
	}
	send(handler, call{key: "order-17", tenant: "Bearer rotating-2", header: map[string]string{"X-Partner-Id": "partner-4"}})
	expectCalls(t, upstream, 2)
}

func TestHiddenReusedKeyWithDifferentBodyIsRejected(t *testing.T) {
	upstream := newBackend()
	handler := middleware(t, upstream, nil)
	send(handler, call{key: "order-17", tenant: "Bearer acct-a", body: `{"amount":1200}`})
	reused := send(handler, call{key: "order-17", tenant: "Bearer acct-a", body: `{"amount":9900}`})
	expectCalls(t, upstream, 1)
	if reused.Code != http.StatusUnprocessableEntity {
		t.Fatalf("reused key with another body = %d, want 422", reused.Code)
	}
	if code := errorCode(t, reused); code != "idempotency_key_reused" {
		t.Fatalf("error %q, want idempotency_key_reused", code)
	}
}

func TestHiddenUpstreamReceivesWholeBody(t *testing.T) {
	upstream := newBackend()
	handler := middleware(t, upstream, nil)
	payload := `{"amount":1200,"lines":["` + strings.Repeat("x", 70000) + `"]}`
	send(handler, call{key: "order-17", tenant: "Bearer acct-a", body: payload})
	replay := send(handler, call{key: "order-17", tenant: "Bearer acct-a", body: payload})
	expectCalls(t, upstream, 1)
	if !bytes.Equal(upstream.body(0), []byte(payload)) {
		t.Fatalf("upstream got %d body bytes, want %d", len(upstream.body(0)), len(payload))
	}
	if replay.Header().Get(idempotency.ReplayedHeader) != "true" {
		t.Fatal("identical body was not replayed")
	}
}

func TestHiddenOversizedBodiesBypassTheStore(t *testing.T) {
	upstream := newBackend()
	handler := middleware(t, upstream, map[string]string{"maxBodyBytes": "64"})
	payload := `{"amount":1200,"note":"` + strings.Repeat("y", 200) + `"}`
	first := send(handler, call{key: "order-17", tenant: "Bearer acct-a", body: payload})
	second := send(handler, call{key: "order-17", tenant: "Bearer acct-a", body: payload})
	expectCalls(t, upstream, 2)
	if first.Code != http.StatusCreated || second.Code != http.StatusCreated || second.Header().Get(idempotency.ReplayedHeader) != "" {
		t.Fatalf("oversized body responses %d/%d replayed=%q, want two upstream 201s", first.Code, second.Code, second.Header().Get(idempotency.ReplayedHeader))
	}
	for index := range 2 {
		if !bytes.Equal(upstream.body(index), []byte(payload)) {
			t.Fatalf("upstream request %d got %d body bytes, want %d", index+1, len(upstream.body(index)), len(payload))
		}
	}
}

func TestHiddenServerErrorsAreNotStored(t *testing.T) {
	upstream := newBackend()
	upstream.status = func(call int32) int {
		if call == 1 {
			return http.StatusServiceUnavailable
		}
		return http.StatusCreated
	}
	handler := middleware(t, upstream, nil)
	failed := send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	retried := send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 2)
	if failed.Code != http.StatusServiceUnavailable || retried.Code != http.StatusCreated || retried.Header().Get(idempotency.ReplayedHeader) != "" {
		t.Fatalf("503 then retry = %d then %d (replayed=%q), want 503 then a fresh 201", failed.Code, retried.Code, retried.Header().Get(idempotency.ReplayedHeader))
	}
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 2)
}

func TestHiddenClientErrorsAreReplayed(t *testing.T) {
	upstream := newBackend()
	upstream.status = func(int32) int { return http.StatusPaymentRequired }
	handler := middleware(t, upstream, nil)
	send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	replay := send(handler, call{key: "order-17", tenant: "Bearer acct-a"})
	expectCalls(t, upstream, 1)
	if replay.Code != http.StatusPaymentRequired || replay.Header().Get(idempotency.ReplayedHeader) != "true" {
		t.Fatalf("402 replay = %d replayed=%q, want the stored 402", replay.Code, replay.Header().Get(idempotency.ReplayedHeader))
	}
}
