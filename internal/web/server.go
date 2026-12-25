package web

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/plugin"
	"github.com/LC-crypto-max/agora/internal/search"
	"github.com/LC-crypto-max/agora/internal/store"
)

//go:embed templates/*.html static/*
var assetsFS embed.FS

type contextKey string

const currentUserKey contextKey = "currentUser"

type Server struct {
	opts      Options
	store     store.Store
	search    *search.Engine
	plugins   *plugin.Registry
	audit     *plugin.ActivityAuditPlugin
	templates map[string]*template.Template
	handler   http.Handler
}

type PageData struct {
	Demo, RegistrationClosed, CanViewEvents bool
	NewPostCategory                         string
	Title                                   string
	Nav                                     string
	Query                                   string
	CurrentUser                             *model.User
	Flash                                   string
	FlashType                               string // "ok" or "err"
	Error                                   string
	Data                                    any
}

func NewServer(st store.Store, eng *search.Engine, reg *plugin.Registry, audit *plugin.ActivityAuditPlugin) (*Server, error) {
	return NewServerWithOptions(st, eng, reg, audit, Options{})
}

func NewServerWithOptions(st store.Store, eng *search.Engine, reg *plugin.Registry, audit *plugin.ActivityAuditPlugin, opts Options) (*Server, error) {
	if opts.PublicOrigin != "" && opts.Demo {
		return nil, fmt.Errorf("演示模式不能用于生产环境")
	}
	tmpls, err := parseTemplates()
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}

	s := &Server{
		opts:      opts,
		store:     st,
		search:    eng,
		plugins:   reg,
		audit:     audit,
		templates: tmpls,
	}

	mux := http.NewServeMux()
	staticSub, err := fs.Sub(assetsFS, "static")
	if err != nil {
		return nil, err
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))

	// Health & JSON APIs
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /api/v1/posts", s.handleAPIPosts)
	mux.HandleFunc("GET /api/v1/search", s.handleAPISearch)
	mux.HandleFunc("GET /api/v1/plugins", s.adminEvents(s.handleAPIPlugins))

	// Forum UI
	mux.HandleFunc("GET /{$}", s.handleHome)
	mux.HandleFunc("GET /posts/new", s.requireAuth(s.handleNewPostPage))
	mux.HandleFunc("POST /posts", s.requireAuth(s.handleCreatePost))
	mux.HandleFunc("GET /posts/{id}", s.handlePostDetail)
	mux.HandleFunc("GET /posts/{id}/edit", s.requireAuth(s.handleEditPostPage))
	mux.HandleFunc("POST /posts/{id}/edit", s.requireAuth(s.handleUpdatePost))
	mux.HandleFunc("POST /posts/{id}/delete", s.requireAuth(s.handleDeletePost))
	mux.HandleFunc("POST /posts/{id}/pin", s.requireAuth(s.handleTogglePin))
	mux.HandleFunc("POST /posts/{id}/lock", s.requireAuth(s.handleToggleLock))
	mux.HandleFunc("POST /posts/{id}/like", s.requireAuth(s.handleToggleLike))
	mux.HandleFunc("POST /posts/{id}/comments", s.requireAuth(s.handleCreateComment))
	mux.HandleFunc("POST /comments/{id}/delete", s.requireAuth(s.handleDeleteComment))

	// Search & Playground UI
	mux.HandleFunc("GET /search", s.handleSearchPage)
	mux.HandleFunc("GET /playground", s.adminEvents(s.handlePlaygroundPage))

	// Auth & Account Management UI
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /login", s.handleLoginSubmit)
	if opts.RegistrationClosed {
		mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "本站暂未开放注册", http.StatusForbidden)
		})
	} else {
		mux.HandleFunc("GET /register", s.handleRegisterPage)
		mux.HandleFunc("POST /register", s.handleRegisterSubmit)
	}
	mux.HandleFunc("POST /logout", s.handleLogout)
	mux.HandleFunc("GET /account", s.requireAuth(s.handleAccountPage))
	mux.HandleFunc("POST /account/profile", s.requireAuth(s.handleUpdateProfile))
	mux.HandleFunc("POST /account/password", s.requireAuth(s.handleUpdatePassword))
	mux.HandleFunc("POST /account/logout-all", s.requireAuth(s.handleLogoutAll))
	mux.HandleFunc("POST /account/users/{id}/role", s.requireAuth(s.handleUpdateUserRole))
	mux.HandleFunc("POST /account/users/{id}/ban", s.requireAuth(s.handleToggleUserBan))
	mux.HandleFunc("GET /u/{username}", s.handleUserProfile)

	var h http.Handler = mux
	if reg != nil {
		h = reg.Wrap(h)
	}
	h = s.sessionMiddleware(h)
	h = s.sameOriginMiddleware(h)
	s.handler = s.recoverAndLog(s.protect(h))
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func parseTemplates() (map[string]*template.Template, error) {
	funcs := template.FuncMap{
		"formatTime": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return t.Local().Format("2006-01-02 15:04")
		},
		"timeAgo": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			d := time.Since(t)
			switch {
			case d < time.Minute:
				return "刚刚"
			case d < time.Hour:
				return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
			case d < 24*time.Hour:
				return fmt.Sprintf("%d 小时前", int(d.Hours()))
			case d < 30*24*time.Hour:
				return fmt.Sprintf("%d 天前", int(d.Hours()/24))
			default:
				return t.Local().Format("2006-01-02")
			}
		},
		"excerpt": func(s string, maxRunes int) string {
			s = strings.Join(strings.Fields(s), " ")
			runes := []rune(s)
			if len(runes) <= maxRunes {
				return s
			}
			return string(runes[:maxRunes]) + "…"
		},
		"join":       strings.Join,
		"avatarTone": func(id int64) int64 { return id % 3 },
		"initial": func(name string) string {
			name = strings.TrimSpace(name)
			if name == "" {
				return "?"
			}
			r, _ := utf8.DecodeRuneInString(name)
			return strings.ToUpper(string(r))
		},
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
		"canModify": func(u *model.User, authorID int64) bool {
			return u != nil && (u.ID == authorID || u.IsAdmin())
		},
		"scorePercent": func(score, maxScore float64) int {
			if maxScore <= 0 || score <= 0 {
				return 0
			}
			pct := int((score / maxScore) * 100)
			if pct > 100 {
				pct = 100
			}
			if pct < 4 {
				pct = 4
			}
			return pct
		},
	}

	pages := []string{
		"home.html",
		"missing_category.html",
		"post_detail.html",
		"post_form.html",
		"search.html",
		"login.html",
		"register.html",
		"account.html",
		"profile.html",
		"playground.html",
	}

	out := make(map[string]*template.Template, len(pages))
	for _, page := range pages {
		t, err := template.New("layout.html").Funcs(funcs).ParseFS(assetsFS, "templates/layout.html", "templates/"+page)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", page, err)
		}
		out[page] = t
	}
	return out, nil
}

