package web

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/plugin"
	"github.com/LC-crypto-max/agora/internal/search"
	"github.com/LC-crypto-max/agora/internal/store"
)

type homeViewData struct {
	Categories []model.Category
	Filter     model.PostFilter
	Category   *model.Category
	Posts      []model.Post
	Total      int
	Page       int
	TotalPages int
	Stats      model.ForumStats
	Plugins    []plugin.Info
}

type postDetailViewData struct {
	Post     *model.Post
	Comments []model.Comment
}

type postFormViewData struct {
	Mode       string // "create" or "edit"
	PostID     int64
	Categories []model.Category
	CategoryID int64
	Title      string
	Tags       string
	Body       string
}

type playgroundViewData struct {
	Stats      model.ForumStats
	Plugins    []plugin.Info
	Algorithms []search.AlgorithmInfo
	Events     []plugin.Event
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status":   "degraded",
			"database": "unavailable",
		})
		return
	}
	if s.opts.PublicOrigin != "" {
		s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	stats, _ := s.store.Stats(r.Context())
	s.writeJSON(w, http.StatusOK, map[string]any{
		"status":          "ok",
		"database":        "postgresql",
		"pg_trgm_enabled": stats.PgTrgmEnabled,
		"posts":           stats.PostCount,
		"users":           stats.UserCount,
	})
}

func postFilter(q url.Values) model.PostFilter {
	sortBy := strings.TrimSpace(q.Get("sort"))
	if sortBy != "latest" && sortBy != "hot" {
		sortBy = "active"
	}
	return model.PostFilter{
		CategorySlug: strings.TrimSpace(q.Get("category")),
		Tag:          strings.TrimSpace(q.Get("tag")),
		Sort:         sortBy,
		Unanswered:   q.Get("unanswered") == "1",
	}
}

// Link carries only forum filters. Changing a filter resets pagination.
func (d homeViewData) Link(key string, value any) string {
	q := url.Values{"sort": {d.Filter.Sort}}
	if d.Filter.CategorySlug != "" {
		q.Set("category", d.Filter.CategorySlug)
	}
	if d.Filter.Tag != "" {
		q.Set("tag", d.Filter.Tag)
	}
	if d.Filter.Unanswered {
		q.Set("unanswered", "1")
	}
	if v := fmt.Sprint(value); v != "" {
		q.Set(key, v)
	} else {
		q.Del(key)
	}
	return "/?" + q.Encode()
}

func (s *Server) pageCategories(w http.ResponseWriter, r *http.Request, slug string) ([]model.Category, *model.Category, bool) {
	categories, err := s.store.ListCategories(r.Context())
	if err != nil {
		http.Error(w, "加载版块失败", http.StatusInternalServerError)
		return nil, nil, false
	}
	if slug == "" {
		return categories, nil, true
	}
	for i := range categories {
		if categories[i].Slug == slug {
			return categories, &categories[i], true
		}
	}
	s.render(w, r, "missing_category.html", http.StatusNotFound, PageData{
		Title: "版块不存在 · Agora", Nav: "home",
	})
	return nil, nil, false
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := postFilter(q)
	const pageSize = 12
	page, err := strconv.Atoi(q.Get("page"))
	if err != nil || page < 1 || page > math.MaxInt/pageSize {
		page = 1
	}
	filter.Limit = pageSize
	filter.Offset = (page - 1) * pageSize
	if u := s.currentUser(r); u != nil {
		filter.ViewerID = u.ID
	}

	categories, category, ok := s.pageCategories(w, r, filter.CategorySlug)
	if !ok {
		return
	}
	posts, total, err := s.store.ListPosts(r.Context(), filter)
	if err != nil {
		http.Error(w, "加载帖子列表失败", http.StatusInternalServerError)
		return
	}

	stats, _ := s.store.Stats(r.Context())
	totalPages := (total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}

	var plugins []plugin.Info
	if s.plugins != nil {
		plugins = s.plugins.List()
	}

	s.render(w, r, "home.html", http.StatusOK, PageData{
		Title:           "Agora · Go + PostgreSQL 开源论坛试验场",
		Nav:             "home",
		NewPostCategory: filter.CategorySlug,
		Data: homeViewData{
			Categories: categories,
			Category:   category,
			Filter:     filter,
			Posts:      posts,
			Total:      total,
			Page:       page,
			TotalPages: totalPages,
			Stats:      stats,
			Plugins:    plugins,
		},
	})
}

