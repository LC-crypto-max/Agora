package web

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LC-crypto-max/agora/internal/level"
	"github.com/LC-crypto-max/agora/internal/markdown"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/realtime"
	"github.com/LC-crypto-max/agora/internal/store"
)

// handleAPIPreview renders sanitized Markdown preview for the split-pane editor.
func (s *Server) handleAPIPreview(w http.ResponseWriter, r *http.Request) {
	var body string
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var payload struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 JSON 请求"})
			return
		}
		body = payload.Body
	} else {
		body = r.FormValue("body")
	}
	if len([]rune(body)) > 25000 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "预览内容过长"})
		return
	}
	res := s.md.Render(body)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"html":         string(res.HTML),
		"toc":          res.TOC,
		"read_minutes": res.ReadMinutes,
		"mentions":     res.Mentions,
	})
}

// handleEventStream serves Server-Sent Events (SSE) for live replies and notifications.
func (s *Server) handleEventStream(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "当前服务不支持实时事件流", http.StatusInternalServerError)
		return
	}

	var channels []string
	channels = append(channels, "lounge")
	if postIDStr := strings.TrimSpace(r.URL.Query().Get("post_id")); postIDStr != "" {
		if postID, err := strconv.ParseInt(postIDStr, 10, 64); err == nil && postID > 0 {
			channels = append(channels, fmt.Sprintf("post:%d", postID))
		}
	}
	var onlineProfile realtime.OnlineUser
	countOnline := false
	if u := s.currentUser(r); u != nil && u.ID > 0 {
		channels = append(channels, fmt.Sprintf("user:%d", u.ID))
		onlineProfile = realtime.OnlineUser{
			ID:          u.ID,
			Username:    u.Username,
			DisplayName: u.DisplayName,
		}
		// Only count real non-demo authenticated humans in live online presence.
		countOnline = !u.IsDemoAccount()
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	if _, err := fmt.Fprintf(w, ": connected\n\n"); err != nil {
		return
	}
	flusher.Flush()

	ch, unsub := s.broker.SubscribeWithProfile(onlineProfile, countOnline, channels...)
	// Push initial exact real online count & online members immediately to the newly connected client.
	onlineUsers := s.broker.OnlineUsers()
	if initRaw, err := json.Marshal(realtime.Message{
		Channel: "lounge",
		Event:   "lounge_presence",
		Data: map[string]any{
			"online":       len(onlineUsers),
			"online_users": onlineUsers,
		},
		Timestamp: time.Now(),
	}); err == nil {
		if _, err := fmt.Fprintf(w, "event: lounge_presence\ndata: %s\n\n", initRaw); err != nil {
			unsub()
			return
		}
		flusher.Flush()
	}
	var postChannel string
	for _, c := range channels {
		if strings.HasPrefix(c, "post:") {
			postChannel = c
			s.broker.BroadcastPresence(postChannel)
		}
	}
	defer func() {
		unsub()
		if postChannel != "" {
			s.broker.BroadcastPresence(postChannel)
		}
	}()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := fmt.Fprintf(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case msg, ok := <-ch:
			if !ok {
				return
			}
			raw, err := json.Marshal(msg)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", msg.Event, raw); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleToggleFeature(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if !u.IsAdmin() {
		http.Error(w, "仅管理员可加精或取消加精", http.StatusForbidden)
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
	nextFeatured := !post.IsFeatured
	if err := s.store.SetPostFeatured(r.Context(), postID, nextFeatured); err != nil {
		http.Error(w, "更新加精状态失败", http.StatusInternalServerError)
		return
	}
	msg := "已取消精品标记"
	action := "post.unfeature"
	if nextFeatured {
		msg = "主题已设为精品（作者 +60 经验）"
		action = "post.feature"
		_, _ = s.store.AddUserXP(r.Context(), post.AuthorID, level.XPPostFeatured)
		s.notifyUser(r.Context(), post.AuthorID, u.ID, "featured", &postID, nil,
			fmt.Sprintf("你的主题《%s》被管理员设为精品，获得 +%d 经验！", post.Title, level.XPPostFeatured))
	}
	s.recordModeration(r.Context(), u.ID, action, "post", postID, post.Title)
	s.emit(r.Context(), "moderation."+action, u.Username, msg+"："+post.Title, nil)
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "ok", msg)
}

