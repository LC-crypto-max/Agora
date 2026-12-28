package web

import (
	"fmt"
	"math"
	"sync"
	"time"
)

// actionThrottle provides gentle, low-sensitivity per-user burst throttling
// and notification deduplication so rapid clicks never spam notifications or chat.
type actionThrottle struct {
	mu      sync.Mutex
	nowFn   func() time.Time
	windows map[string][]time.Time
	notify  map[string]time.Time
}

func newActionThrottle() *actionThrottle {
	return &actionThrottle{
		nowFn:   time.Now,
		windows: make(map[string][]time.Time),
		notify:  make(map[string]time.Time),
	}
}

// Allow checks if key has performed fewer than maxCount actions within window.
// When denied, retryAfter indicates how long until the oldest event exits the window.
func (t *actionThrottle) Allow(key string, maxCount int, window time.Duration) (bool, time.Duration) {
	if t == nil || maxCount <= 0 || window <= 0 {
		return true, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.nowFn()
	if len(t.windows) > 4096 {
		t.sweepWindowsLocked(now, window)
	}
	cutoff := now.Add(-window)
	ts := t.windows[key]
	n := 0
	for _, v := range ts {
		if v.After(cutoff) {
			ts[n] = v
			n++
		}
	}
	ts = ts[:n]
	if len(ts) >= maxCount {
		t.windows[key] = ts
		wait := ts[0].Add(window).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait
	}
	t.windows[key] = append(ts, now)
	return true, 0
}

// ShouldNotify returns true at most once per cooldown duration for a given notification dedup key.
func (t *actionThrottle) ShouldNotify(key string, cooldown time.Duration) bool {
	if t == nil || key == "" || cooldown <= 0 {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.nowFn()
	if len(t.notify) > 4096 {
		t.sweepNotifyLocked(now, cooldown)
	}
	if last, ok := t.notify[key]; ok && now.Sub(last) < cooldown {
		return false
	}
	t.notify[key] = now
	return true
}

func (t *actionThrottle) sweepWindowsLocked(now time.Time, maxWindow time.Duration) {
	cutoff := now.Add(-maxWindow)
	for k, list := range t.windows {
		if len(list) == 0 || !list[len(list)-1].After(cutoff) {
			delete(t.windows, k)
		}
	}
}

func (t *actionThrottle) sweepNotifyLocked(now time.Time, maxCooldown time.Duration) {
	cutoff := now.Add(-maxCooldown)
	for k, last := range t.notify {
		if !last.After(cutoff) {
			delete(t.notify, k)
		}
	}
}

func waitSecondsText(d time.Duration) string {
	secs := int(math.Ceil(d.Seconds()))
	if secs < 1 {
		secs = 1
	}
	return fmt.Sprintf("%d 秒", secs)
}