func (s *Server) handleNewPostPage(w http.ResponseWriter, r *http.Request) {
	categories, category, ok := s.pageCategories(w, r, strings.TrimSpace(r.URL.Query().Get("category")))
	if !ok {
		return
	}
	var defaultCatID int64
	if category != nil {
		defaultCatID = category.ID
	} else if len(categories) > 0 {
		defaultCatID = categories[0].ID
	}
	s.render(w, r, "post_form.html", http.StatusOK, PageData{
		Title: "发布新主题 · Agora",
		Nav:   "new_post",
		Data: postFormViewData{
			Mode:       "create",
			Categories: categories,
			CategoryID: defaultCatID,
		},
	})
}

func (s *Server) handleCreatePost(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无效的表单提交", http.StatusBadRequest)
		return
	}
	catID, _ := strconv.ParseInt(r.FormValue("category_id"), 10, 64)
	title := strings.TrimSpace(r.FormValue("title"))
	tagsRaw := strings.TrimSpace(r.FormValue("tags"))
	body := strings.TrimSpace(r.FormValue("body"))

	categories, _ := s.store.ListCategories(r.Context())
	renderErr := func(msg string) {
		s.render(w, r, "post_form.html", http.StatusBadRequest, PageData{
			Title: "发布新主题 · Agora",
			Nav:   "new_post",
			Error: msg,
			Data: postFormViewData{
				Mode:       "create",
				Categories: categories,
				CategoryID: catID,
				Title:      title,
				Tags:       tagsRaw,
				Body:       body,
			},
		})
	}

	if catID <= 0 {
		renderErr("请选择一个版块。")
		return
	}
	if len([]rune(title)) < 3 || len([]rune(title)) > 140 {
		renderErr("标题长度需在 3-140 个字符之间。")
		return
	}
	if len([]rune(body)) < 6 || len([]rune(body)) > 20000 {
		renderErr("正文内容需在 6-20000 个字符之间。")
		return
	}

	post := &model.Post{
		CategoryID: catID,
		AuthorID:   u.ID,
		Title:      title,
		Body:       body,
		Tags:       parseTagInput(tagsRaw),
	}
	if err := s.store.CreatePost(r.Context(), post); err != nil {
		renderErr("发布失败，请检查所选版块后重试。")
		return
	}

	s.emit(r.Context(), "post.created", u.Username, "发布了新主题："+post.Title, map[string]string{
		"post_id": strconv.FormatInt(post.ID, 10),
	})
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", post.ID), "ok", "主题发布成功")
}

func (s *Server) handlePostDetail(w http.ResponseWriter, r *http.Request) {
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var viewerID int64
	if u := s.currentUser(r); u != nil {
		viewerID = u.ID
	}
	post, err := s.store.GetPostByID(r.Context(), postID, viewerID, true)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "读取帖子失败", http.StatusInternalServerError)
		return
	}
	comments, err := s.store.ListCommentsByPost(r.Context(), postID)
	if err != nil {
		http.Error(w, "读取评论失败", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "post_detail.html", http.StatusOK, PageData{
		Title:           post.Title + " · Agora",
		Nav:             "topic",
		NewPostCategory: post.CategorySlug,
		Data: postDetailViewData{
			Post:     post,
			Comments: comments,
		},
	})
}

func (s *Server) handleEditPostPage(w http.ResponseWriter, r *http.Request) {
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
	if post.AuthorID != u.ID && !u.IsAdmin() {
		http.Error(w, "无权编辑该主题", http.StatusForbidden)
		return
	}
	categories, _ := s.store.ListCategories(r.Context())
	s.render(w, r, "post_form.html", http.StatusOK, PageData{
		Title: "编辑主题 · Agora",
		Data: postFormViewData{
			Mode:       "edit",
			PostID:     post.ID,
			Categories: categories,
			CategoryID: post.CategoryID,
			Title:      post.Title,
			Tags:       strings.Join(post.Tags, ", "),
			Body:       post.Body,
		},
	})
}