func (s *Server) handleAcceptComment(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	commentID, err := strconv.ParseInt(r.PathValue("commentId"), 10, 64)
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
		http.Error(w, "仅楼主或管理员可采纳最佳答案", http.StatusForbidden)
		return
	}
	cm, err := s.store.GetCommentByID(r.Context(), commentID)
	if err != nil || cm.PostID != postID || cm.RootCommentID != nil {
		http.NotFound(w, r)
		return
	}

	var nextAccepted *int64
	msg := "已取消最佳答案采纳"
	if post.AcceptedCommentID == nil || *post.AcceptedCommentID != commentID {
		nextAccepted = &commentID
		msg = "已采纳为最佳答案！"
	}
	if err := s.store.SetAcceptedComment(r.Context(), postID, nextAccepted); err != nil {
		http.Error(w, "更新最佳答案失败", http.StatusInternalServerError)
		return
	}
	if nextAccepted != nil && cm.AuthorID != u.ID {
		_, _ = s.store.AddUserXP(r.Context(), cm.AuthorID, level.XPAcceptedAnswer)
		bountyPaid, _ := s.store.AwardPostBounty(r.Context(), postID, cm.AuthorID)
		totalXP := level.XPAcceptedAnswer + bountyPaid
		extra := ""
		if bountyPaid > 0 {
			extra = fmt.Sprintf("（含悬赏 %d XP）", bountyPaid)
			msg = fmt.Sprintf("已采纳最佳答案，悬赏 %d XP 已自动发放给答主！", bountyPaid)
		}
		s.notifyUser(r.Context(), cm.AuthorID, u.ID, "accepted", &postID, &commentID,
			fmt.Sprintf("你在《%s》的回答被采纳为最佳答案，获得 +%d 经验%s！", post.Title, totalXP, extra))
	}
	s.emit(r.Context(), "post.accepted", u.Username, fmt.Sprintf("更新了主题 #%d 的最佳答案", postID), nil)
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d#comment-%d", postID, commentID), "ok", msg)
}

func (s *Server) handleToggleBookmark(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	bookmarked, count, err := s.store.ToggleBookmark(r.Context(), postID, u.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "收藏操作失败", http.StatusInternalServerError)
		return
	}
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"bookmarked":     bookmarked,
			"bookmark_count": count,
		})
		return
	}
	msg := "已取消收藏"
	if bookmarked {
		msg = "已加入收藏夹"
	}
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", postID), "ok", msg)
}

func (s *Server) handleTogglePostReaction(w http.ResponseWriter, r *http.Request) {
	s.handleReactionCommon(w, r, "post")
}

func (s *Server) handleToggleCommentReaction(w http.ResponseWriter, r *http.Request) {
	s.handleReactionCommon(w, r, "comment")
}

