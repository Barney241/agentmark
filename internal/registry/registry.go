package registry

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var ErrNotImplemented = errors.New("not implemented yet")

type Registry[T any] struct {
	kind  string
	mu    sync.RWMutex
	items map[string]T
}

func New[T any](kind string) *Registry[T] {
	return &Registry[T]{kind: kind, items: map[string]T{}}
}

func (r *Registry[T]) Register(key string, item T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, taken := r.items[key]; taken {
		panic(fmt.Sprintf("%s %q registered twice", r.kind, key))
	}
	r.items[key] = item
}

func (r *Registry[T]) Replace(key string, item T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items[key] = item
}

func (r *Registry[T]) Unregister(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.items, key)
}

func (r *Registry[T]) Get(key string) (T, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	item, ok := r.items[key]
	return item, ok
}

func (r *Registry[T]) Keys() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	keys := make([]string, 0, len(r.items))
	for key := range r.items {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

type Slot[T any] struct {
	mu      sync.RWMutex
	current T
}

func NewSlot[T any](fallback T) *Slot[T] {
	return &Slot[T]{current: fallback}
}

func (s *Slot[T]) Use(impl T) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = impl
}

func (s *Slot[T]) Get() T {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}