func (s *Server) sessionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(auth.SessionCookieName)
		if err == nil && cookie.Value != "" {
			user, err := s.store.GetUserBySessionHash(r.Context(), auth.HashToken(cookie.Value))
			if err == nil && user != nil {
				ctx := context.WithValue(r.Context(), currentUserKey, user)
				r = r.WithContext(ctx)
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) sameOriginMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete {
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					http.Error(w, "跨站请求被拒绝（Origin 不匹配）", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) currentUser(r *http.Request) *model.User {
	u, _ := r.Context().Value(currentUserKey).(*model.User)
	return u
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.currentUser(r) == nil {
			nextURL := r.URL.RequestURI()
			http.Redirect(w, r, "/login?next="+url.QueryEscape(nextURL), http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, page string, status int, data PageData) {
	tmpl, ok := s.templates[page]
	if !ok {
		http.Error(w, "template not found: "+page, http.StatusInternalServerError)
		return
	}
	data.CurrentUser = s.currentUser(r)
	data.Demo = s.opts.Demo
	data.RegistrationClosed = s.opts.RegistrationClosed
	data.CanViewEvents = s.canViewEvents(data.CurrentUser)
	if data.Flash == "" {
		if kind, msg := auth.PopFlashCookie(w, r, s.isSecure(r)); msg != "" {
			data.Flash = msg
			data.FlashType = kind
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := tmpl.ExecuteTemplate(w, "layout.html", data); err != nil {
		s.logger().Error("template render error", "page", page, "error", err)
	}
}

func (s *Server) recordModeration(ctx context.Context, actorID int64, action, targetType string, targetID int64, detail string) {
	if err := s.store.CreateModerationLog(ctx, &model.ModerationLog{
		ActorID:    actorID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Detail:     detail,
	}); err != nil {
		s.logger().Warn("failed to record moderation log", "action", action, "target_type", targetType, "target_id", targetID, "error", err)
	}
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

func (s *Server) emit(ctx context.Context, evtType, actor, summary string, meta map[string]string) {
	if s.plugins == nil {
		return
	}
	s.plugins.Emit(ctx, plugin.Event{
		Type:      evtType,
		Actor:     actor,
		Summary:   summary,
		Meta:      meta,
		Timestamp: time.Now(),
	})
}

func safeNextURL(next string) string {
	next = strings.TrimSpace(next)
	u, err := url.ParseRequestURI(next)
	if err != nil || !strings.HasPrefix(next, "/") || u.Host != "" || strings.HasPrefix(u.Path, "//") || strings.ContainsAny(u.Path, "\\\r\n") {
		return "/"
	}
	return next
}