func (s *Server) handleReactionCommon(w http.ResponseWriter, r *http.Request, targetType string) {
	u := s.currentUser(r)
	targetID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	emoji := strings.TrimSpace(r.FormValue("emoji"))
	if emoji == "" && strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var p struct {
			Emoji string `json:"emoji"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		emoji = strings.TrimSpace(p.Emoji)
	}
	if !model.IsValidReaction(emoji) {
		if wantsJSON(r) {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "不支持的表情表态"})
		} else {
			http.Error(w, "不支持的表情表态", http.StatusBadRequest)
		}
		return
	}

	reacted, summaries, err := s.store.ToggleReaction(r.Context(), targetType, targetID, u.ID, emoji)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "表态失败", http.StatusInternalServerError)
		return
	}
	if reacted {
		if targetType == "post" {
			if p, err := s.store.GetPostByID(r.Context(), targetID, u.ID, false); err == nil && p.AuthorID != u.ID {
				_, _ = s.store.AddUserXP(r.Context(), p.AuthorID, level.XPReceiveReaction)
			}
			s.broker.PublishWithNotify(r.Context(), realtime.Message{
				Channel: fmt.Sprintf("post:%d", targetID),
				Event:   "reaction",
				Data:    map[string]any{"target_type": "post", "target_id": targetID, "reactions": summaries},
			})
		} else if cm, err := s.store.GetCommentByID(r.Context(), targetID); err == nil {
			if cm.AuthorID != u.ID {
				_, _ = s.store.AddUserXP(r.Context(), cm.AuthorID, level.XPReceiveReaction)
			}
		}
	}

	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"reacted":   reacted,
			"reactions": summaries,
		})
		return
	}
	ref := safeNextURL(r.Header.Get("Referer"))
	if targetType == "post" {
		ref = fmt.Sprintf("/posts/%d", targetID)
	}
	http.Redirect(w, r, ref, http.StatusSeeOther)
}

func (s *Server) handleToggleCommentLike(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	commentID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	liked, count, authorID, err := s.store.ToggleCommentLike(r.Context(), commentID, u.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "评论点赞失败", http.StatusInternalServerError)
		return
	}
	if liked && authorID != u.ID {
		_, _ = s.store.AddUserXP(r.Context(), authorID, level.XPReceiveLike)
	}
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"liked":      liked,
			"like_count": count,
		})
		return
	}
	if cm, err := s.store.GetCommentByID(r.Context(), commentID); err == nil {
		http.Redirect(w, r, fmt.Sprintf("/posts/%d#comment-%d", cm.PostID, cm.ID), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleDailyCheckIn(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	res, err := s.store.DailyCheckIn(r.Context(), u.ID)
	if err != nil {
		http.Error(w, "签到失败，请稍后重试", http.StatusInternalServerError)
		return
	}
	if !res.AlreadyCheckedIn {
		s.emit(r.Context(), "user.checkin", u.Username,
			fmt.Sprintf("连续签到第 %d 天（+%d 经验，Lv.%d %s）", res.Streak, res.XPGained, res.Level, res.LevelTitle), nil)
	}
	if wantsJSON(r) {
		lv := level.FromXP(res.NewXP)
		s.writeJSON(w, http.StatusOK, map[string]any{
			"result": res,
			"level":  lv,
		})
		return
	}
	msg := fmt.Sprintf("今天已经签过到啦（连续 %d 天，Lv.%d %s）", res.Streak, res.Level, res.LevelTitle)
	if !res.AlreadyCheckedIn {
		msg = fmt.Sprintf("签到成功！获得 +%d 经验，已连续签到 %d 天（Lv.%d %s）", res.XPGained, res.Streak, res.Level, res.LevelTitle)
	}
	s.redirectWithFlash(w, r, "/", "ok", msg)
}

func (s *Server) handleToggleFollow(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	username := strings.TrimSpace(r.PathValue("username"))
	target, err := s.store.GetUserByUsername(r.Context(), username)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if ok, wait := s.throttle.Allow(fmt.Sprintf("follow:%d:%d", u.ID, target.ID), 2, 10*time.Second); !ok {
		hint := fmt.Sprintf("关注操作有点频繁，请稍等 %s 后再试", waitSecondsText(wait))
		if wantsJSON(r) {
			s.writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": hint})
		} else {
			s.redirectWithFlash(w, r, "/u/"+target.Username, "err", hint)
		}
		return
	}
	following, followers, err := s.store.ToggleFollow(r.Context(), u.ID, target.ID)
	if err != nil {
		if errors.Is(err, store.ErrForbidden) {
			if wantsJSON(r) {
				s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "不能关注自己"})
			} else {
				s.redirectWithFlash(w, r, "/u/"+target.Username, "err", "不能关注自己")
			}
			return
		}
		http.Error(w, "关注操作失败", http.StatusInternalServerError)
		return
	}
	if following {
		s.notifyUser(r.Context(), target.ID, u.ID, "follow", nil, nil,
			fmt.Sprintf("%s (@%s) 关注了你", u.DisplayName, u.Username))
	}
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"following":      following,
			"follower_count": followers,
		})
		return
	}
	msg := "已取消关注"
	if following {
		msg = "已关注 " + target.DisplayName
	}
	s.redirectWithFlash(w, r, "/u/"+target.Username, "ok", msg)
}

func (s *Server) handleAPINotifications(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	list, err := s.store.ListNotifications(r.Context(), u.ID, 20)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "加载通知失败"})
		return
	}
	unread, _ := s.store.CountUnreadNotifications(r.Context(), u.ID)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"unread":        unread,
		"notifications": list,
	})
}

func (s *Server) handleMarkNotificationRead(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = s.store.MarkNotificationRead(r.Context(), u.ID, id)
	unread, _ := s.store.CountUnreadNotifications(r.Context(), u.ID)
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "unread": unread})
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleMarkAllNotificationsRead(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	_ = s.store.MarkAllNotificationsRead(r.Context(), u.ID)
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "unread": 0})
		return
	}
	s.redirectWithFlash(w, r, "/", "ok", "已将全部通知标为已读")
}

func (s *Server) handleVotePoll(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	pollID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	optionID, _ := strconv.ParseInt(r.FormValue("option_id"), 10, 64)
	if optionID <= 0 && strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var p struct {
			OptionID int64 `json:"option_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		optionID = p.OptionID
	}
	if optionID <= 0 {
		if wantsJSON(r) {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择一个投票选项"})
		} else {
			http.Error(w, "请选择一个投票选项", http.StatusBadRequest)
		}
		return
	}
	poll, err := s.store.VotePoll(r.Context(), pollID, optionID, u.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "投票失败", http.StatusInternalServerError)
		return
	}
	s.broker.PublishWithNotify(r.Context(), realtime.Message{
		Channel: fmt.Sprintf("post:%d", poll.PostID),
		Event:   "poll_update",
		Data:    map[string]any{"poll": poll},
	})
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{"poll": poll})
		return
	}
	s.redirectWithFlash(w, r, fmt.Sprintf("/posts/%d", poll.PostID), "ok", "投票成功")
}

