package server

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// rateLimit allows each key at most max events in any window. It lives in
// memory: a restart forgets it, which is fine for slowing a flood.
type rateLimit struct {
	max    int
	window time.Duration

	mu   sync.Mutex
	seen map[string][]time.Time
}

func newRateLimit(maxEvents int, window time.Duration) *rateLimit {
	return &rateLimit{max: maxEvents, window: window, seen: map[string][]time.Time{}}
}

// allow records an event for key at now and reports whether it is within
// the limit. A refused event isn't recorded.
func (l *rateLimit) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.forget(now)
	if len(l.seen[key]) >= l.max {
		return false
	}
	l.seen[key] = append(l.seen[key], now)
	return true
}

// exhausted reports whether key has used up its events at now, without
// recording one.
func (l *rateLimit) exhausted(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.forget(now)
	return len(l.seen[key]) >= l.max
}

// forget drops the events that have left the window at now.
func (l *rateLimit) forget(now time.Time) {
	cutoff := now.Add(-l.window)
	// Forget what has left the window, for every key, so the map
	// doesn't grow without end.
	for k, ts := range l.seen {
		i := 0
		for i < len(ts) && !ts[i].After(cutoff) {
			i++
		}
		if i == len(ts) {
			delete(l.seen, k)
		} else {
			l.seen[k] = ts[i:]
		}
	}
}

// clientIP is the address a request came from, without its port.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
