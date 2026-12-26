package auth

import (
	"strings"
	"sync"
	"time"
)

type failureBucket struct {
	failures    []time.Time
	lockedUntil time.Time
}

// LoginGuard tracks per-account failed login attempts over a sliding window
// and temporarily locks out accounts under brute-force attack.
type LoginGuard struct {
	mu          sync.Mutex
	maxFailures int
	window      time.Duration
	lockout     time.Duration
	nowFn       func() time.Time
	entries     map[string]*failureBucket
}

// NewLoginGuard creates a LoginGuard. Sensible defaults: 5 failures in 15m -> 5m lockout.
func NewLoginGuard(maxFailures int, window, lockout time.Duration) *LoginGuard {
	if maxFailures <= 0 {
		maxFailures = 5
	}
	if window <= 0 {
		window = 15 * time.Minute
	}
	if lockout <= 0 {
		lockout = 5 * time.Minute
	}
	return &LoginGuard{
		maxFailures: maxFailures,
		window:      window,
		lockout:     lockout,
		nowFn:       time.Now,
		entries:     make(map[string]*failureBucket),
	}
}

func normalizeGuardKey(key string) string {
	return strings.ToLower(strings.TrimSpace(key))
}

// Check reports whether key is currently locked out and how long remains.
func (g *LoginGuard) Check(key string) (bool, time.Duration) {
	if g == nil {
		return false, 0
	}
	k := normalizeGuardKey(key)
	if k == "" {
		return false, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.nowFn()
	b, ok := g.entries[k]
	if !ok {
		return false, 0
	}
	if now.Before(b.lockedUntil) {
		return true, b.lockedUntil.Sub(now)
	}
	g.pruneBucket(b, now)
	if len(b.failures) == 0 && !now.Before(b.lockedUntil) {
		delete(g.entries, k)
	}
	return false, 0
}

// RecordFailure logs a failed login attempt for key and triggers lockout once the threshold is reached.
func (g *LoginGuard) RecordFailure(key string) (bool, time.Duration) {
	if g == nil {
		return false, 0
	}
	k := normalizeGuardKey(key)
	if k == "" {
		return false, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.nowFn()
	if len(g.entries) > 4096 {
		g.sweepLocked(now)
	}
	b, ok := g.entries[k]
	if !ok {
		b = &failureBucket{}
		g.entries[k] = b
	}
	g.pruneBucket(b, now)
	b.failures = append(b.failures, now)
	if len(b.failures) >= g.maxFailures {
		b.lockedUntil = now.Add(g.lockout)
		b.failures = nil
		return true, g.lockout
	}
	return false, 0
}

// Reset clears failure history and any lockout for key after a valid authentication.
func (g *LoginGuard) Reset(keys ...string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, key := range keys {
		if k := normalizeGuardKey(key); k != "" {
			delete(g.entries, k)
		}
	}
}

func (g *LoginGuard) pruneBucket(b *failureBucket, now time.Time) {
	cutoff := now.Add(-g.window)
	n := 0
	for _, ts := range b.failures {
		if ts.After(cutoff) {
			b.failures[n] = ts
			n++
		}
	}
	b.failures = b.failures[:n]
}

func (g *LoginGuard) sweepLocked(now time.Time) {
	for k, b := range g.entries {
		g.pruneBucket(b, now)
		if len(b.failures) == 0 && !now.Before(b.lockedUntil) {
			delete(g.entries, k)
		}
	}
}
