package mfa

import (
	"crypto/rand"
	"encoding/base64"
	"maps"
	"sync"
	"time"

	"github.com/app-torq/torq/internal/apperr"
)

// ChallengeTTL is how long a sign-in challenge or a passkey ceremony lasts.
const ChallengeTTL = 5 * time.Minute

// ChallengeAttempts is how many wrong answers a sign-in challenge takes.
const ChallengeAttempts = 5

// MaxEntries caps the values one store keeps, so a flood of anonymous
// requests (passkey sign-ins, single sign-on starts) can't grow memory
// without bound.
const MaxEntries = 10000

// ErrFull is returned by Put while the store holds MaxEntries valid values.
var ErrFull = apperr.Throttled(60)

// Store keeps short-lived values by random id in memory: sign-in challenges
// and passkey ceremonies. A restart drops them; people then sign in again.
type Store[T any] struct {
	mu        sync.Mutex
	now       func() time.Time
	ttl       time.Duration
	items     map[string]*entry[T]
	nextSweep time.Time
}

type entry[T any] struct {
	value    T
	expires  time.Time
	attempts int
}

// NewStore returns an empty store whose values last ChallengeTTL.
func NewStore[T any](now func() time.Time) *Store[T] {
	return NewStoreTTL[T](now, ChallengeTTL)
}

// NewStoreTTL returns an empty store whose values last ttl.
func NewStoreTTL[T any](now func() time.Time, ttl time.Duration) *Store[T] {
	return &Store[T]{now: now, ttl: ttl, items: map[string]*entry[T]{}}
}

// Len returns the number of valid values.
func (s *Store[T]) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep(s.now())
	return len(s.items)
}

// Put stores v and returns its id, or ErrFull.
func (s *Store[T]) Put(v T) (string, error) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	id := base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if !now.Before(s.nextSweep) || len(s.items) >= MaxEntries {
		s.sweep(now)
	}
	if len(s.items) >= MaxEntries {
		return "", ErrFull
	}
	s.items[id] = &entry[T]{value: v, expires: now.Add(s.ttl), attempts: ChallengeAttempts}
	return id, nil
}

// get returns the entry for id while it is valid; s.mu must be held.
func (s *Store[T]) get(id string) (*entry[T], bool) {
	e, ok := s.items[id]
	if ok && !s.now().Before(e.expires) {
		delete(s.items, id)
		return nil, false
	}
	return e, ok
}

// Get returns the value for id while it is valid.
func (s *Store[T]) Get(id string) (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.get(id)
	if !ok {
		var zero T
		return zero, false
	}
	return e.value, true
}

// Take returns the value for id and removes it, so it can be used once.
func (s *Store[T]) Take(id string) (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.get(id)
	delete(s.items, id)
	if !ok {
		var zero T
		return zero, false
	}
	return e.value, true
}

// Reserve uses up one attempt of id before its answer is checked and returns
// the value and the attempts left after this one. It refuses a missing or
// expired id and one without attempts left, so concurrent answers can't test
// more than ChallengeAttempts codes. An id at zero stays until it expires, so
// the answer in flight can still Take it when it is right.
func (s *Store[T]) Reserve(id string) (T, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.get(id)
	if !ok || e.attempts <= 0 {
		var zero T
		return zero, 0, false
	}
	e.attempts--
	return e.value, e.attempts, true
}

// sweep drops expired values. It runs at most every tenth of the lifetime
// (or when the store is full), not on every call, so a large store doesn't
// make every request walk it.
func (s *Store[T]) sweep(now time.Time) {
	before := len(s.items)
	for id, e := range s.items {
		if !now.Before(e.expires) {
			delete(s.items, id)
		}
	}
	s.nextSweep = now.Add(s.ttl / 10)
	// A Go map keeps its memory after deletes; copy it once a flood is gone.
	if before > 1024 && len(s.items) < before/4 {
		s.items = maps.Clone(s.items)
	}
}

// Drop removes every value for which match reports true.
func (s *Store[T]) Drop(match func(T) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, e := range s.items {
		if match(e.value) {
			delete(s.items, id)
		}
	}
}
