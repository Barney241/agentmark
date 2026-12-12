package users

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/acmehq/accounts/internal/password"
)

var (
	ErrNotFound      = errors.New("users: not found")
	ErrDuplicate     = errors.New("users: username already taken")
	ErrInvalidHandle = errors.New("users: username must be 3-32 characters of letters, digits, dot, dash or underscore")
)

type User struct {
	ID           string
	Username     string
	DisplayName  string
	PasswordHash string
	Disabled     bool
	CreatedAt    time.Time
}

type Store struct {
	mu         sync.RWMutex
	hasher     password.Hasher
	byID       map[string]*User
	byUsername map[string]*User
	nextID     int
	decoyHash  string
}

func NewStore(hasher password.Hasher) *Store {
	decoy, _ := hasher.Hash("decoy-password-for-unknown-users")
	return &Store{
		hasher:     hasher,
		decoyHash:  decoy,
		byID:       map[string]*User{},
		byUsername: map[string]*User{},
		nextID:     1,
	}
}

func NormalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

func validUsername(username string) bool {
	if len(username) < 3 || len(username) > 32 {
		return false
	}
	for _, r := range username {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

func (s *Store) Create(username, displayName, plainPassword string, now time.Time) (User, error) {
	handle := NormalizeUsername(username)
	if !validUsername(handle) {
		return User{}, ErrInvalidHandle
	}
	hash, err := s.hasher.Hash(plainPassword)
	if err != nil {
		return User{}, fmt.Errorf("hash password: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.byUsername[handle]; taken {
		return User{}, ErrDuplicate
	}
	user := &User{
		ID:           fmt.Sprintf("usr_%04d", s.nextID),
		Username:     handle,
		DisplayName:  displayName,
		PasswordHash: hash,
		CreatedAt:    now,
	}
	s.nextID++
	s.byID[user.ID] = user
	s.byUsername[handle] = user
	return *user, nil
}

func (s *Store) ByUsername(username string) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	user, ok := s.byUsername[NormalizeUsername(username)]
	if !ok {
		return User{}, ErrNotFound
	}
	return *user, nil
}

func (s *Store) ByID(id string) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	user, ok := s.byID[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return *user, nil
}

func (s *Store) SetDisabled(id string, disabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.byID[id]
	if !ok {
		return ErrNotFound
	}
	user.Disabled = disabled
	return nil
}

func (s *Store) Authenticate(username, plainPassword string) (User, bool, error) {
	user, err := s.ByUsername(username)
	if errors.Is(err, ErrNotFound) {
		s.hasher.Verify(s.decoyHash, plainPassword)
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, err
	}
	ok, err := s.hasher.Verify(user.PasswordHash, plainPassword)
	if err != nil {
		return User{}, false, err
	}
	return user, ok, nil
}
