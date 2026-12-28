package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSanitizeMediaURLBlocksSSRFAndInvalidSchemes(t *testing.T) {
	blocked := []string{
		"http://example.com/a.png",
		"javascript:alert(1)",
		"https://localhost/img.png",
		"https://127.0.0.1/img.png",
		"https://169.254.169.254/latest/meta-data/",
		"https://10.0.0.5/secret.png",
		"https://192.168.1.1/admin.png",
		"https://172.16.0.2/internal.png",
		"https://100.64.0.10/cgnat.png",
		"https://[::1]/img.png",
		"https://[fe80::1]/img.png",
		"https://user:pass@example.com/a.png",
		"https://metadata.internal/x.png",
		"/static/../etc/passwd",
	}
	for _, raw := range blocked {
		if got := sanitizeMediaURL(raw); got != "" {
			t.Errorf("expected %q to be rejected, got %q", raw, got)
		}
	}

	allowed := []string{
		"/static/icon.svg",
		"https://cdn.example.com/cover.webp",
	}
	for _, raw := range allowed {
		if got := sanitizeMediaURL(raw); got != raw {
			t.Errorf("expected %q to be allowed, got %q", raw, got)
		}
	}
}

func TestProtectRejectsCrossSiteFetchPost(t *testing.T) {
	s := &Server{}
	h := s.protect(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/posts", strings.NewReader("title=hi"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site POST, got %d", rr.Code)
	}

	// same-origin POST succeeds.
	req2 := httptest.NewRequest(http.MethodPost, "/posts", strings.NewReader("title=hi"))
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req2.Header.Set("Sec-Fetch-Site", "same-origin")
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("expected 200 for same-origin POST, got %d", rr2.Code)
	}
}