func (s *Server) handleUpdatePost(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	existing, err := s.store.GetPostByID(r.Context(), postID, u.ID, false)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if existing.AuthorID != u.ID && !u.IsAdmin() {
		http.Error(w, "无权编辑该主题", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无效的表单提交", http.StatusBadRequest)
		return
	}
	catID, _ := strconv.ParseInt(r.FormValue("category_id"), 10, 64)
	title := strings.TrimSpace(r.FormValue("title"))
	tagsRaw := strings.TrimSpace(r.FormValue("tags"))
	body := strings.TrimSpace(r.FormValue("body"))

	if catID <= 0 || len([]rune(title)) < 3 || len([]rune(title)) > 140 || len([]rune(body)) < 6 || len([]rune(body)) > 20000 {
		categories, _ := s.store.ListCategories(r.Context())
		s.render(w, r, "post_form.html", http.StatusBadRequest, PageData{
			Title: "编辑主题 · Agora",
			Error: "请检查版块、标题（3-140 字）与正文（6-20000 字）。",
			Data: postFormViewData{
				Mode:       "edit",
				PostID:     postID,
				Categories: categories,
				CategoryID: catID,
				Title:      title,
				Tags:       tagsRaw,
				Body:       body,
			},
		})
		return
	}

	existing.CategoryID = catID
	existing.Title = title
	existing.Body = body
	existing.Tags = parseTagInput(tagsRaw)
	if err := s.store.UpdatePost(r.Context(), existing); err != nil {
		http.Error(w, "更新失败", http.StatusInternalServerError)
		return
	}
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "ok", "主题已更新")
}

func (s *Server) handleTogglePin(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if !u.IsAdmin() {
		http.Error(w, "仅管理员可置顶或取消置顶", http.StatusForbidden)
		return
	}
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
	nextPinned := !post.IsPinned
	if err := s.store.SetPostPinned(r.Context(), postID, nextPinned); err != nil {
		http.Error(w, "更新置顶状态失败", http.StatusInternalServerError)
		return
	}
	action := "post.unpin"
	msg := "已取消置顶"
	if nextPinned {
		action = "post.pin"
		msg = "主题已置顶"
	}
	s.recordModeration(r.Context(), u.ID, action, "post", postID, post.Title)
	s.emit(r.Context(), "moderation."+action, u.Username, msg+"："+post.Title, nil)
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "ok", msg)
}

func (s *Server) handleToggleLock(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if !u.IsAdmin() {
		http.Error(w, "仅管理员可锁定或解锁主题", http.StatusForbidden)
		return
	}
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
	nextLocked := !post.IsLocked
	if err := s.store.SetPostLocked(r.Context(), postID, nextLocked); err != nil {
		http.Error(w, "更新锁定状态失败", http.StatusInternalServerError)
		return
	}
	action := "post.unlock"
	msg := "主题已解锁，恢复回复"
	if nextLocked {
		action = "post.lock"
		msg = "主题已锁定，禁止新回复"
	}
	s.recordModeration(r.Context(), u.ID, action, "post", postID, post.Title)
	s.emit(r.Context(), "moderation."+action, u.Username, msg+"："+post.Title, nil)
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "ok", msg)
}

func (s *Server) handleDeletePost(w http.ResponseWriter, r *http.Request) {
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
	if post.AuthorID != u.ID && !u.IsAdmin() {
		http.Error(w, "无权删除该主题", http.StatusForbidden)
		return
	}
	if err := s.store.DeletePost(r.Context(), postID); err != nil {
		http.Error(w, "删除失败", http.StatusInternalServerError)
		return
	}
	if u.IsAdmin() && post.AuthorID != u.ID {
		s.recordModeration(r.Context(), u.ID, "post.delete", "post", postID, post.Title)
	}
	s.emit(r.Context(), "post.deleted", u.Username, "删除了主题："+post.Title, nil)
	s.redirectWithFlash(w, r, "/", "ok", "主题已删除")
}

