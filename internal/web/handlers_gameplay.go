package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LC-crypto-max/agora/internal/level"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/realtime"
	"github.com/LC-crypto-max/agora/internal/store"
)

type predictionsViewData struct {
	Predictions []model.Prediction
}

type capsulesViewData struct {
	Capsules []model.TimeCapsule
}

// handleAPILoungeList returns recent live lounge chat / danmaku messages and real online user count.
func (s *Server) handleAPILoungeList(w http.ResponseWriter, r *http.Request) {
	msgs, err := s.store.ListLoungeMessages(r.Context(), 35)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "加载实时广场失败"})
		return
	}
	onlineUsers := s.broker.OnlineUsers()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"online":       len(onlineUsers),
		"online_users": onlineUsers,
		"messages":     msgs,
	})
}

// handleAPILoungePost sends a real-time chat message and optional floating Danmaku to all connected clients.
func (s *Server) handleAPILoungePost(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	var body, tone string
	var isDanmaku bool
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var p struct {
			Body      string `json:"body"`
			IsDanmaku bool   `json:"is_danmaku"`
			ColorTone string `json:"color_tone"`
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 JSON 请求"})
			return
		}
		body = strings.TrimSpace(p.Body)
		isDanmaku = p.IsDanmaku
		tone = strings.TrimSpace(p.ColorTone)
	} else {
		body = strings.TrimSpace(r.FormValue("body"))
		isDanmaku = r.FormValue("is_danmaku") == "1" || r.FormValue("is_danmaku") == "true"
		tone = strings.TrimSpace(r.FormValue("color_tone"))
	}

	if len([]rune(body)) < 1 || len([]rune(body)) > 240 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "发言内容需在 1-240 字之间"})
		return
	}
	if ok, wait := s.throttle.Allow(fmt.Sprintf("lounge:%d", u.ID), 3, 10*time.Second); !ok {
		s.writeJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": fmt.Sprintf("发言有点快，请稍等 %s 后再发", waitSecondsText(wait)),
		})
		return
	}
	if s.filter != nil {
		if check := s.filter.CheckDanmaku(body); check.Blocked {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": check.Reason})
			return
		}
	}
	msg := &model.LoungeMessage{
		AuthorID:          u.ID,
		AuthorUsername:    u.Username,
		AuthorDisplayName: u.DisplayName,
		AuthorXP:          u.XP,
		Body:              body,
		IsDanmaku:         isDanmaku,
		ColorTone:         tone,
	}
	if err := s.store.CreateLoungeMessage(r.Context(), msg); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "发送失败"})
		return
	}
	onlineUsers := s.broker.OnlineUsers()
	s.broker.PublishWithNotify(r.Context(), realtime.Message{
		Channel: "lounge",
		Event:   "lounge_msg",
		Data: map[string]any{
			"message":      msg,
			"online":       len(onlineUsers),
			"online_users": onlineUsers,
		},
	})
	s.emit(r.Context(), "lounge.message", u.Username, "在实时广场发言", nil)
	s.writeJSON(w, http.StatusCreated, map[string]any{"message": msg})
}

// handleAPIUserCard returns a lightweight rich profile payload for Hover Profile Popcards.
func (s *Server) handleAPIUserCard(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.PathValue("username"))
	u, err := s.store.GetUserByUsername(r.Context(), username)
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "用户不存在"})
		return
	}
	var viewerID int64
	if cu := s.currentUser(r); cu != nil {
		viewerID = cu.ID
	}
	followers, following, followedByViewer, _ := s.store.GetFollowStats(r.Context(), u.ID, viewerID)
	stats, _ := s.store.GetUserAchievementStats(r.Context(), u.ID)
	badges := level.ComputeBadges(stats)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"username":           u.Username,
		"display_name":       u.DisplayName,
		"bio":                u.Bio,
		"role":               u.Role,
		"xp":                 u.XP,
		"checkin_streak":     u.CheckInStreak,
		"trust_level":        u.TrustLevel,
		"level":              level.FromXP(u.XP),
		"post_count":         u.PostCount,
		"comment_count":      u.CommentCount,
		"follower_count":     followers,
		"following_count":    following,
		"followed_by_viewer": followedByViewer,
		"can_follow":         viewerID > 0 && viewerID != u.ID,
		"badges":             badges,
	})
}

