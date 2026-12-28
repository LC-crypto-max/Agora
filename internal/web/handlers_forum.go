package web

import (
	"errors"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LC-crypto-max/agora/internal/level"
	"github.com/LC-crypto-max/agora/internal/markdown"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/plugin"
	"github.com/LC-crypto-max/agora/internal/realtime"
	"github.com/LC-crypto-max/agora/internal/search"
	"github.com/LC-crypto-max/agora/internal/store"
)

type homeViewData struct {
	Categories        []model.Category
	Filter            model.PostFilter
	Category          *model.Category
	Posts             []model.Post
	SpotlightPost     *model.Post
	HotTags           []model.TagStat
	ActivePredictions []model.Prediction
	OnlineCount       int
	OnlineUsers       []realtime.OnlineUser
	Total             int
	Page              int
	TotalPages        int
	Stats             model.ForumStats
	Plugins           []plugin.Info
	TopUsers          []model.User
}

type postDetailViewData struct {
	Post            *model.Post
	RenderedBody    template.HTML
	TOC             []markdown.Heading
	ReadMinutes     int
	Comments        []model.Comment
	Backlinks       []model.PostBacklink
	Annotations     []model.ParagraphAnnotation
	AnnotationsJSON string
	Poll            *model.Poll
	SeriesPosts     []model.Post
	OnlyOP          bool
	StanceFilter    string
	CommentSort     string
	ProCount        int
	ConCount        int
	ProPercent      int
	ConPercent      int
	LiveReaders     int
	AuthorFollowers int
	FollowedAuthor  bool
	TotalFloors     int
}

type postFormViewData struct {
	Mode         string // "create" or "edit"
	PostID       int64
	Categories   []model.Category
	CategoryID   int64
	PostType     string
	CoverURL     string
	SeriesName   string
	ProLabel     string
	ConLabel     string
	BountyXP     int
	Title        string
	Tags         string
	Body         string
	PollQuestion string
	PollOptions  string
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
	resp := map[string]any{
		"status":          "ok",
		"database":        "postgresql",
		"pg_trgm_enabled": stats.PgTrgmEnabled,
		"posts":           stats.PostCount,
		"users":           stats.UserCount,
	}
	if cp, ok := s.store.(store.CacheStatsProvider); ok {
		resp["cache"] = cp.CacheStats()
	} else {
		resp["cache"] = map[string]any{"enabled": false, "backend": "none"}
	}
	s.writeJSON(w, http.StatusOK, resp)
}

func postFilter(q url.Values) model.PostFilter {
	sortBy := strings.TrimSpace(q.Get("sort"))
	switch sortBy {
	case "latest", "hot", "recommend", "active":
	default:
		sortBy = "active"
	}
	pt := strings.TrimSpace(q.Get("type"))
	if pt != model.PostTypeDiscussion && pt != model.PostTypeArticle && pt != model.PostTypeQuestion && pt != model.PostTypeDebate {
		pt = ""
	}
	return model.PostFilter{
		CategorySlug:   strings.TrimSpace(q.Get("category")),
		PostType:       pt,
		SeriesName:     strings.TrimSpace(q.Get("series")),
		Tag:            strings.TrimSpace(q.Get("tag")),
		Sort:           sortBy,
		Unanswered:     q.Get("unanswered") == "1",
		Featured:       q.Get("featured") == "1",
		FollowingOnly:  q.Get("following") == "1",
		BookmarkedOnly: q.Get("bookmarked") == "1",
	}
}

