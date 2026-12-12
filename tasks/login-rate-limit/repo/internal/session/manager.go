package session

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/acmehq/accounts/internal/clock"
)

var ErrInvalid = errors.New("session: invalid or expired")

type Session struct {
	Token     string
	UserID    string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

type Manager struct {
	mu       sync.Mutex
	clock    clock.Clock
	ttl      time.Duration
	sessions map[string]Session
}

func NewManager(c clock.Clock, ttl time.Duration) *Manager {
	return &Manager{clock: c, ttl: ttl, sessions: map[string]Session{}}
}

func (m *Manager) Issue(userID string) (Session, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return Session{}, err
	}
	now := m.clock.Now()
	issued := Session{
		Token:     hex.EncodeToString(raw),
		UserID:    userID,
		IssuedAt:  now,
		ExpiresAt: now.Add(m.ttl),
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[issued.Token] = issued
	return issued, nil
}

func (m *Manager) Lookup(token string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	found, ok := m.sessions[token]
	if !ok {
		return Session{}, ErrInvalid
	}
	if !m.clock.Now().Before(found.ExpiresAt) {
		delete(m.sessions, token)
		return Session{}, ErrInvalid
	}
	return found, nil
}

func (m *Manager) Revoke(token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, token)
}

func (m *Manager) RevokeUser(userID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	revoked := 0
	for token, existing := range m.sessions {
		if existing.UserID == userID {
			delete(m.sessions, token)
			revoked++
		}
	}
	return revoked
}
