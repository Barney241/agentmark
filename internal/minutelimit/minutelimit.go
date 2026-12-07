package minutelimit

import (
	"sync"
	"time"
)

type minuteWindow struct {
	start time.Time
	count int
}

type Limiter struct {
	mu    sync.Mutex
	limit int
	seen  map[string]*minuteWindow
}

func New(limit int) *Limiter {
	return &Limiter{limit: limit, seen: map[string]*minuteWindow{}}
}

func (l *Limiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	current, ok := l.seen[key]
	if !ok || now.Sub(current.start) >= time.Minute || now.Before(current.start) {
		for other, window := range l.seen {
			if now.Sub(window.start) >= time.Minute {
				delete(l.seen, other)
			}
		}
		l.seen[key] = &minuteWindow{start: now, count: 1}
		return true
	}
	current.count++
	return current.count <= l.limit
}