// Link carries only forum filters. Changing a filter resets pagination.
func (d homeViewData) Link(key string, value any) string {
	q := url.Values{"sort": {d.Filter.Sort}}
	if d.Filter.CategorySlug != "" {
		q.Set("category", d.Filter.CategorySlug)
	}
	if d.Filter.PostType != "" {
		q.Set("type", d.Filter.PostType)
	}
	if d.Filter.SeriesName != "" {
		q.Set("series", d.Filter.SeriesName)
	}
	if d.Filter.Tag != "" {
		q.Set("tag", d.Filter.Tag)
	}
	if d.Filter.Unanswered {
		q.Set("unanswered", "1")
	}
	if d.Filter.Featured {
		q.Set("featured", "1")
	}
	if d.Filter.FollowingOnly {
		q.Set("following", "1")
	}
	if d.Filter.BookmarkedOnly {
		q.Set("bookmarked", "1")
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
	} else {
		filter.FollowingOnly = false
		filter.BookmarkedOnly = false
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
	topUsers := s.safeTopUsers(r.Context(), 5)
	hotTags := s.safeHotTags(r.Context(), 12)
	activePreds := s.safePredictions(r.Context(), filter.ViewerID, 2)
	var spotlight *model.Post
	if len(posts) > 0 {
		// Prefer a non-pinned lively/featured/debate post so Spotlight doesn't duplicate the pinned top row.
		bestIdx := -1
		bestScore := -1
		for i := range posts {
			if posts[i].IsPinned {
				continue
			}
			score := posts[i].LikeCount*2 + posts[i].CommentCount*3
			if posts[i].IsFeatured {
				score += 20
			}
			if posts[i].PostType == model.PostTypeDebate {
				score += 10
			}
			if bestIdx == -1 || score > bestScore {
				bestIdx = i
				bestScore = score
			}
		}
		if bestIdx >= 0 {
			spotlight = &posts[bestIdx]
		} else {
			spotlight = &posts[0]
		}
	}
	if u := s.currentUser(r); u != nil && u.ID > 0 && !u.IsDemoAccount() && s.broker != nil {
		s.broker.TouchUser(realtime.OnlineUser{
			ID:          u.ID,
			Username:    u.Username,
			DisplayName: u.DisplayName,
		})
	}
	onlineUsers := s.broker.OnlineUsers()
	onlineCount := len(onlineUsers)
	totalPages := (total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}

	var plugins []plugin.Info
	if s.plugins != nil {
		plugins = s.plugins.List()
	}

	title := "全部讨论 · Agora 社区"
	if category != nil {
		title = category.Name + " · Agora"
	} else if filter.PostType == model.PostTypeArticle {
		title = "专栏文章 · Agora"
	} else if filter.Featured {
		title = "精品区 · Agora"
	}

	s.render(w, r, "home.html", http.StatusOK, PageData{
		Title:           title,
		MetaDescription: "Agora 现代开源社区与技术博客：支持贴吧楼中楼、Markdown 专栏、实时推送与智能推荐",
		Nav:             "home",
		NewPostCategory: filter.CategorySlug,
		Data: homeViewData{
			Categories:        categories,
			Category:          category,
			Filter:            filter,
			Posts:             posts,
			SpotlightPost:     spotlight,
			HotTags:           hotTags,
			ActivePredictions: activePreds,
			OnlineCount:       onlineCount,
			OnlineUsers:       onlineUsers,
			Total:             total,
			Page:              page,
			TotalPages:        totalPages,
			Stats:             stats,
			Plugins:           plugins,
			TopUsers:          topUsers,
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
	pt := strings.TrimSpace(r.URL.Query().Get("type"))
	if pt != model.PostTypeArticle && pt != model.PostTypeQuestion && pt != model.PostTypeDebate {
		pt = model.PostTypeDiscussion
	}
	s.render(w, r, "post_form.html", http.StatusOK, PageData{
		Title: "发布新内容 · Agora",
		Nav:   "new_post",
		Data: postFormViewData{
			Mode:       "create",
			Categories: categories,
			CategoryID: defaultCatID,
			PostType:   pt,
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
	postType := strings.TrimSpace(r.FormValue("post_type"))
	if postType != model.PostTypeArticle && postType != model.PostTypeQuestion && postType != model.PostTypeDebate {
		postType = model.PostTypeDiscussion
	}
	coverURL := sanitizeMediaURL(r.FormValue("cover_url"))
	seriesName := strings.TrimSpace(r.FormValue("series_name"))
	if len([]rune(seriesName)) > 60 {
		seriesName = string([]rune(seriesName)[:60])
	}
	proLabel := strings.TrimSpace(r.FormValue("pro_label"))
	conLabel := strings.TrimSpace(r.FormValue("con_label"))
	if postType == model.PostTypeDebate {
		if proLabel == "" {
			proLabel = "支持正方"
		}
		if conLabel == "" {
			conLabel = "支持反方"
		}
	}
	bountyXP, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("bounty_xp")))
	if postType != model.PostTypeQuestion || bountyXP < 0 {
		bountyXP = 0
	}
	if bountyXP > 500 {
		bountyXP = 500
	}
	title := strings.TrimSpace(r.FormValue("title"))
	tagsRaw := strings.TrimSpace(r.FormValue("tags"))
	body := strings.TrimSpace(r.FormValue("body"))
	pollQuestion := strings.TrimSpace(r.FormValue("poll_question"))
	pollOptionsRaw := strings.TrimSpace(r.FormValue("poll_options"))

	categories, _ := s.store.ListCategories(r.Context())
	renderErr := func(msg string) {
		s.render(w, r, "post_form.html", http.StatusBadRequest, PageData{
			Title: "发布新内容 · Agora",
			Nav:   "new_post",
			Error: msg,
			Data: postFormViewData{
				Mode:         "create",
				Categories:   categories,
				CategoryID:   catID,
				PostType:     postType,
				CoverURL:     coverURL,
				SeriesName:   seriesName,
				Title:        title,
				Tags:         tagsRaw,
				Body:         body,
				PollQuestion: pollQuestion,
				PollOptions:  pollOptionsRaw,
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
	if s.filter != nil {
		tRes := s.filter.SanitizePublicText(title)
		bRes := s.filter.SanitizePublicText(body)
		tagRes := s.filter.SanitizePublicText(tagsRaw)
		if tRes.Blocked || bRes.Blocked || tagRes.Blocked {
			renderErr("发布内容触发社区屏蔽词规范，请修改后再提交。")
			return
		}
		title, body, tagsRaw = tRes.CleanText, bRes.CleanText, tagRes.CleanText
	}

	post := &model.Post{
		CategoryID: catID,
		AuthorID:   u.ID,
		PostType:   postType,
		CoverURL:   coverURL,
		SeriesName: seriesName,
		ProLabel:   proLabel,
		ConLabel:   conLabel,
		Title:      title,
		Body:       body,
		Tags:       parseTagInput(tagsRaw),
	}
	if err := s.store.CreatePost(r.Context(), post); err != nil {
		renderErr("发布失败，请检查所选版块后重试。")
		return
	}

	// Optional XP bounty staking for questions
	bountyNote := ""
	if bountyXP > 0 {
		if err := s.store.StakePostBounty(r.Context(), u.ID, post.ID, bountyXP); err == nil {
			bountyNote = fmt.Sprintf("，已质押 %d XP 悬赏", bountyXP)
		}
	}

	// Sync [[wikilink]] bidirectional graph edges
	s.syncWikiLinksForPost(r, post.ID, body)

	// Optional embedded poll
	if pollQuestion != "" && pollOptionsRaw != "" {
		lines := strings.Split(strings.ReplaceAll(pollOptionsRaw, "\r\n", "\n"), "\n")
		var opts []string
		for _, line := range lines {
			if t := strings.TrimSpace(line); t != "" {
				opts = append(opts, t)
			}
		}
		if len(opts) >= 2 {
			_, _ = s.store.CreatePoll(r.Context(), post.ID, pollQuestion, opts)
		}
	}

	// Award XP & notify @mentions
	xpGain := level.XPCreatePost
	if postType == model.PostTypeArticle {
		xpGain = level.XPCreateArticle
	}
	_, _ = s.store.AddUserXP(r.Context(), u.ID, xpGain)
	mentions := markdown.ExtractMentions(body)
	s.notifyMentions(r.Context(), u, mentions, post.ID, nil, post.Title, map[int64]bool{u.ID: true})

	s.emit(r.Context(), "post.created", u.Username, "发布了新主题："+post.Title, map[string]string{
		"post_id":   strconv.FormatInt(post.ID, 10),
		"post_type": postType,
	})
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", post.ID), "ok", fmt.Sprintf("发布成功（+%d 经验%s）", xpGain, bountyNote))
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

	onlyOP := r.URL.Query().Get("only_op") == "1"
	stanceFilter := strings.TrimSpace(r.URL.Query().Get("stance"))
	if stanceFilter != model.StancePro && stanceFilter != model.StanceCon && stanceFilter != model.StanceNeutral {
		stanceFilter = ""
	}
	commentSort := strings.TrimSpace(r.URL.Query().Get("csort"))
	if commentSort != "desc" && commentSort != "hot" {
		commentSort = "asc"
	}

	comments, err := s.store.ListCommentsFiltered(r.Context(), model.CommentFilter{
		PostID:   postID,
		ViewerID: viewerID,
		OnlyOP:   onlyOP,
		Stance:   stanceFilter,
		Sort:     commentSort,
	})
	if err != nil {
		http.Error(w, "读取评论失败", http.StatusInternalServerError)
		return
	}

	renderedPost := s.md.RenderPost(post.Body)
	var proCount, conCount int
	for i := range comments {
		if comments[i].Stance == model.StancePro {
			proCount++
		} else if comments[i].Stance == model.StanceCon {
			conCount++
		}
		if !comments[i].IsDeleted {
			comments[i].RenderedHTML = s.md.Render(comments[i].Body).HTML
		}
		for j := range comments[i].SubReplies {
			comments[i].SubReplies[j].RenderedHTML = s.md.Render(comments[i].SubReplies[j].Body).HTML
		}
	}
	proPct, conPct := 50, 50
	if totalStance := proCount + conCount; totalStance > 0 {
		proPct = (proCount * 100) / totalStance
		conPct = 100 - proPct
	}

	backlinks, _ := s.store.ListPostBacklinks(r.Context(), postID)
	annotations, _ := s.store.ListParagraphAnnotations(r.Context(), postID)
	poll, _ := s.store.GetPollByPost(r.Context(), postID, viewerID)
	var seriesPosts []model.Post
	if post.SeriesName != "" {
		seriesPosts, _ = s.store.ListSeriesPosts(r.Context(), post.SeriesName)
	}
	authorFollowers, _, followedAuthor, _ := s.store.GetFollowStats(r.Context(), post.AuthorID, viewerID)
	liveReaders := s.broker.SubscriberCount(fmt.Sprintf("post:%d", postID))

	maxFloor := len(comments) + 1
	for _, cm := range comments {
		if cm.FloorNo > maxFloor {
			maxFloor = cm.FloorNo
		}
	}

	s.render(w, r, "post_detail.html", http.StatusOK, PageData{
		Title:           post.Title + " · Agora",
		MetaDescription: markdown.Excerpt(post.Body, 160),
		MetaImage:       post.CoverURL,
		Nav:             "topic",
		NewPostCategory: post.CategorySlug,
		Data: postDetailViewData{
			Post:            post,
			RenderedBody:    renderedPost.HTML,
			TOC:             renderedPost.TOC,
			ReadMinutes:     renderedPost.ReadMinutes,
			Comments:        comments,
			Backlinks:       backlinks,
			Annotations:     annotations,
			Poll:            poll,
			SeriesPosts:     seriesPosts,
			OnlyOP:          onlyOP,
			StanceFilter:    stanceFilter,
			CommentSort:     commentSort,
			ProCount:        proCount,
			ConCount:        conCount,
			ProPercent:      proPct,
			ConPercent:      conPct,
			LiveReaders:     liveReaders,
			AuthorFollowers: authorFollowers,
			FollowedAuthor:  followedAuthor,
			TotalFloors:     maxFloor,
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
			PostType:   post.PostType,
			CoverURL:   post.CoverURL,
			SeriesName: post.SeriesName,
			ProLabel:   post.ProLabel,
			ConLabel:   post.ConLabel,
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
	postType := strings.TrimSpace(r.FormValue("post_type"))
	if postType != model.PostTypeArticle && postType != model.PostTypeQuestion && postType != model.PostTypeDebate {
		postType = existing.PostType
	}
	coverURL := sanitizeMediaURL(r.FormValue("cover_url"))
	seriesName := strings.TrimSpace(r.FormValue("series_name"))
	title := strings.TrimSpace(r.FormValue("title"))
	tagsRaw := strings.TrimSpace(r.FormValue("tags"))
	body := strings.TrimSpace(r.FormValue("body"))
	editSummary := strings.TrimSpace(r.FormValue("edit_summary"))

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
				PostType:   postType,
				CoverURL:   coverURL,
				SeriesName: seriesName,
				Title:      title,
				Tags:       tagsRaw,
				Body:       body,
			},
		})
		return
	}
	if s.filter != nil {
		tRes := s.filter.SanitizePublicText(title)
		bRes := s.filter.SanitizePublicText(body)
		if tRes.Blocked || bRes.Blocked {
			categories, _ := s.store.ListCategories(r.Context())
			s.render(w, r, "post_form.html", http.StatusBadRequest, PageData{
				Title: "编辑主题 · Agora",
				Error: "修改内容触发社区屏蔽词规范，请调整后再保存。",
				Data: postFormViewData{
					Mode:       "edit",
					PostID:     postID,
					Categories: categories,
					CategoryID: catID,
					PostType:   postType,
					CoverURL:   coverURL,
					SeriesName: seriesName,
					Title:      title,
					Tags:       tagsRaw,
					Body:       body,
				},
			})
			return
		}
		title, body = tRes.CleanText, bRes.CleanText
	}

	// Snapshot previous version into post_revisions before overwriting.
	editorID := u.ID
	_ = s.store.CreatePostRevision(r.Context(), &model.PostRevision{
		PostID:   existing.ID,
		EditorID: &editorID,
		Title:    existing.Title,
		Body:     existing.Body,
		Summary:  editSummary,
	})

	existing.CategoryID = catID
	existing.PostType = postType
	existing.CoverURL = coverURL
	existing.SeriesName = seriesName
	existing.ProLabel = strings.TrimSpace(r.FormValue("pro_label"))
	existing.ConLabel = strings.TrimSpace(r.FormValue("con_label"))
	existing.Title = title
	existing.Body = body
	existing.Tags = parseTagInput(tagsRaw)
	if err := s.store.UpdatePost(r.Context(), existing); err != nil {
		http.Error(w, "更新失败", http.StatusInternalServerError)
		return
	}
	s.syncWikiLinksForPost(r, postID, body)
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "ok", "主题已更新（历史版本已归档）")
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
	post, _ := s.store.GetPostByID(r.Context(), postID, u.ID, false)
	liked, count, err := s.store.TogglePostLike(r.Context(), postID, u.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "点赞操作失败", http.StatusInternalServerError)
		return
	}
	if liked && post != nil && post.AuthorID != u.ID {
		_, _ = s.store.AddUserXP(r.Context(), post.AuthorID, level.XPReceiveLike)
	}
	action := "取消点赞"
	if liked {
		action = "点赞了主题"
	}
	s.emit(r.Context(), "post.liked", u.Username, fmt.Sprintf("%s #%d（当前 %d 赞）", action, postID, count), nil)
	s.broker.PublishWithNotify(r.Context(), realtime.Message{
		Channel: fmt.Sprintf("post:%d", postID),
		Event:   "post_like",
		Data:    map[string]any{"post_id": postID, "like_count": count},
	})
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"liked":      liked,
			"like_count": count,
		})
		return
	}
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
		if wantsJSON(r) {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "回复内容需在 2-5000 个字符之间"})
			return
		}
		s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "err", "回复内容需在 2-5000 个字符之间")
		return
	}
	if ok, wait := s.throttle.Allow(fmt.Sprintf("comment:%d", u.ID), 5, 15*time.Second); !ok {
		hint := fmt.Sprintf("回复有点频繁，请稍等 %s 后再发", waitSecondsText(wait))
		if wantsJSON(r) {
			s.writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": hint})
			return
		}
		s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "err", hint)
		return
	}
	if s.filter != nil {
		cRes := s.filter.SanitizePublicText(body)
		if cRes.Blocked {
			if wantsJSON(r) {
				s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": cRes.Reason})
				return
			}
			s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "err", cRes.Reason)
			return
		}
		body = cRes.CleanText
	}

	stance := strings.TrimSpace(r.FormValue("stance"))
	if stance != model.StancePro && stance != model.StanceCon {
		stance = model.StanceNeutral
	}
	cm := &model.Comment{
		PostID:   postID,
		AuthorID: u.ID,
		Body:     body,
		Stance:   stance,
	}
	if rootStr := strings.TrimSpace(r.FormValue("root_comment_id")); rootStr != "" {
		if rid, err := strconv.ParseInt(rootStr, 10, 64); err == nil && rid > 0 {
			cm.RootCommentID = &rid
		}
	}
	if replyToStr := strings.TrimSpace(r.FormValue("reply_to_user_id")); replyToStr != "" {
		if ruid, err := strconv.ParseInt(replyToStr, 10, 64); err == nil && ruid > 0 {
			cm.ReplyToUserID = &ruid
		}
	}

	if err := s.store.CreateComment(r.Context(), cm); err != nil {
		if errors.Is(err, store.ErrForbidden) {
			http.Error(w, "不支持对楼中楼继续嵌套", http.StatusBadRequest)
			return
		}
		s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "err", "发表回复失败")
		return
	}

	// Award XP
	_, _ = s.store.AddUserXP(r.Context(), u.ID, level.XPCreateComment)

	// Notifications: post author, parent floor author, reply-to user, and @mentions
	notified := map[int64]bool{u.ID: true}
	if !notified[post.AuthorID] {
		s.notifyUser(r.Context(), post.AuthorID, u.ID, "reply", &postID, &cm.ID,
			fmt.Sprintf("%s 回复了你的主题《%s》", u.DisplayName, post.Title))
		notified[post.AuthorID] = true
	}
	if cm.RootCommentID != nil {
		if parent, err := s.store.GetCommentByID(r.Context(), *cm.RootCommentID); err == nil && !notified[parent.AuthorID] {
			s.notifyUser(r.Context(), parent.AuthorID, u.ID, "sub_reply", &postID, &cm.ID,
				fmt.Sprintf("%s 在《%s》的 #%d楼 回复了你", u.DisplayName, post.Title, parent.FloorNo))
			notified[parent.AuthorID] = true
		}
	}
	if cm.ReplyToUserID != nil && !notified[*cm.ReplyToUserID] {
		s.notifyUser(r.Context(), *cm.ReplyToUserID, u.ID, "sub_reply", &postID, &cm.ID,
			fmt.Sprintf("%s 在《%s》的楼中楼回复了你", u.DisplayName, post.Title))
		notified[*cm.ReplyToUserID] = true
	}
	s.notifyMentions(r.Context(), u, markdown.ExtractMentions(body), postID, &cm.ID, post.Title, notified)

	// Push live SSE update to all viewers on this post
	s.broker.PublishWithNotify(r.Context(), realtime.Message{
		Channel: fmt.Sprintf("post:%d", postID),
		Event:   "new_reply",
		Data: map[string]any{
			"post_id":         postID,
			"comment_id":      cm.ID,
			"floor_no":        cm.FloorNo,
			"root_comment_id": cm.RootCommentID,
			"author":          u.DisplayName,
			"author_id":       u.ID,
		},
	})

	s.emit(r.Context(), "comment.created", u.Username, fmt.Sprintf("在主题 #%d 发表了回复", postID), nil)
	redirectURL := fmt.Sprintf("/posts/%d#comment-%d", postID, cm.ID)
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusCreated, map[string]any{
			"id":              cm.ID,
			"floor_no":        cm.FloorNo,
			"root_comment_id": cm.RootCommentID,
			"rendered_html":   string(s.md.Render(cm.Body).HTML),
			"author_name":     u.DisplayName,
			"author_username": u.Username,
			"redirect_url":    redirectURL,
		})
		return
	}
	http.Redirect(w, r, redirectURL, http.StatusSeeOther)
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
		Title: "插件与事件 · Agora",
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
	if u := s.currentUser(r); u != nil {
		filter.ViewerID = u.ID
	}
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

func sanitizeMediaURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return ""
	}
	if strings.HasPrefix(raw, "/static/") {
		if strings.Contains(raw, "..") || strings.ContainsAny(raw, "\r\n\\") {
			return ""
		}
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") {
		return ""
	}
	// Block literal loopback, private, link-local, CGNAT, multicast, and cloud metadata IPs.
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
			addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
			return ""
		}
		cgnat := netip.MustParsePrefix("100.64.0.0/10")
		if cgnat.Contains(addr) {
			return ""
		}
	}
	return u.String()
}
