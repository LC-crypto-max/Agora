package web

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/level"
	"github.com/LC-crypto-max/agora/internal/mailer"
	"github.com/LC-crypto-max/agora/internal/markdown"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/moderation"
	"github.com/LC-crypto-max/agora/internal/oauth"
	"github.com/LC-crypto-max/agora/internal/plugin"
	"github.com/LC-crypto-max/agora/internal/realtime"
	"github.com/LC-crypto-max/agora/internal/search"
	"github.com/LC-crypto-max/agora/internal/store"
)

//go:embed templates/*.html static/*
var assetsFS embed.FS

type contextKey string

const currentUserKey contextKey = "currentUser"

type Server struct {
	opts         Options
	store        store.Store
	search       *search.Engine
	plugins      *plugin.Registry
	audit        *plugin.ActivityAuditPlugin
	md           *markdown.Engine
	broker       *realtime.Broker
	oauth        *oauth.Registry
	mailer       *mailer.Service
	filter       *moderation.Filter
	loginGuard   *auth.LoginGuard
	throttle     *actionThrottle
	templates    map[string]*template.Template
	assetVersion string
	handler      http.Handler
}

type PageData struct {
	Demo, RegistrationClosed, CanViewEvents bool
	Theme                                   string
	OnlineCount                             int
	AssetVersion                            string
	NewPostCategory                         string
	Title                                   string
	MetaDescription                         string
	MetaImage                               string
	Nav                                     string
	Query                                   string
	CurrentUser                             *model.User
	UnreadNotifications                     int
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
	broker := opts.Broker
	if broker == nil {
		broker = realtime.NewBroker(opts.Logger)
	}
	oauthReg := opts.OAuth
	if oauthReg == nil {
		oauthReg = oauth.NewRegistry()
	}
	mailSvc := opts.Mailer
	if mailSvc == nil {
		mailSvc = mailer.NewService(mailer.Config{}, opts.Logger)
	}
	contentFilter := opts.Filter
	if contentFilter == nil {
		contentFilter = moderation.NewFilter()
	}

	s := &Server{
		opts:         opts,
		store:        st,
		search:       eng,
		plugins:      reg,
		audit:        audit,
		md:           markdown.New(),
		broker:       broker,
		oauth:        oauthReg,
		mailer:       mailSvc,
		filter:       contentFilter,
		loginGuard:   auth.NewLoginGuard(5, 15*time.Minute, 5*time.Minute),
		throttle:     newActionThrottle(),
		templates:    tmpls,
		assetVersion: computeAssetVersion(),
	}
	if st != nil {
		loadCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		s.reloadBlockedWords(loadCtx)
		cancel()
	}

	mux := http.NewServeMux()
	staticSub, err := fs.Sub(assetsFS, "static")
	if err != nil {
		return nil, err
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))

	// Health, PWA, Feeds, Realtime SSE & JSON APIs (Web + Mobile + Windows Desktop)
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /manifest.webmanifest", s.handleWebManifest)
	mux.HandleFunc("GET /sw.js", s.handleServiceWorker)
	mux.HandleFunc("GET /feed.xml", s.handleRSSFeed)
	mux.HandleFunc("GET /events/stream", s.handleEventStream)
	mux.HandleFunc("GET /graph", s.handleGraphPage)
	mux.HandleFunc("GET /api/v1/graph", s.handleAPIGraph)
	mux.HandleFunc("GET /api/v1/lounge", s.handleAPILoungeList)
	mux.HandleFunc("POST /api/v1/lounge", s.requireAuth(s.handleAPILoungePost))
	mux.HandleFunc("GET /api/v1/users/{username}/card", s.handleAPIUserCard)
	mux.HandleFunc("GET /predictions", s.handlePredictionsPage)
	mux.HandleFunc("POST /predictions", s.requireAuth(s.handleCreatePrediction))
	mux.HandleFunc("POST /predictions/{id}/bet", s.requireAuth(s.handlePlacePredictionBet))
	mux.HandleFunc("POST /predictions/{id}/resolve", s.requireAuth(s.handleResolvePrediction))
	mux.HandleFunc("GET /capsules", s.handleCapsulesPage)
	mux.HandleFunc("POST /capsules", s.requireAuth(s.handleCreateCapsule))
	mux.HandleFunc("POST /capsules/{id}/witness", s.requireAuth(s.handleWitnessCapsule))
	mux.HandleFunc("POST /api/v1/auth/login", s.handleAPIAuthLogin)
	mux.HandleFunc("POST /api/v1/auth/email-code", s.handleAPISendEmailCode)
	mux.HandleFunc("GET /api/v1/auth/me", s.handleAPIAuthMe)
	mux.HandleFunc("GET /api/v1/posts", s.handleAPIPosts)
	mux.HandleFunc("GET /api/v1/posts/{id}", s.handleAPIPostDetail)
	mux.HandleFunc("GET /api/v1/export/vault.zip", s.handleExportObsidianVault)
	mux.HandleFunc("GET /posts/{id}/export.md", s.handleExportPostMarkdown)
	mux.HandleFunc("GET /api/v1/search", s.handleAPISearch)
	mux.HandleFunc("GET /api/v1/plugins", s.adminEvents(s.handleAPIPlugins))
	mux.HandleFunc("POST /api/v1/preview", s.requireAuth(s.handleAPIPreview))
	mux.HandleFunc("GET /api/v1/notifications", s.requireAuth(s.handleAPINotifications))
	mux.HandleFunc("GET /api/v1/users/suggest", s.requireAuth(s.handleAPIUserSuggest))
	mux.HandleFunc("GET /posts/{id}/annotations", s.handleListAnnotations)
	mux.HandleFunc("POST /posts/{id}/annotations", s.requireAuth(s.handleCreateAnnotation))
	mux.HandleFunc("POST /annotations/{id}/delete", s.requireAuth(s.handleDeleteAnnotation))

	// Forum & Blog UI
	mux.HandleFunc("GET /{$}", s.handleHome)
	mux.HandleFunc("GET /posts/new", s.requireAuth(s.handleNewPostPage))
	mux.HandleFunc("POST /posts", s.requireAuth(s.handleCreatePost))
	mux.HandleFunc("GET /posts/{id}", s.handlePostDetail)
	mux.HandleFunc("GET /posts/{id}/edit", s.requireAuth(s.handleEditPostPage))
	mux.HandleFunc("POST /posts/{id}/edit", s.requireAuth(s.handleUpdatePost))
	mux.HandleFunc("POST /posts/{id}/delete", s.requireAuth(s.handleDeletePost))
	mux.HandleFunc("POST /posts/{id}/pin", s.requireAuth(s.handleTogglePin))
	mux.HandleFunc("POST /posts/{id}/lock", s.requireAuth(s.handleToggleLock))
	mux.HandleFunc("POST /posts/{id}/feature", s.requireAuth(s.handleToggleFeature))
	mux.HandleFunc("POST /posts/{id}/like", s.requireAuth(s.handleToggleLike))
	mux.HandleFunc("POST /posts/{id}/bookmark", s.requireAuth(s.handleToggleBookmark))
	mux.HandleFunc("POST /posts/{id}/react", s.requireAuth(s.handleTogglePostReaction))
	mux.HandleFunc("POST /posts/{id}/accept/{commentId}", s.requireAuth(s.handleAcceptComment))
	mux.HandleFunc("GET /posts/{id}/revisions", s.handlePostRevisions)
	mux.HandleFunc("POST /posts/{id}/comments", s.requireAuth(s.handleCreateComment))
	mux.HandleFunc("POST /comments/{id}/delete", s.requireAuth(s.handleDeleteComment))
	mux.HandleFunc("POST /comments/{id}/like", s.requireAuth(s.handleToggleCommentLike))
	mux.HandleFunc("POST /comments/{id}/react", s.requireAuth(s.handleToggleCommentReaction))
	mux.HandleFunc("POST /polls/{id}/vote", s.requireAuth(s.handleVotePoll))

	// Tieba Gamification, Notifications, Social & Reports
	mux.HandleFunc("POST /checkin", s.requireAuth(s.handleDailyCheckIn))
	mux.HandleFunc("POST /u/{username}/follow", s.requireAuth(s.handleToggleFollow))
	mux.HandleFunc("POST /notifications/{id}/read", s.requireAuth(s.handleMarkNotificationRead))
	mux.HandleFunc("POST /notifications/read-all", s.requireAuth(s.handleMarkAllNotificationsRead))
	mux.HandleFunc("POST /reports", s.requireAuth(s.handleCreateReport))
	mux.HandleFunc("POST /account/reports/{id}/resolve", s.requireAuth(s.handleResolveReport))

	// Search & Playground UI
	mux.HandleFunc("GET /search", s.handleSearchPage)
	mux.HandleFunc("GET /playground", s.adminEvents(s.handlePlaygroundPage))

	// Auth & Account Management UI
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /login", s.handleLoginSubmit)
	mux.HandleFunc("GET /forgot-password", s.handleForgotPasswordPage)
	mux.HandleFunc("POST /forgot-password", s.handleForgotPasswordSubmit)
	mux.HandleFunc("GET /auth/oauth/{provider}", s.handleOAuthStart)
	mux.HandleFunc("GET /auth/oauth/{provider}/callback", s.handleOAuthCallback)
	mux.HandleFunc("POST /account/oauth/{provider}/unbind", s.requireAuth(s.handleOAuthUnbind))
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
	mux.HandleFunc("POST /account/email/bind", s.requireAuth(s.handleBindEmail))
	mux.HandleFunc("POST /account/password", s.requireAuth(s.handleUpdatePassword))
	mux.HandleFunc("POST /account/logout-all", s.requireAuth(s.handleLogoutAll))
	mux.HandleFunc("POST /account/users/{id}/role", s.requireAuth(s.handleUpdateUserRole))
	mux.HandleFunc("POST /account/users/{id}/ban", s.requireAuth(s.handleToggleUserBan))
	mux.HandleFunc("POST /account/blocked-words", s.requireAuth(s.handleAddBlockedWord))
	mux.HandleFunc("POST /account/blocked-words/{id}/delete", s.requireAuth(s.handleDeleteBlockedWord))
	mux.HandleFunc("POST /account/demo-sessions/revoke", s.requireAuth(s.handleRevokeDemoSessions))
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
			return markdown.Excerpt(s, maxRunes)
		},
		"readMinutes": func(s string) int {
			return markdown.EstimateReadMinutes(s)
		},
		"levelInfo": func(xp int) level.Info {
			return level.FromXP(xp)
		},
		"trustCode": func(tl int) string {
			if tl < 0 {
				tl = 0
			}
			if tl > 3 {
				tl = 3
			}
			return fmt.Sprintf("TL%d", tl)
		},
		"postTypeLabel": func(pt string) string {
			switch pt {
			case model.PostTypeArticle:
				return "专栏文章"
			case model.PostTypeQuestion:
				return "技术问答"
			case model.PostTypeDebate:
				return "正反辩论"
			default:
				return "讨论"
			}
		},
		"checkedInToday": func(u *model.User) bool {
			if u == nil || u.LastCheckInDate == nil {
				return false
			}
			now := time.Now().UTC()
			today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
			ld := time.Date(u.LastCheckInDate.Year(), u.LastCheckInDate.Month(), u.LastCheckInDate.Day(), 0, 0, 0, 0, time.UTC)
			return ld.Equal(today)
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
		"eqInt64Ptr": func(ptr *int64, val int64) bool {
			return ptr != nil && *ptr == val
		},
	}

	pages := []string{
		"home.html",
		"missing_category.html",
		"post_detail.html",
		"post_form.html",
		"graph.html",
		"predictions.html",
		"capsules.html",
		"search.html",
		"login.html",
		"forgot_password.html",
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
		var rawToken string
		if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" {
			rawToken = cookie.Value
		} else if authHdr := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
			rawToken = strings.TrimSpace(authHdr[7:])
		}
		if rawToken != "" && s.store != nil {
			user, err := s.store.GetUserBySessionHash(r.Context(), auth.HashToken(rawToken))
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
			if wantsJSON(r) {
				s.writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录"})
				return
			}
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
	data.AssetVersion = s.assetVersion
	data.Demo = s.opts.Demo
	data.RegistrationClosed = s.opts.RegistrationClosed
	data.CanViewEvents = s.canViewEvents(data.CurrentUser)
	if c, err := r.Cookie("agora_theme"); err == nil && (c.Value == "dark" || c.Value == "light") {
		data.Theme = c.Value
	}
	if s.broker != nil {
		if data.CurrentUser != nil && data.CurrentUser.ID > 0 && !data.CurrentUser.IsDemoAccount() {
			s.broker.TouchUser(realtime.OnlineUser{
				ID:          data.CurrentUser.ID,
				Username:    data.CurrentUser.Username,
				DisplayName: data.CurrentUser.DisplayName,
			})
		}
		data.OnlineCount = s.broker.OnlineUserCount()
	}
	if data.CurrentUser != nil && data.CurrentUser.ID > 0 && s.store != nil {
		if cnt, err := s.safeUnreadCount(r.Context(), data.CurrentUser.ID); err == nil {
			data.UnreadNotifications = cnt
		}
	}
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

func (s *Server) safeUnreadCount(ctx context.Context, userID int64) (cnt int, err error) {
	defer func() {
		if recover() != nil {
			cnt, err = 0, nil
		}
	}()
	return s.store.CountUnreadNotifications(ctx, userID)
}

func (s *Server) safeTopUsers(ctx context.Context, limit int) (users []model.User) {
	defer func() {
		if recover() != nil {
			users = nil
		}
	}()
	u, err := s.store.ListTopUsersByXP(ctx, limit)
	if err != nil {
		return nil
	}
	return u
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

func computeAssetVersion() string {
	entries, err := assetsFS.ReadDir("static")
	if err != nil {
		return "dev"
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		data, err := assetsFS.ReadFile("static/" + name)
		if err != nil {
			continue
		}
		_, _ = h.Write([]byte(name))
		_, _ = h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil))[:10]
}
