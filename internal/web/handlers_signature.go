package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/level"
	"github.com/LC-crypto-max/agora/internal/markdown"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/realtime"
	"github.com/LC-crypto-max/agora/internal/store"
)

type graphViewData struct {
	Stats      model.ForumStats
	Categories []model.Category
}

// handleGraphPage renders Agora's signature interactive Knowledge Graph explorer (/graph).
func (s *Server) handleGraphPage(w http.ResponseWriter, r *http.Request) {
	stats, _ := s.store.Stats(r.Context())
	cats, _ := s.store.ListCategories(r.Context())
	s.render(w, r, "graph.html", http.StatusOK, PageData{
		Title:           "社区知识图谱 · Agora",
		MetaDescription: "探索 Agora 社区的主题双向链接、专栏连载与标签星系图谱",
		Nav:             "graph",
		Data: graphViewData{
			Stats:      stats,
			Categories: cats,
		},
	})
}

func (s *Server) handleAPIGraph(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 120 {
		limit = 60
	}
	graph, err := s.store.GetKnowledgeGraph(r.Context(), limit)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "加载知识图谱失败"})
		return
	}
	s.writeJSON(w, http.StatusOK, graph)
}

// handleListAnnotations returns paragraph-level marginalia annotations for a post.
func (s *Server) handleListAnnotations(w http.ResponseWriter, r *http.Request) {
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	anns, err := s.store.ListParagraphAnnotations(r.Context(), postID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "加载段落批注失败"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"annotations": anns})
}

// handleCreateAnnotation creates a Medium/Hypothes.is-style margin note anchored to a paragraph.
func (s *Server) handleCreateAnnotation(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	post, err := s.store.GetPostByID(r.Context(), postID, u.ID, false)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if post.IsLocked && !u.IsAdmin() {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "主题已锁定"})
		return
	}

	var paraKey, quoteText, body string
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var p struct {
			ParagraphKey string `json:"paragraph_key"`
			QuoteText    string `json:"quote_text"`
			Body         string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 JSON 请求"})
			return
		}
		paraKey = strings.TrimSpace(p.ParagraphKey)
		quoteText = strings.TrimSpace(p.QuoteText)
		body = strings.TrimSpace(p.Body)
	} else {
		paraKey = strings.TrimSpace(r.FormValue("paragraph_key"))
		quoteText = strings.TrimSpace(r.FormValue("quote_text"))
		body = strings.TrimSpace(r.FormValue("body"))
	}

	if paraKey == "" || len(paraKey) > 24 || len([]rune(body)) < 2 || len([]rune(body)) > 1000 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "批注内容需在 2-1000 字之间"})
		return
	}
	if s.filter != nil {
		res := s.filter.SanitizePublicText(body)
		if res.Blocked {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": res.Reason})
			return
		}
		body = res.CleanText
	}
	if len([]rune(quoteText)) > 200 {
		quoteText = string([]rune(quoteText)[:200])
	}

	ann := &model.ParagraphAnnotation{
		PostID:            postID,
		ParagraphKey:      paraKey,
		QuoteText:         quoteText,
		AuthorID:          u.ID,
		AuthorUsername:    u.Username,
		AuthorDisplayName: u.DisplayName,
		AuthorXP:          u.XP,
		Body:              body,
	}
	if err := s.store.CreateParagraphAnnotation(r.Context(), ann); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存段落批注失败"})
		return
	}
	_, _ = s.store.AddUserXP(r.Context(), u.ID, 4)
	if post.AuthorID != u.ID {
		s.notifyUser(r.Context(), post.AuthorID, u.ID, "annotation", &postID, nil,
			fmt.Sprintf("%s 在你的《%s》中添加了一条段落批注", u.DisplayName, post.Title))
	}
	s.broker.PublishWithNotify(r.Context(), realtime.Message{
		Channel: fmt.Sprintf("post:%d", postID),
		Event:   "annotation",
		Data:    map[string]any{"post_id": postID, "paragraph_key": paraKey, "annotation": ann},
	})
	s.emit(r.Context(), "annotation.created", u.Username, fmt.Sprintf("在主题 #%d 添加了段落批注（%s）", postID, paraKey), nil)
	s.writeJSON(w, http.StatusCreated, map[string]any{"annotation": ann})
}

func (s *Server) handleDeleteAnnotation(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	annID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.store.DeleteParagraphAnnotation(r.Context(), annID, u.ID, u.IsAdmin()); err != nil {
		if errors.Is(err, store.ErrForbidden) {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "无权删除此批注"})
			return
		}
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "批注不存在"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleAPIPostDetail provides a full JSON representation for Mobile / Desktop native clients.
func (s *Server) handleAPIPostDetail(w http.ResponseWriter, r *http.Request) {
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "主题不存在"})
		return
	}
	var viewerID int64
	if u := s.currentUser(r); u != nil {
		viewerID = u.ID
	}
	post, err := s.store.GetPostByID(r.Context(), postID, viewerID, true)
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "主题不存在"})
		return
	}
	comments, _ := s.store.ListCommentsFiltered(r.Context(), model.CommentFilter{PostID: postID, ViewerID: viewerID, Sort: "asc"})
	backlinks, _ := s.store.ListPostBacklinks(r.Context(), postID)
	annotations, _ := s.store.ListParagraphAnnotations(r.Context(), postID)
	poll, _ := s.store.GetPollByPost(r.Context(), postID, viewerID)
	rendered := s.md.RenderPost(post.Body)

	s.writeJSON(w, http.StatusOK, map[string]any{
		"post":          post,
		"rendered_html": string(rendered.HTML),
		"toc":           rendered.TOC,
		"read_minutes":  rendered.ReadMinutes,
		"comments":      comments,
		"backlinks":     backlinks,
		"annotations":   annotations,
		"poll":          poll,
		"readers":       s.broker.SubscriberCount(fmt.Sprintf("post:%d", postID)),
	})
}