// handlePredictionsPage renders Agora's Community XP Prediction Market (/predictions).
func (s *Server) handlePredictionsPage(w http.ResponseWriter, r *http.Request) {
	var viewerID int64
	if u := s.currentUser(r); u != nil {
		viewerID = u.ID
	}
	preds, err := s.store.ListPredictions(r.Context(), viewerID, 30)
	if err != nil {
		http.Error(w, "加载预测市场失败", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "predictions.html", http.StatusOK, PageData{
		Title:           "社区经验预测场 · Agora",
		MetaDescription: "用贴吧经验值押注技术趋势与社区事件，实时动态赔率与先知奖池结算",
		Nav:             "predictions",
		Data:            predictionsViewData{Predictions: preds},
	})
}

func (s *Server) handleCreatePrediction(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	title := strings.TrimSpace(r.FormValue("title"))
	desc := strings.TrimSpace(r.FormValue("description"))
	yesLabel := strings.TrimSpace(r.FormValue("yes_label"))
	noLabel := strings.TrimSpace(r.FormValue("no_label"))
	days, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("days")))
	if days < 1 || days > 180 {
		days = 14
	}
	if len([]rune(title)) < 5 || len([]rune(title)) > 160 {
		s.redirectWithFlash(w, r, "/predictions", "err", "预测主题需在 5-160 字之间")
		return
	}
	if s.filter != nil {
		tRes := s.filter.SanitizePublicText(title)
		dRes := s.filter.SanitizePublicText(desc)
		if tRes.Blocked || dRes.Blocked {
			s.redirectWithFlash(w, r, "/predictions", "err", "预测内容触发社区屏蔽词规范，请修改后再提交")
			return
		}
		title, desc = tRes.CleanText, dRes.CleanText
	}
	pred := &model.Prediction{
		AuthorID:    u.ID,
		Title:       title,
		Description: desc,
		YesLabel:    yesLabel,
		NoLabel:     noLabel,
		ClosesAt:    time.Now().Add(time.Duration(days) * 24 * time.Hour),
	}
	if err := s.store.CreatePrediction(r.Context(), pred); err != nil {
		s.redirectWithFlash(w, r, "/predictions", "err", "创建预测议题失败")
		return
	}
	s.emit(r.Context(), "prediction.created", u.Username, "发起了社区预测："+pred.Title, nil)
	s.redirectWithFlash(w, r, "/predictions", "ok", "预测议题已上线，快来押注你的判断！")
}

