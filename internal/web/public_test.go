package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/search"
)

type publicStore struct{ categoryStore }

func (publicStore) Ping(context.Context) error { return errors.New("private-db-error") }
func TestProductionBoundary(t *testing.T) {
	const origin = "https://forum.example.org"
	st := publicStore{}
	s, err := NewServerWithOptions(st, search.NewEngine(st), nil, nil, Options{PublicOrigin: origin, RegistrationClosed: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, method, from, role string
		status                   int
	}{
		{"/login", "GET", "", "", 200}, {"/register", "GET", "", "", 403}, {"/register", "POST", origin, "", 403},
		{"/logout", "POST", "", "", 403}, {"/logout", "POST", "http://forum.example.org", "", 403}, {"/logout", "POST", origin, "", 303},
		{"/api/v1/plugins", "GET", "", "", 403}, {"/playground", "GET", "", model.RoleMember, 403}, {"/playground", "GET", "", model.RoleAdmin, 200}, {"/api/v1/plugins", "GET", "", model.RoleAdmin, 200},
		{"/healthz", "GET", "", "", 503}, {"/search?q=" + strings.Repeat("a", 300), "GET", "", "", 400},
	} {
		req := httptest.NewRequest(tc.method, origin+tc.path, nil)
		req.RemoteAddr = "127.0.0.1:6000"
		req.TLS = nil
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-For", "192.0.2.51")
		req.Header.Set("Origin", tc.from)
		if tc.role != "" {
			req = req.WithContext(context.WithValue(req.Context(), currentUserKey, &model.User{Role: tc.role}))
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%+v got %d", tc, rec.Code)
		}
		if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Error("missing security headers")
		}
		if strings.Contains(rec.Header().Get("Content-Security-Policy"), "unsafe-inline") {
			t.Errorf("CSP must not allow unsafe-inline: %s", rec.Header().Get("Content-Security-Policy"))
		}
		if rec.Header().Get("X-Request-Id") == "" {
			t.Error("missing X-Request-Id header")
		}
		for _, bad := range []string{"private-db-error", "Admin1234!", "Member1234!", "href=\"/register", "href=\"/playground"} {
			if tc.role != model.RoleAdmin && strings.Contains(rec.Body.String(), bad) {
				t.Errorf("%s leaked %s", tc.path, bad)
			}
		}
		if tc.status == 303 {
			cookies := rec.Result().Cookies()
			if len(cookies) == 0 {
				t.Error("expected cookies on logout redirect")
			}
			for _, c := range cookies {
				if !c.Secure || !c.HttpOnly {
					t.Errorf("insecure cookie %s on logout: secure=%v httpOnly=%v", c.Name, c.Secure, c.HttpOnly)
				}
			}
		}
	}
	for _, key := range []string{"host", "proto", "peer", "xff", "size"} {
		req := httptest.NewRequest(http.MethodPost, origin+"/logout", strings.NewReader(strings.Repeat("x", 300000)))
		req.RemoteAddr = "127.0.0.1:4000"
		req.TLS = nil
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-For", "192.0.2.51")
		req.Header.Set("Origin", origin)
		switch key {
		case "host":
			req.Host = "wrong.example.org"
		case "proto":
			req.Header.Del("X-Forwarded-Proto")
		case "peer":
			req.RemoteAddr = "192.0.2.1:555"
		case "xff":
			req.Header.Set("X-Forwarded-For", "192.0.2.1, 192.0.2.51")
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if key == "size" && rec.Code != 413 || key != "size" && rec.Code != 403 {
			t.Errorf("%s got %d", key, rec.Code)
		}
	}
}

func TestSafeNextURL(t *testing.T) {
	for _, s := range []string{"//outside.example", `/\outside.example`, "/%5Coutside.example", "/%2Foutside.example", "/\nfoo", "https://outside.example"} {
		if safeNextURL(s) != "/" {
			t.Errorf("unsafe destination %q", s)
		}
	}
	const good = "/posts/new?category=engineering"
	if safeNextURL(good) != good {
		t.Fatal("lost local destination")
	}
}

func TestQueryFlashSpoofingRejected(t *testing.T) {
	s, err := NewServer(categoryStore{}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/login?msg=FAKE_BANNER&err=FAKE_ERROR", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "FAKE_BANNER") || strings.Contains(body, "FAKE_ERROR") {
		t.Fatal("URL query parameters must not render spoofed flash alerts")
	}
}

func TestTemplatesHaveNoInlineStylesOrHandlers(t *testing.T) {
	entries, err := assetsFS.ReadDir("templates")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := assetsFS.ReadFile("templates/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		for _, forbidden := range []string{"style=", "onsubmit=", "onclick=", "<script>"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("template %s contains CSP-violating %q", entry.Name(), forbidden)
			}
		}
	}
}

func TestThemeCookiePreventsFlashInSSR(t *testing.T) {
	s, err := NewServer(categoryStore{}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.AddCookie(&http.Cookie{Name: "agora_theme", Value: "dark"})
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<html lang="zh-CN" data-theme="dark">`) {
		t.Fatal("expected SSR html element to include data-theme=\"dark\"")
	}
	themeIdx := strings.Index(body, `/static/theme-init.js`)
	cssIdx := strings.Index(body, `/static/style.css`)
	if themeIdx < 0 || cssIdx < 0 || themeIdx > cssIdx {
		t.Fatalf("theme-init.js must load before style.css to eliminate FOUC (theme=%d, css=%d)", themeIdx, cssIdx)
	}
	if !strings.Contains(body, `id="lounge-online-pill" class="lounge-count">0<`) {
		t.Fatal("expected real 0 online count when no authenticated users are connected")
	}
}
