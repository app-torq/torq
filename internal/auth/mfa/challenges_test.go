package mfa

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func put[T any](t *testing.T, s *Store[T], v T) string {
	t.Helper()
	id, err := s.Put(v)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestStore(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := NewStore[int](func() time.Time { return now })
	id := put(t, s, 42)
	if v, ok := s.Get(id); !ok || v != 42 {
		t.Fatalf("get %d %v", v, ok)
	}
	for want := ChallengeAttempts - 1; want >= 0; want-- {
		if v, left, ok := s.Reserve(id); !ok || v != 42 || left != want {
			t.Fatalf("reserve %d %d %v, want %d left", v, left, ok, want)
		}
	}
	if _, _, ok := s.Reserve(id); ok {
		t.Fatal("still attempts after the last")
	}
	// The last answer in flight can still use the challenge.
	if v, ok := s.Take(id); !ok || v != 42 {
		t.Fatalf("take after the last attempt %d %v", v, ok)
	}

	id = put(t, s, 7)
	if _, ok := s.Take(id); !ok {
		t.Fatal("take")
	}
	if _, ok := s.Take(id); ok {
		t.Fatal("taken twice")
	}

	id = put(t, s, 9)
	now = now.Add(ChallengeTTL)
	if _, ok := s.Get(id); ok {
		t.Fatal("usable after it expired")
	}
	if _, _, ok := s.Reserve(id); ok {
		t.Fatal("expired value took an attempt")
	}
	if a, b := put(t, s, 1), put(t, s, 1); a == b {
		t.Fatal("ids repeat")
	}
}

// TestStoreReserveConcurrently: concurrent answers to one challenge get no
// more attempts than it has, and the last one can still take it.
func TestStoreReserveConcurrently(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := NewStore[int](func() time.Time { return now })
	id := put(t, s, 42)
	var reserved atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, ok := s.Reserve(id); ok {
				reserved.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := reserved.Load(); n != ChallengeAttempts {
		t.Fatalf("%d reservations, want %d", n, ChallengeAttempts)
	}
	if v, ok := s.Take(id); !ok || v != 42 {
		t.Fatalf("take %d %v", v, ok)
	}
}

// TestStoreIsBounded: a full store refuses new values until old ones expire.
func TestStoreIsBounded(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := NewStore[int](func() time.Time { return now })
	for i := range MaxEntries {
		put(t, s, i)
	}
	if _, err := s.Put(0); !errors.Is(err, ErrFull) {
		t.Fatalf("err %v, want ErrFull", err)
	}
	now = now.Add(ChallengeTTL)
	put(t, s, 1)
	if n := s.Len(); n != 1 {
		t.Fatalf("%d values after expiry", n)
	}
}

func TestStoreDrop(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := NewStore[int](func() time.Time { return now })
	a, b := put(t, s, 1), put(t, s, 2)
	s.Drop(func(v int) bool { return v == 1 })
	if _, ok := s.Get(a); ok {
		t.Fatal("dropped value still there")
	}
	if _, ok := s.Get(b); !ok {
		t.Fatal("other value gone")
	}
}
