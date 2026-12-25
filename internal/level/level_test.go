package level

import (
	"testing"
	"time"
)

func TestFromXPAndCheckInReward(t *testing.T) {
	lv1 := FromXP(0)
	if lv1.Level != 1 || lv1.Tier != 1 || lv1.ProgressPct != 0 {
		t.Fatalf("unexpected lv1: %+v", lv1)
	}
	lv2 := FromXP(50)
	if lv2.Level != 2 {
		t.Fatalf("expected level 2 at 50 xp, got %+v", lv2)
	}
	lvMax := FromXP(99999)
	if lvMax.Level != 12 || !lvMax.IsMax || lvMax.ProgressPct != 100 {
		t.Fatalf("unexpected max level: %+v", lvMax)
	}
	if r := CheckInReward(1); r != 15 {
		t.Errorf("day 1 checkin expected 15, got %d", r)
	}
	if r := CheckInReward(10); r != 50 {
		t.Errorf("max streak checkin expected 50, got %d", r)
	}
	tl := ComputeTrustLevel(800, 5, 12, time.Now().Add(-14*24*time.Hour), false)
	if tl.Level != 3 || tl.Code != "TL3" {
		t.Errorf("expected TL3, got %+v", tl)
	}
}
