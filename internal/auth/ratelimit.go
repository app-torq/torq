package auth

import (
	"maps"
	"sync"
	"time"
)

// RateLimit allows a number of events per key and hour, such as reset mails
// per account (#60). State is in memory and resets on restart.
type RateLimit struct {
	mu      sync.Mutex
	now     func() time.Time
	limit   int
	window  time.Duration
	entries map[string]*rateEntry
	checks  int
}

type rateEntry struct {
	start time.Time
	count int
}

// NewRateLimit allows limit events per key in each window.
func NewRateLimit(now func() time.Time, limit int, window time.Duration) *RateLimit {
	return &RateLimit{now: now, limit: limit, window: window, entries: map[string]*rateEntry{}}
}

// Allow records an event for key and reports whether it is within the limit;
// otherwise it returns how long until the next one is allowed.
func (l *RateLimit) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if l.checks++; l.checks%256 == 0 {
		l.sweep(now)
	}
	e, ok := l.entries[key]
	if !ok {
		l.makeRoom()
	}
	if !ok || now.Sub(e.start) >= l.window {
		e = &rateEntry{start: now}
		l.entries[key] = e
	}
	if e.count >= l.limit {
		return false, e.start.Add(l.window).Sub(now)
	}
	e.count++
	return true, 0
}

func (l *RateLimit) sweep(now time.Time) {
	before := len(l.entries)
	for k, e := range l.entries {
		if now.Sub(e.start) >= l.window {
			delete(l.entries, k)
		}
	}
	if before > 1024 && len(l.entries) < before/4 {
		l.entries = maps.Clone(l.entries)
	}
}

// makeRoom keeps the limit under maxKeys before a new key is added. Expired
// entries go at the regular sweep; a flood that fills it up loses some of its
// own entries.
func (l *RateLimit) makeRoom() {
	if len(l.entries) < maxKeys {
		return
	}
	for k := range l.entries {
		if len(l.entries) < maxKeys {
			return
		}
		delete(l.entries, k)
	}
}