func (s *Server) handlePostRevisions(w http.ResponseWriter, r *http.Request) {
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	revs, err := s.store.ListPostRevisions(r.Context(), postID, 20)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "加载修订记录失败"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"revisions": revs})
}

func (s *Server) handleCreateReport(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	targetType := strings.TrimSpace(r.FormValue("target_type"))
	targetID, _ := strconv.ParseInt(r.FormValue("target_id"), 10, 64)
	reason := strings.TrimSpace(r.FormValue("reason"))
	detail := strings.TrimSpace(r.FormValue("detail"))

	if (targetType != "post" && targetType != "comment") || targetID <= 0 || reason == "" {
		if wantsJSON(r) {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写完整的举报原因"})
		} else {
			http.Error(w, "请填写完整的举报原因", http.StatusBadRequest)
		}
		return
	}
	rep := &model.Report{
		ReporterID: u.ID,
		TargetType: targetType,
		TargetID:   targetID,
		Reason:     reason,
		Detail:     detail,
	}
	if err := s.store.CreateReport(r.Context(), rep); err != nil {
		http.Error(w, "提交举报失败", http.StatusInternalServerError)
		return
	}
	s.emit(r.Context(), "report.filed", u.Username, fmt.Sprintf("举报了 %s #%d（%s）", targetType, targetID, reason), nil)
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "report_id": rep.ID})
		return
	}
	s.redirectWithFlash(w, r, "/", "ok", "已收到你的举报，管理员将尽快处理")
}

func (s *Server) handleResolveReport(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if !u.IsAdmin() {
		http.Error(w, "仅管理员可处理举报", http.StatusForbidden)
		return
	}
	reportID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	status := strings.TrimSpace(r.FormValue("status"))
	if status != "resolved" && status != "dismissed" {
		status = "resolved"
	}
	if err := s.store.ResolveReport(r.Context(), reportID, u.ID, status); err != nil {
		http.Error(w, "处理举报失败", http.StatusInternalServerError)
		return
	}
	s.recordModeration(r.Context(), u.ID, "report."+status, "report", reportID, status)
	s.redirectWithFlash(w, r, "/account", "ok", "举报工单已更新")
}

