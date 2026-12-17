package auth

import (
	"sync"
	"time"
)

// Limiter allows at most N events per key within a sliding window.
type Limiter struct {
	N   int
	Per time.Duration
	Now func() time.Time

	mu     sync.Mutex
	events map[string][]time.Time
	swept  time.Time
}

// NewLimiter returns a limiter allowing n events per window.
func NewLimiter(n int, per time.Duration) *Limiter {
	return &Limiter{N: n, Per: per, events: map[string][]time.Time{}}
}

// Allow records an event for key and reports whether it is within the limit.
func (l *Limiter) Allow(key string) bool {
	now := time.Now()
	if l.Now != nil {
		now = l.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	kept := l.events[key][:0]
	for _, t := range l.events[key] {
		if now.Sub(t) < l.Per {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.N {
		l.events[key] = kept
		return false
	}
	l.events[key] = append(kept, now)
	return true
}

// Blocked reports whether key already reached the limit, without recording anything.
func (l *Limiter) Blocked(key string) bool {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, t := range l.events[key] {
		if now.Sub(t) < l.Per {
			n++
		}
	}
	return n >= l.N
}

// Hit records one event for key (e.g. a failed login).
func (l *Limiter) Hit(key string) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events[key] = append(l.events[key], now)
}

// Undo takes back the last event of key (a login that turned out right).
func (l *Limiter) Undo(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ev := l.events[key]; len(ev) > 0 {
		l.events[key] = ev[:len(ev)-1]
	}
}

// sweep forgets keys with no recent event, so that a stream of new addresses
// cannot grow the map forever. It runs at most once per window.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.swept) < l.Per {
		return
	}
	l.swept = now
	for k, ev := range l.events {
		if len(ev) == 0 || now.Sub(ev[len(ev)-1]) >= l.Per {
			delete(l.events, k)
		}
	}
}

func (l *Limiter) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}
