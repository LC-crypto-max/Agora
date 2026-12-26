package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/mailer"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/moderation"
	"github.com/LC-crypto-max/agora/internal/oauth"
	"github.com/LC-crypto-max/agora/internal/realtime"
)

type Options struct {
	PublicOrigin       string
	RegistrationClosed bool
	Demo               bool
	Logger             *slog.Logger
	Broker             *realtime.Broker
	OAuth              *oauth.Registry
	Mailer             *mailer.Service
	Filter             *moderation.Filter
}

func (s *Server) logger() *slog.Logger {
	if s.opts.Logger != nil {
		return s.opts.Logger
	}
	return slog.Default()
}

func (s *Server) isSecure(r *http.Request) bool {
	return r.TLS != nil || s.opts.PublicOrigin != ""
}

func (s *Server) redirectWithFlash(w http.ResponseWriter, r *http.Request, target, kind, message string) {
	if message != "" {
		auth.SetFlashCookie(w, s.isSecure(r), kind, message)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) canViewEvents(u *model.User) bool {
	return s.opts.PublicOrigin == "" || u.IsAdmin()
}

func (s *Server) adminEvents(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.canViewEvents(s.currentUser(r)) {
			if r.URL.Path == "/api/v1/plugins" {
				s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "仅管理员可查看事件"})
			} else {
				http.Error(w, "仅管理员可查看事件", http.StatusForbidden)
			}
			return
		}
		next(w, r)
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(b []byte) (int, error) {
	if sr.status == 0 {
		sr.status = http.StatusOK
	}
	n, err := sr.ResponseWriter.Write(b)
	sr.bytes += n
	return n, err
}

func (sr *statusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying ResponseWriter (needed for SSE deadlines).
func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func newRequestID() string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func (s *Server) recoverAndLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := newRequestID()
		w.Header().Set("X-Request-Id", reqID)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		defer func() {
			if rv := recover(); rv != nil {
				s.logger().Error("http handler panic",
					"request_id", reqID,
					"method", r.Method,
					"path", r.URL.Path,
					"panic", rv,
				)
				if rec.bytes == 0 {
					http.Error(rec, "服务器内部错误", http.StatusInternalServerError)
				}
			}
			if !strings.HasPrefix(r.URL.Path, "/static/") && r.URL.Path != "/events/stream" {
				s.logger().Info("http_request",
					"request_id", reqID,
					"method", r.Method,
					"path", r.URL.Path,
					"status", rec.status,
					"bytes", rec.bytes,
					"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
					"client", r.RemoteAddr,
				)
			}
		}()

		next.ServeHTTP(rec, r)
	})
}

// Production has exactly one same-host TLS terminator. Caddy overwrites, never appends, these headers.
func (s *Server) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' https: data:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			h.Set("Cache-Control", "no-store")
		}
		origin := s.opts.PublicOrigin
		if origin != "" {
			peer, peerErr := netip.ParseAddrPort(r.RemoteAddr)
			client, clientErr := netip.ParseAddr(r.Header.Get("X-Forwarded-For"))
			if peerErr != nil || !peer.Addr().IsLoopback() || clientErr != nil || client.Zone() != "" || len(r.Header.Values("X-Forwarded-For")) != 1 ||
				len(r.Header.Values("X-Forwarded-Proto")) != 1 || r.Header.Get("X-Forwarded-Proto") != "https" || !strings.EqualFold("https://"+r.Host, origin) {
				http.Error(w, "请通过论坛的 HTTPS 域名访问", http.StatusForbidden)
				return
			}
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			r.RemoteAddr = client.Unmap().String()
			isBearerAPI := strings.HasPrefix(r.URL.Path, "/api/v1/") && (r.URL.Path == "/api/v1/auth/login" || strings.HasPrefix(strings.ToLower(r.Header.Get("Authorization")), "bearer "))
			if r.Method == http.MethodPost && !isBearerAPI && (len(r.Header.Values("Origin")) != 1 || !strings.EqualFold(r.Header.Get("Origin"), origin)) {
				http.Error(w, "表单来源不匹配，请刷新页面后重新提交", http.StatusForbidden)
				return
			}
		} else if r.Header.Get("X-Forwarded-Proto") != "" {
			http.Error(w, "本地模式不接受代理访问", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost {
			isBearerAPI := strings.HasPrefix(r.URL.Path, "/api/v1/") && (r.URL.Path == "/api/v1/auth/login" || strings.HasPrefix(strings.ToLower(r.Header.Get("Authorization")), "bearer "))
			if !isBearerAPI && strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
				http.Error(w, "禁止跨站表单提交，请刷新页面后重试", http.StatusForbidden)
				return
			}
			const maxBody = 256 << 10
			if r.ContentLength > maxBody {
				http.Error(w, "表单过大", http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
			if !strings.HasPrefix(ct, "application/json") {
				if err := r.ParseForm(); err != nil {
					var tooLarge *http.MaxBytesError
					if errors.As(err, &tooLarge) {
						http.Error(w, "表单过大", http.StatusRequestEntityTooLarge)
					} else {
						http.Error(w, "无效的表单", http.StatusBadRequest)
					}
					return
				}
			}
		}
		if len(r.URL.RawQuery) > 8192 || utf8.RuneCountInString(r.URL.Query().Get("q")) > 200 {
			http.Error(w, "查询过长", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func wantsJSON(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("X-Requested-With"), "fetch") {
		return true
	}
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json")
}