func (s *Server) handleAPIUserSuggest(w http.ResponseWriter, r *http.Request) {
	prefix := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	users, err := s.store.ListUsers(r.Context(), 50)
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"users": []any{}})
		return
	}
	type item struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
	}
	var out []item
	for _, u := range users {
		if u.IsBanned {
			continue
		}
		if prefix == "" || strings.HasPrefix(strings.ToLower(u.Username), prefix) || strings.Contains(strings.ToLower(u.DisplayName), prefix) {
			out = append(out, item{Username: u.Username, DisplayName: u.DisplayName})
			if len(out) >= 8 {
				break
			}
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Author      string `xml:"author,omitempty"`
	Category    string `xml:"category,omitempty"`
	Description string `xml:"description"`
}

func (s *Server) handleRSSFeed(w http.ResponseWriter, r *http.Request) {
	filter := model.PostFilter{
		CategorySlug: strings.TrimSpace(r.URL.Query().Get("category")),
		PostType:     strings.TrimSpace(r.URL.Query().Get("type")),
		Sort:         "latest",
		Limit:        25,
	}
	posts, _, err := s.store.ListPosts(r.Context(), filter)
	if err != nil {
		http.Error(w, "生成订阅源失败", http.StatusInternalServerError)
		return
	}
	base := s.opts.PublicOrigin
	if base == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	feed := rssFeed{
		Version: "2.0",
		Channel: rssChannel{
			Title:       "Agora 社区与博客订阅",
			Link:        base + "/",
			Description: "最新讨论、专栏文章与技术问答",
		},
	}
	for _, p := range posts {
		link := fmt.Sprintf("%s/posts/%d", base, p.ID)
		feed.Channel.Items = append(feed.Channel.Items, rssItem{
			Title:       p.Title,
			Link:        link,
			GUID:        link,
			PubDate:     p.CreatedAt.UTC().Format(time.RFC1123Z),
			Author:      p.AuthorDisplayName,
			Category:    p.CategoryName,
			Description: markdown.Excerpt(p.Body, 260),
		})
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(feed)
}

func (s *Server) notifyUser(ctx context.Context, recipientID, actorID int64, kind string, postID, commentID *int64, message string) {
	if recipientID <= 0 || recipientID == actorID {
		return
	}
	// Deduplicate repeated follow notifications from the same user within 10 minutes
	// so rapid follow/unfollow toggles never flood the recipient's inbox.
	if kind == "follow" && actorID > 0 {
		dedupKey := fmt.Sprintf("notify:follow:%d:%d", recipientID, actorID)
		if !s.throttle.ShouldNotify(dedupKey, 10*time.Minute) {
			return
		}
	}
	var actorPtr *int64
	if actorID > 0 {
		actorPtr = &actorID
	}
	n := &model.Notification{
		UserID:    recipientID,
		ActorID:   actorPtr,
		Kind:      kind,
		PostID:    postID,
		CommentID: commentID,
		Message:   message,
	}
	if err := s.store.CreateNotification(ctx, n); err != nil {
		return
	}
	unread, _ := s.store.CountUnreadNotifications(ctx, recipientID)
	s.broker.PublishWithNotify(ctx, realtime.Message{
		Channel: fmt.Sprintf("user:%d", recipientID),
		Event:   "notification",
		Data: map[string]any{
			"id":      n.ID,
			"kind":    kind,
			"message": message,
			"unread":  unread,
			"post_id": postID,
		},
	})
}

func (s *Server) notifyMentions(ctx context.Context, actor *model.User, mentions []string, postID int64, commentID *int64, postTitle string, skipIDs map[int64]bool) {
	if actor == nil || len(mentions) == 0 {
		return
	}
	for _, uname := range mentions {
		target, err := s.store.GetUserByUsername(ctx, uname)
		if err != nil || target == nil || target.ID == actor.ID {
			continue
		}
		if skipIDs != nil && skipIDs[target.ID] {
			continue
		}
		if skipIDs != nil {
			skipIDs[target.ID] = true
		}
		s.notifyUser(ctx, target.ID, actor.ID, "mention", &postID, commentID,
			fmt.Sprintf("%s 在《%s》中提到了你", actor.DisplayName, postTitle))
	}
}
