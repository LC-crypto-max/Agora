package auth

import (
	"testing"
	"time"
)

func TestLoginGuardLockoutExpiryAndReset(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	g := NewLoginGuard(5, 15*time.Minute, 5*time.Minute)
	g.nowFn = func() time.Time { return now }

	for i := 0; i < 4; i++ {
		if locked, _ := g.RecordFailure("Melongua"); locked {
			t.Fatalf("unexpected lockout on attempt %d", i+1)
		}
	}
	// Case-insensitive 5th failure triggers lockout.
	if locked, wait := g.RecordFailure("melongua"); !locked || wait != 5*time.Minute {
		t.Fatalf("expected 5m lockout on 5th failure, got locked=%v wait=%v", locked, wait)
	}
	if locked, _ := g.Check("MELONGUA"); !locked {
		t.Fatal("expected case-insensitive Check to report locked")
	}

	// Advance 5m1s -> lockout expires.
	now = now.Add(5*time.Minute + time.Second)
	if locked, _ := g.Check("melongua"); locked {
		t.Fatal("expected lockout to expire after duration")
	}

	// Reset clears failures immediately.
	g.RecordFailure("alice")
	g.RecordFailure("alice")
	g.Reset("ALICE")
	for i := 0; i < 4; i++ {
		if locked, _ := g.RecordFailure("alice"); locked {
			t.Fatalf("reset did not clear prior attempts (attempt %d)", i+1)
		}
	}
}
