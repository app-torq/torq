package auth

import (
	"maps"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	maxLockout = 15 * time.Minute
	staleAfter = time.Hour
	// maxKeys bounds the keys a throttle or rate limit keeps, so a flood
	// from many addresses or made-up usernames can't grow memory without
	// bound. When full, entries that block nobody are dropped first.
	maxKeys = 100_000
)

// Throttle slows down repeated failed logins per key, such as a username or a
// client IP (FR-006, research R8). State is in memory and resets on restart.
type Throttle struct {
	mu      sync.Mutex
	now     func() time.Time
	free    int
	entries map[string]*throttleEntry
	checks  int
}

type throttleEntry struct {
	failures     int
	blockedUntil time.Time
	lastFailure  time.Time
}

// NewThrottle creates a throttle using now as its clock that lets each key
// fail free times before blocking it.
func NewThrottle(now func() time.Time, free int) *Throttle {
	return &Throttle{now: now, free: free, entries: map[string]*throttleEntry{}}
}

// RetryAfter returns how long the caller must wait before another attempt is
// allowed for any of keys; zero means allowed.
func (t *Throttle) RetryAfter(keys ...string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	t.tick(now)
	var wait time.Duration
	for _, k := range keys {
		if e, ok := t.entries[k]; ok && now.Before(e.blockedUntil) {
			if d := e.blockedUntil.Sub(now); d > wait {
				wait = d
			}
		}
	}
	return wait
}

// Fail records a failed attempt for each key. Once a key has used up its free
// failures, it is blocked for 1s, 2s, 4s, ... up to 15 minutes.
func (t *Throttle) Fail(keys ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	t.tick(now)
	for _, k := range keys {
		e, ok := t.entries[k]
		if !ok {
			t.makeRoom(now)
			e = &throttleEntry{}
			t.entries[k] = e
		}
		e.failures++
		e.lastFailure = now
		if e.failures >= t.free {
			delay := time.Second << min(e.failures-t.free, 20)
			if delay > maxLockout {
				delay = maxLockout
			}
			e.blockedUntil = now.Add(delay)
		}
	}
}

// tick sweeps stale entries every 256th call; t.mu must be held.
func (t *Throttle) tick(now time.Time) {
	if t.checks++; t.checks%256 == 0 {
		t.sweep(now)
	}
}

func (t *Throttle) sweep(now time.Time) {
	before := len(t.entries)
	for k, e := range t.entries {
		if now.Sub(e.lastFailure) > staleAfter && now.After(e.blockedUntil) {
			delete(t.entries, k)
		}
	}
	// A Go map keeps its memory after deletes; copy it once a flood is gone.
	if before > 1024 && len(t.entries) < before/4 {
		t.entries = maps.Clone(t.entries)
	}
}

// makeRoom keeps the throttle under maxKeys before a new key is added:
// entries that block nobody right now go first, then any.
func (t *Throttle) makeRoom(now time.Time) {
	if len(t.entries) < maxKeys {
		return
	}
	// Look at a few entries only, so a full throttle doesn't make every
	// request walk it (map order is random).
	n := 0
	for k, e := range t.entries {
		if len(t.entries) < maxKeys || n == 64 {
			break
		}
		n++
		if !now.Before(e.blockedUntil) {
			delete(t.entries, k)
		}
	}
	for k := range t.entries {
		if len(t.entries) < maxKeys {
			return
		}
		delete(t.entries, k)
	}
}

// Succeed clears the failure history of each key.
func (t *Throttle) Succeed(keys ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, k := range keys {
		delete(t.entries, k)
	}
}

// Gate limits how many attempts per key may run at the same time, so a burst
// of concurrent logins from one client can't pass the throttle together
// before any of them has failed.
type Gate struct {
	mu      sync.Mutex
	limit   int
	running map[string]int
}

// NewGate creates a gate that lets limit attempts per key run at once.
func NewGate(limit int) *Gate {
	return &Gate{limit: limit, running: map[string]int{}}
}

// Enter reports whether another attempt for key may start now. Every true
// must be followed by Leave.
func (g *Gate) Enter(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running[key] >= g.limit {
		return false
	}
	g.running[key]++
	return true
}

// Leave ends an attempt started with Enter.
func (g *Gate) Leave(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running[key]--; g.running[key] <= 0 {
		delete(g.running, key)
	}
}

// ClientIP returns the client address, honoring X-Forwarded-For only when the
// direct peer is a trusted proxy. It walks the header right to left and returns
// the first address that is not itself a trusted proxy.
func ClientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !isTrusted(peer, trusted) {
		return host
	}
	// Every header line counts: a proxy may append its own line instead of
	// extending the client's, and the client controls the first one.
	parts := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(parts) - 1; i >= 0; i-- {
		addr, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
		if err != nil {
			break
		}
		if !isTrusted(addr, trusted) {
			return addr.String()
		}
	}
	return host
}

// IsHTTPS reports whether r arrived over HTTPS: directly via TLS, or through a
// trusted proxy that says so in X-Forwarded-Proto.
func IsHTTPS(r *http.Request, trusted []netip.Prefix) bool {
	if r.TLS != nil {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !isTrusted(peer, trusted) {
		return false
	}
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	a = a.Unmap()
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
