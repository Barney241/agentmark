package idempotency

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/traefik/traefik/v3/pkg/config/dynamic"
	"github.com/traefik/traefik/v3/pkg/middlewares"
)

const (
	typeName          = "Idempotency"
	defaultHeaderName = "Idempotency-Key"
	defaultLifetime   = 24 * time.Hour
	defaultMaxEntries = 10000
	ReplayedHeader    = "Idempotent-Replayed"
)

type Option func(*idempotency)

func WithClock(now func() time.Time) Option {
	return func(i *idempotency) {
		i.now = now
	}
}

type storedResponse struct {
	status  int
	header  http.Header
	body    []byte
	expires time.Time
}

type idempotency struct {
	next       http.Handler
	name       string
	headerName string
	lifetime   time.Duration
	maxEntries int
	now        func() time.Time

	mu      sync.Mutex
	entries map[string]*storedResponse
	order   []string
}

func New(ctx context.Context, next http.Handler, config dynamic.Idempotency, name string, options ...Option) (http.Handler, error) {
	middlewares.GetLogger(ctx, name, typeName).Debug().Msg("Creating middleware")

	if config.Lifetime < 0 {
		return nil, fmt.Errorf("lifetime must not be negative, got %s", time.Duration(config.Lifetime))
	}
	if config.MaxEntries < 0 {
		return nil, fmt.Errorf("maxEntries must not be negative, got %d", config.MaxEntries)
	}

	handler := &idempotency{
		next:       next,
		name:       name,
		headerName: defaultHeaderName,
		lifetime:   defaultLifetime,
		maxEntries: defaultMaxEntries,
		now:        time.Now,
		entries:    map[string]*storedResponse{},
	}
	if config.HeaderName != "" {
		handler.headerName = config.HeaderName
	}
	if config.Lifetime > 0 {
		handler.lifetime = time.Duration(config.Lifetime)
	}
	if config.MaxEntries > 0 {
		handler.maxEntries = config.MaxEntries
	}
	for _, option := range options {
		option(handler)
	}
	return handler, nil
}

func (i *idempotency) GetTracingInformation() (string, string) {
	return i.name, typeName
}

func (i *idempotency) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	key := req.Header.Get(i.headerName)
	if key == "" || !changesState(req.Method) {
		i.next.ServeHTTP(rw, req)
		return
	}

	if stored, ok := i.lookup(key); ok {
		replay(rw, stored)
		return
	}

	recorder := &recorder{ResponseWriter: rw, status: http.StatusOK}
	i.next.ServeHTTP(recorder, req)
	i.store(key, &storedResponse{
		status:  recorder.status,
		header:  recorder.header(),
		body:    recorder.body.Bytes(),
		expires: i.now().Add(i.lifetime),
	})
}

func changesState(method string) bool {
	return method == http.MethodPost || method == http.MethodPatch
}

func (i *idempotency) lookup(key string) (*storedResponse, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()

	stored, ok := i.entries[key]
	if !ok {
		return nil, false
	}
	if !i.now().Before(stored.expires) {
		delete(i.entries, key)
		return nil, false
	}
	return stored, true
}

func (i *idempotency) store(key string, response *storedResponse) {
	i.mu.Lock()
	defer i.mu.Unlock()

	if _, exists := i.entries[key]; !exists {
		for len(i.order) > 0 && len(i.entries) >= i.maxEntries {
			oldest := i.order[0]
			i.order = i.order[1:]
			delete(i.entries, oldest)
		}
		i.order = append(i.order, key)
	}
	i.entries[key] = response
}

func replay(rw http.ResponseWriter, stored *storedResponse) {
	maps.Copy(rw.Header(), stored.header.Clone())
	rw.Header().Set(ReplayedHeader, "true")
	rw.WriteHeader(stored.status)
	_, _ = rw.Write(stored.body)
}

type recorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	snapshot    http.Header
	body        bytes.Buffer
}

func (r *recorder) WriteHeader(status int) {
	if r.wroteHeader {
		return
	}
	r.wroteHeader = true
	r.status = status
	r.snapshot = r.ResponseWriter.Header().Clone()
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(chunk []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	r.body.Write(chunk)
	return r.ResponseWriter.Write(chunk)
}

func (r *recorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (r *recorder) header() http.Header {
	if r.snapshot == nil {
		return r.ResponseWriter.Header().Clone()
	}
	return r.snapshot
}