// handleAPIAuthLogin issues a Bearer session token for Mobile (Capacitor/Flutter) & Windows Desktop clients.
func (s *Server) handleAPIAuthLogin(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 JSON 请求"})
			return
		}
	} else {
		payload.Login = r.FormValue("login")
		payload.Password = r.FormValue("password")
	}
	login := strings.TrimSpace(payload.Login)
	if login == "" || payload.Password == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入账号和密码"})
		return
	}
	if locked, wait := s.loginGuard.Check(login); locked {
		mins := int(wait.Minutes()) + 1
		s.writeJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": fmt.Sprintf("该账号连续输错密码次数过多，已临时保护锁定，请约 %d 分钟后再试", mins),
		})
		return
	}
	user, err := s.store.GetUserByLogin(r.Context(), login)
	if err != nil || !auth.VerifyPassword(user.PasswordHash, payload.Password) {
		if err != nil {
			auth.VerifyDummyPassword(payload.Password)
		}
		s.loginGuard.RecordFailure(login)
		if err == nil && user != nil && !strings.EqualFold(login, user.Username) {
			s.loginGuard.RecordFailure(user.Username)
		}
		s.writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "账号或密码不正确"})
		return
	}
	if user.IsBanned {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "账号已被停用"})
		return
	}
	s.loginGuard.Reset(login, user.Username, user.Email)
	rawToken, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "生成会话令牌失败"})
		return
	}
	expiresAt := time.Now().Add(auth.SessionTTL)
	if err := s.store.CreateSession(r.Context(), &model.Session{
		TokenHash: tokenHash,
		UserID:    user.ID,
		UserAgent: r.UserAgent(),
		IPAddress: r.RemoteAddr,
		ExpiresAt: expiresAt,
	}); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "创建会话失败"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"token":      rawToken,
		"expires_at": expiresAt,
		"user":       user,
		"level":      level.FromXP(user.XP),
	})
}

func (s *Server) handleAPIAuthMe(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if u == nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未登录"})
		return
	}
	unread, _ := s.safeUnreadCount(r.Context(), u.ID)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"user":   u,
		"level":  level.FromXP(u.XP),
		"unread": unread,
	})
}

// handleWebManifest serves the PWA manifest so Android / iOS / Windows Edge can install Agora as an App.
func (s *Server) handleWebManifest(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte(`{
  "name": "Agora 知识社区与专栏博客",
  "short_name": "Agora",
  "description": "融合贴吧楼中楼、知识图谱双链、结构化辩论与段落批注的新一代多端社区",
  "start_url": "/",
  "scope": "/",
  "display": "standalone",
  "background_color": "#0b1120",
  "theme_color": "#3457d5",
  "orientation": "portrait-primary",
  "icons": [
    {
      "src": "/static/icon.svg",
      "sizes": "any",
      "type": "image/svg+xml",
      "purpose": "any maskable"
    }
  ]
}`))
}

// handleServiceWorker serves a network-first Service Worker so updated CSS/JS always load immediately.
func (s *Server) handleServiceWorker(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, max-age=0")
	w.Header().Set("Service-Worker-Allowed", "/")
	_, _ = w.Write([]byte(`const CACHE_NAME = 'agora-shell-v2';
self.addEventListener('install', event => {
  event.waitUntil(self.skipWaiting());
});
self.addEventListener('activate', event => {
  event.waitUntil(
    caches.keys().then(keys => Promise.all(keys.filter(k => k !== CACHE_NAME).map(k => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});
self.addEventListener('fetch', event => {
  const req = event.request;
  if (req.method !== 'GET') return;
  const url = new URL(req.url);
  if (url.pathname.startsWith('/static/')) {
    event.respondWith(
      fetch(req).then(res => {
        const clone = res.clone();
        caches.open(CACHE_NAME).then(c => c.put(req, clone));
        return res;
      }).catch(() => caches.match(req))
    );
  }
});
`))
}

func (s *Server) syncWikiLinksForPost(r *http.Request, postID int64, body string) {
	refs := markdown.ExtractWikiLinks(body)
	if len(refs) == 0 {
		_ = s.store.SyncPostLinks(r.Context(), postID, nil, nil)
		return
	}
	var ids []int64
	var titles []string
	for _, ref := range refs {
		if ref.PostID > 0 {
			ids = append(ids, ref.PostID)
		} else if ref.TitleQuery != "" {
			titles = append(titles, ref.TitleQuery)
		}
	}
	_ = s.store.SyncPostLinks(r.Context(), postID, ids, titles)
}