func (s *Server) handleToggleLike(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	liked, count, err := s.store.TogglePostLike(r.Context(), postID, u.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "点赞操作失败", http.StatusInternalServerError)
		return
	}
	action := "取消点赞"
	if liked {
		action = "点赞了主题"
	}
	s.emit(r.Context(), "post.liked", u.Username, fmt.Sprintf("%s #%d（当前 %d 赞）", action, postID, count), nil)
	http.Redirect(w, r, fmt.Sprintf("/posts/%d", postID), http.StatusSeeOther)
}

func (s *Server) handleCreateComment(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	post, err := s.store.GetPostByID(r.Context(), postID, u.ID, false)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "读取主题失败", http.StatusInternalServerError)
		return
	}
	if post.IsLocked && !u.IsAdmin() {
		http.Error(w, "该主题已锁定，暂不接受新回复", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无效的表单提交", http.StatusBadRequest)
		return
	}
	body := strings.TrimSpace(r.FormValue("body"))
	if len([]rune(body)) < 2 || len([]rune(body)) > 5000 {
		s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "err", "回复内容需在 2-5000 个字符之间")
		return
	}
	cm := &model.Comment{
		PostID:   postID,
		AuthorID: u.ID,
		Body:     body,
	}
	if err := s.store.CreateComment(r.Context(), cm); err != nil {
		s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "err", "发表回复失败")
		return
	}
	s.emit(r.Context(), "comment.created", u.Username, fmt.Sprintf("在主题 #%d 发表了回复", postID), nil)
	http.Redirect(w, r, fmt.Sprintf("/posts/%d#comment-%d", postID, cm.ID), http.StatusSeeOther)
}

func (s *Server) handleDeleteComment(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	commentID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	cm, err := s.store.GetCommentByID(r.Context(), commentID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if cm.AuthorID != u.ID && !u.IsAdmin() {
		http.Error(w, "无权删除该回复", http.StatusForbidden)
		return
	}
	if err := s.store.DeleteComment(r.Context(), commentID); err != nil {
		http.Error(w, "删除回复失败", http.StatusInternalServerError)
		return
	}
	if u.IsAdmin() && cm.AuthorID != u.ID {
		s.recordModeration(r.Context(), u.ID, "comment.delete", "comment", commentID, fmt.Sprintf("post #%d", cm.PostID))
	}
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", cm.PostID), "ok", "回复已删除")
}

func (s *Server) handlePlaygroundPage(w http.ResponseWriter, r *http.Request) {
	stats, _ := s.store.Stats(r.Context())
	var plugins []plugin.Info
	if s.plugins != nil {
		plugins = s.plugins.List()
	}
	var events []plugin.Event
	if s.audit != nil {
		events = s.audit.RecentEvents(30)
	}
	s.render(w, r, "playground.html", http.StatusOK, PageData{
		Title: "试验场控制台 · Agora",
		Nav:   "playground",
		Data: playgroundViewData{
			Stats:      stats,
			Plugins:    plugins,
			Algorithms: s.search.Algorithms(),
			Events:     events,
		},
	})
}

func (s *Server) handleAPIPosts(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	filter := postFilter(r.URL.Query())
	filter.Limit = limit
	posts, total, err := s.store.ListPosts(r.Context(), filter)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "加载帖子失败"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"total": total,
		"posts": posts,
	})
}

func (s *Server) handleAPIPlugins(w http.ResponseWriter, r *http.Request) {
	var plugins []plugin.Info
	if s.plugins != nil {
		plugins = s.plugins.List()
	}
	var events []plugin.Event
	if s.audit != nil {
		events = s.audit.RecentEvents(20)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"plugins":    plugins,
		"algorithms": s.search.Algorithms(),
		"events":     events,
	})
}

func parseTagInput(raw string) []string {
	replacer := strings.NewReplacer("，", ",", "；", ",", ";", ",")
	parts := strings.Split(replacer.Replace(raw), ",")
	var out []string
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
