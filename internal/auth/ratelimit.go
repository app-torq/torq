package auth

import (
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
	l.checks++
	if l.checks%256 == 0 {
		for k, e := range l.entries {
			if now.Sub(e.start) >= l.window {
				delete(l.entries, k)
			}
		}
	}
	e, ok := l.entries[key]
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
