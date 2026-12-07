package core

import (
	"crypto/sha256"
	"net/http"
	"strings"
	"sync"
	"time"

	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/routes"
)

const DefaultTokenLimit = 120

type window struct {
	start time.Time
	count int
}

type tokenLimiter struct {
	mu     sync.Mutex
	limit  int
	period time.Duration
	now    func() time.Time
	seen   map[[sha256.Size]byte]*window
	swept  time.Time
}

func TokenLimiter(limit int, period time.Duration) routes.Handler {
	return newTokenLimiter(limit, period, time.Now).handle
}

func newTokenLimiter(limit int, period time.Duration, now func() time.Time) *tokenLimiter {
	return &tokenLimiter{limit: limit, period: period, now: now, seen: map[[sha256.Size]byte]*window{}}
}

func (l *tokenLimiter) handle(e *pbcore.RequestEvent) error {
	token := bearer(e.Request)
	if token == "" {
		return nil
	}
	if !l.allow(sha256.Sum256([]byte(token))) {
		return e.JSON(http.StatusTooManyRequests, map[string]string{"error": "rate_limited", "message": "too many requests"})
	}
	return nil
}

func (l *tokenLimiter) allow(key [sha256.Size]byte) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	current, ok := l.seen[key]
	if !ok || now.Sub(current.start) >= l.period {
		if now.Sub(l.swept) >= l.period {
			l.evictExpired(now)
			l.swept = now
		}
		l.seen[key] = &window{start: now, count: 1}
		return true
	}
	if current.count >= l.limit {
		return false
	}
	current.count++
	return true
}

func (l *tokenLimiter) evictExpired(now time.Time) {
	for key, w := range l.seen {
		if now.Sub(w.start) >= l.period {
			delete(l.seen, key)
		}
	}
}

func bearer(r *http.Request) string {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}
