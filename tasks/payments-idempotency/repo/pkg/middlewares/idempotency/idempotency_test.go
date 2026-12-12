package idempotency

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	ptypes "github.com/traefik/paerser/types"
	"github.com/traefik/traefik/v3/pkg/config/dynamic"
)

type countingBackend struct {
	calls atomic.Int32
}

func (b *countingBackend) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	call := b.calls.Add(1)
	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("X-Charge-Id", fmt.Sprintf("ch_%d", call))
	rw.WriteHeader(http.StatusCreated)
	_, _ = fmt.Fprintf(rw, `{"charge":"ch_%d"}`, call)
}

func post(t *testing.T, handler http.Handler, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "http://payments.local/v1/charges", strings.NewReader(`{"amount":1200}`))
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func TestReplaysStoredResponse(t *testing.T) {
	backend := &countingBackend{}
	handler, err := New(context.Background(), backend, dynamic.Idempotency{}, "payments")
	require.NoError(t, err)

	first := post(t, handler, "order-17")
	second := post(t, handler, "order-17")

	assert.Equal(t, int32(1), backend.calls.Load())
	assert.Equal(t, http.StatusCreated, second.Code)
	assert.Equal(t, first.Body.String(), second.Body.String())
	assert.Equal(t, "ch_1", second.Header().Get("X-Charge-Id"))
	assert.Equal(t, "true", second.Header().Get(ReplayedHeader))
	assert.Empty(t, first.Header().Get(ReplayedHeader))
}

func TestPassesThroughWithoutKey(t *testing.T) {
	backend := &countingBackend{}
	handler, err := New(context.Background(), backend, dynamic.Idempotency{}, "payments")
	require.NoError(t, err)

	post(t, handler, "")
	post(t, handler, "")

	assert.Equal(t, int32(2), backend.calls.Load())
}

func TestIgnoresReadOnlyMethods(t *testing.T) {
	backend := &countingBackend{}
	handler, err := New(context.Background(), backend, dynamic.Idempotency{}, "payments")
	require.NoError(t, err)

	for range 2 {
		req := httptest.NewRequest(http.MethodGet, "http://payments.local/v1/charges/ch_1", nil)
		req.Header.Set("Idempotency-Key", "order-17")
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	assert.Equal(t, int32(2), backend.calls.Load())
}

func TestEntriesExpireAfterLifetime(t *testing.T) {
	backend := &countingBackend{}
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	handler, err := New(context.Background(), backend, dynamic.Idempotency{Lifetime: ptypes.Duration(time.Hour)}, "payments", WithClock(func() time.Time { return now }))
	require.NoError(t, err)

	post(t, handler, "order-17")
	now = now.Add(59 * time.Minute)
	post(t, handler, "order-17")
	assert.Equal(t, int32(1), backend.calls.Load())

	now = now.Add(time.Minute)
	post(t, handler, "order-17")
	assert.Equal(t, int32(2), backend.calls.Load())
}

func TestEvictsOldestEntryWhenFull(t *testing.T) {
	backend := &countingBackend{}
	handler, err := New(context.Background(), backend, dynamic.Idempotency{MaxEntries: 2}, "payments")
	require.NoError(t, err)

	post(t, handler, "a")
	post(t, handler, "b")
	post(t, handler, "c")
	post(t, handler, "c")
	post(t, handler, "b")
	assert.Equal(t, int32(3), backend.calls.Load())

	post(t, handler, "a")
	assert.Equal(t, int32(4), backend.calls.Load())
}

func TestRejectsNegativeSettings(t *testing.T) {
	_, err := New(context.Background(), &countingBackend{}, dynamic.Idempotency{Lifetime: ptypes.Duration(-time.Second)}, "payments")
	require.Error(t, err)

	_, err = New(context.Background(), &countingBackend{}, dynamic.Idempotency{MaxEntries: -1}, "payments")
	require.Error(t, err)
}