func (s *Server) handlePlacePredictionBet(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	predID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	side := strings.TrimSpace(r.FormValue("side"))
	amount, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("amount_xp")))
	if side == "" && strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var p struct {
			Side     string `json:"side"`
			AmountXP int    `json:"amount_xp"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		side = strings.TrimSpace(p.Side)
		amount = p.AmountXP
	}
	updated, err := s.store.PlacePredictionBet(r.Context(), predID, u.ID, side, amount)
	if err != nil {
		msg := "押注失败，请确认经验值余额充足且预测尚未截止"
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if wantsJSON(r) {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		} else {
			s.redirectWithFlash(w, r, "/predictions", "err", msg)
		}
		return
	}
	s.emit(r.Context(), "prediction.bet", u.Username, fmt.Sprintf("向预测 #%d 押注 %d XP (%s)", predID, amount, side), nil)
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{"prediction": updated})
		return
	}
	s.redirectWithFlash(w, r, "/predictions", "ok", fmt.Sprintf("押注成功！已投入 %d XP", amount))
}

func (s *Server) handleResolvePrediction(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if !u.IsAdmin() {
		http.Error(w, "仅管理员可结算预测市场", http.StatusForbidden)
		return
	}
	predID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	winner := strings.TrimSpace(r.FormValue("winner"))
	paid, err := s.store.ResolvePrediction(r.Context(), predID, winner)
	if err != nil {
		s.redirectWithFlash(w, r, "/predictions", "err", "结算失败，该预测可能已结算")
		return
	}
	s.recordModeration(r.Context(), u.ID, "prediction.resolve", "prediction", predID, "winner="+winner)
	s.redirectWithFlash(w, r, "/predictions", "ok", fmt.Sprintf("预测已结算（胜方：%s），已为 %d 笔猜中押注自动派发奖池 XP！", winner, paid))
}

// handleCapsulesPage renders Agora's Community Time Capsules (/capsules).
func (s *Server) handleCapsulesPage(w http.ResponseWriter, r *http.Request) {
	var viewerID int64
	if u := s.currentUser(r); u != nil {
		viewerID = u.ID
	}
	caps, err := s.store.ListTimeCapsules(r.Context(), viewerID, 24)
	if err != nil {
		http.Error(w, "加载时光胶囊失败", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "capsules.html", http.StatusOK, PageData{
		Title:           "社区时光胶囊 · Agora",
		MetaDescription: "写下封存给未来的技术预言与 Flag，到期自动破封见证",
		Nav:             "capsules",
		Data:            capsulesViewData{Capsules: caps},
	})
}

func (s *Server) handleCreateCapsule(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	title := strings.TrimSpace(r.FormValue("title"))
	body := strings.TrimSpace(r.FormValue("body"))
	days, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("unlock_days")))
	if days < 1 {
		days = 7
	}
	if days > 3650 {
		days = 3650
	}
	if len([]rune(title)) < 3 || len([]rune(title)) > 110 || len([]rune(body)) < 6 || len([]rune(body)) > 3000 {
		s.redirectWithFlash(w, r, "/capsules", "err", "标题需 3-110 字，封存内容需 6-3000 字")
		return
	}
	if s.filter != nil {
		tRes := s.filter.SanitizePublicText(title)
		bRes := s.filter.SanitizePublicText(body)
		if tRes.Blocked || bRes.Blocked {
			s.redirectWithFlash(w, r, "/capsules", "err", "时光胶囊内容触发社区屏蔽词规范，请修改后再提交")
			return
		}
		title, body = tRes.CleanText, bRes.CleanText
	}
	cap := &model.TimeCapsule{
		AuthorID: u.ID,
		Title:    title,
		Body:     body,
		UnlockAt: time.Now().Add(time.Duration(days) * 24 * time.Hour),
	}
	if err := s.store.CreateTimeCapsule(r.Context(), cap); err != nil {
		s.redirectWithFlash(w, r, "/capsules", "err", "封存时光胶囊失败")
		return
	}
	_, _ = s.store.AddUserXP(r.Context(), u.ID, 12)
	s.emit(r.Context(), "capsule.sealed", u.Username, fmt.Sprintf("封存了时光胶囊《%s》（%d 天后开启）", cap.Title, days), nil)
	s.redirectWithFlash(w, r, "/capsules", "ok", fmt.Sprintf("时光胶囊已加密封存，将在 %d 天后自动解锁（+12 XP）！", days))
}

func (s *Server) handleWitnessCapsule(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	capID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	witnessed, count, err := s.store.ToggleCapsuleWitness(r.Context(), capID, u.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "见证操作失败", http.StatusInternalServerError)
		return
	}
	if wantsJSON(r) {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"witnessed":     witnessed,
			"witness_count": count,
		})
		return
	}
	s.redirectWithFlash(w, r, "/capsules", "ok", "已更新见证状态")
}

func (s *Server) safeHotTags(ctx context.Context, limit int) (tags []model.TagStat) {
	defer func() {
		if recover() != nil {
			tags = nil
		}
	}()
	t, err := s.store.ListHotTags(ctx, limit)
	if err != nil {
		return nil
	}
	return t
}

func (s *Server) safePredictions(ctx context.Context, viewerID int64, limit int) (preds []model.Prediction) {
	defer func() {
		if recover() != nil {
			preds = nil
		}
	}()
	p, err := s.store.ListPredictions(ctx, viewerID, limit)
	if err != nil {
		return nil
	}
	return p
}

func (s *Server) safeUserBadges(ctx context.Context, userID int64) (badges []model.Badge) {
	defer func() {
		if recover() != nil {
			badges = nil
		}
	}()
	st, err := s.store.GetUserAchievementStats(ctx, userID)
	if err != nil {
		return nil
	}
	return level.ComputeBadges(st)
}
