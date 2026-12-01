package mfa

import (
	"errors"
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
	for want := ChallengeAttempts - 1; want > 0; want-- {
		if left := s.Fail(id); left != want {
			t.Fatalf("left %d, want %d", left, want)
		}
	}
	if s.Fail(id) != 0 {
		t.Fatal("still attempts after the last")
	}
	if _, ok := s.Get(id); ok {
		t.Fatal("usable after too many failures")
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
	if s.Fail(id) != 0 {
		t.Fatal("expired value took a failure")
	}
	if a, b := put(t, s, 1), put(t, s, 1); a == b {
		t.Fatal("ids repeat")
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
