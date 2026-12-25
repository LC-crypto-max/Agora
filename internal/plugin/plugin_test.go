package plugin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestActivityAuditRingBuffer(t *testing.T) {
	audit := NewActivityAuditPlugin(2)
	reg := NewRegistry(audit)

	reg.Emit(context.Background(), Event{Type: "e1", Actor: "a", Summary: "first"})
	reg.Emit(context.Background(), Event{Type: "e2", Actor: "b", Summary: "second"})
	reg.Emit(context.Background(), Event{Type: "e3", Actor: "c", Summary: "third"})

	evts := audit.RecentEvents(10)
	if len(evts) != 2 {
		t.Fatalf("expected 2 buffered events, got %d", len(evts))
	}
	if evts[0].Type != "e3" || evts[1].Type != "e2" {
		t.Fatalf("unexpected event order: %+v", evts)
	}
}

func TestRateLimiterBlocksExcessivePosts(t *testing.T) {
	rl := NewRateLimiterPlugin(2, time.Minute)
	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/posts", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i+1, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/posts", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 3rd request, got %d", rec.Code)
	}
}

func TestDirectRequestIgnoresForwardedIP(t *testing.T) {
	rl := NewRateLimiterPlugin(1, time.Minute)
	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for i, ip := range []string{"192.0.2.1", "192.0.2.2"} {
		req := httptest.NewRequest("POST", "/login", nil)
		req.Header.Set("X-Forwarded-For", ip)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if i == 1 && rec.Code != 429 {
			t.Error("untrusted forwarded header affected rate limiting")
		}
	}
}
