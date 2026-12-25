package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/realtime"
	"github.com/LC-crypto-max/agora/internal/store"
)

type interactiveMockStore struct {
	categoryStore
	liked       bool
	likeCount   int
	bookmarked  bool
	bmCount     int
	following   bool
	followerCnt int
	checkedIn   bool
	notifUnread int
	pollVotes   int
	reportCount int
	revisions   []model.PostRevision
	annotations []model.ParagraphAnnotation
	sessions    map[string]*model.User
	pwdHash     string
}

func (m *interactiveMockStore) GetPostByID(_ context.Context, id, _ int64, _ bool) (*model.Post, error) {
	return &model.Post{ID: id, AuthorID: 2, Title: "Mock Post", PostType: model.PostTypeArticle}, nil
}
func (m *interactiveMockStore) TogglePostLike(_ context.Context, _, _ int64) (bool, int, error) {
	m.liked = !m.liked
	if m.liked {
		m.likeCount++
	} else if m.likeCount > 0 {
		m.likeCount--
	}
	return m.liked, m.likeCount, nil
}
func (m *interactiveMockStore) AddUserXP(_ context.Context, _ int64, delta int) (int, error) {
	return 100 + delta, nil
}
func (m *interactiveMockStore) ToggleBookmark(_ context.Context, _, _ int64) (bool, int, error) {
	m.bookmarked = !m.bookmarked
	if m.bookmarked {
		m.bmCount++
	} else if m.bmCount > 0 {
		m.bmCount--
	}
	return m.bookmarked, m.bmCount, nil
}
func (m *interactiveMockStore) ToggleReaction(_ context.Context, _ string, _, _ int64, emoji string) (bool, []model.ReactionSummary, error) {
	return true, []model.ReactionSummary{{Emoji: emoji, Icon: "🔥", Label: "很燃", Count: 1, ReactedByViewer: true}}, nil
}
func (m *interactiveMockStore) DailyCheckIn(_ context.Context, _ int64) (model.CheckInResult, error) {
	if m.checkedIn {
		return model.CheckInResult{AlreadyCheckedIn: true, NewXP: 115, Streak: 3, Level: 2, LevelTitle: "初露锋芒"}, nil
	}
	m.checkedIn = true
	return model.CheckInResult{AlreadyCheckedIn: false, XPGained: 25, NewXP: 115, Streak: 3, Level: 2, LevelTitle: "初露锋芒"}, nil
}
func (m *interactiveMockStore) GetUserByUsername(_ context.Context, username string) (*model.User, error) {
	return &model.User{ID: 2, Username: username, DisplayName: "Author"}, nil
}
func (m *interactiveMockStore) ToggleFollow(_ context.Context, _, _ int64) (bool, int, error) {
	m.following = !m.following
	if m.following {
		m.followerCnt++
	}
	return m.following, m.followerCnt, nil
}
func (m *interactiveMockStore) CreateNotification(_ context.Context, _ *model.Notification) error {
	return nil
}
func (m *interactiveMockStore) CountUnreadNotifications(_ context.Context, _ int64) (int, error) {
	return m.notifUnread, nil
}
func (m *interactiveMockStore) ListNotifications(_ context.Context, _ int64, _ int) ([]model.Notification, error) {
	return []model.Notification{{ID: 1, Message: "测试通知", CreatedAt: time.Now()}}, nil
}
func (m *interactiveMockStore) MarkAllNotificationsRead(_ context.Context, _ int64) error {
	m.notifUnread = 0
	return nil
}
func (m *interactiveMockStore) VotePoll(_ context.Context, pollID, optionID, _ int64) (*model.Poll, error) {
	m.pollVotes++
	return &model.Poll{
		ID: pollID, PostID: 10, Question: "Pick one", TotalVotes: m.pollVotes, ViewerOptionID: optionID,
		Options: []model.PollOption{{ID: optionID, Label: "Opt A", VoteCount: m.pollVotes, Percent: 100}},
	}, nil
}
func (m *interactiveMockStore) ListPostRevisions(_ context.Context, _ int64, _ int) ([]model.PostRevision, error) {
	return m.revisions, nil
}
func (m *interactiveMockStore) CreateReport(_ context.Context, rep *model.Report) error {
	m.reportCount++
	rep.ID = int64(m.reportCount)
	return nil
}
func (m *interactiveMockStore) ListPosts(_ context.Context, _ model.PostFilter) ([]model.Post, int, error) {
	return []model.Post{
		{ID: 1, CategoryName: "工程", AuthorDisplayName: "小林", Title: "Go 博客文章", Body: "## 章节\n内容", CreatedAt: time.Now()},
	}, 1, nil
}
func (m *interactiveMockStore) GetKnowledgeGraph(_ context.Context, _ int) (model.KnowledgeGraph, error) {
	return model.KnowledgeGraph{
		Nodes: []model.GraphNode{{ID: "post:1", PostID: 1, Label: "Go 博客文章", Kind: "article", Weight: 5, URL: "/posts/1"}},
		Edges: []model.GraphEdge{{Source: "post:1", Target: "tag:go", Kind: "tag"}},
	}, nil
}
func (m *interactiveMockStore) ListParagraphAnnotations(_ context.Context, _ int64) ([]model.ParagraphAnnotation, error) {
	return m.annotations, nil
}
func (m *interactiveMockStore) CreateParagraphAnnotation(_ context.Context, ann *model.ParagraphAnnotation) error {
	ann.ID = int64(len(m.annotations) + 1)
	ann.CreatedAt = time.Now()
	m.annotations = append(m.annotations, *ann)
	return nil
}
func (m *interactiveMockStore) ListPostBacklinks(_ context.Context, _ int64) ([]model.PostBacklink, error) {
	return []model.PostBacklink{{SourcePostID: 9, SourceTitle: "关联辩论", AuthorDisplayName: "管理员", Context: "引用 #10"}}, nil
}
func (m *interactiveMockStore) ListCommentsFiltered(_ context.Context, _ model.CommentFilter) ([]model.Comment, error) {
	return nil, nil
}
func (m *interactiveMockStore) GetPollByPost(_ context.Context, _, _ int64) (*model.Poll, error) {
	return nil, nil
}
func (m *interactiveMockStore) GetUserByLogin(_ context.Context, login string) (*model.User, error) {
	if login != "mobile_user" {
		return nil, store.ErrNotFound
	}
	return &model.User{ID: 9, Username: "mobile_user", DisplayName: "Mobile User", PasswordHash: m.pwdHash, XP: 120}, nil
}
func (m *interactiveMockStore) CreateSession(_ context.Context, sess *model.Session) error {
	if m.sessions == nil {
		m.sessions = make(map[string]*model.User)
	}
	m.sessions[sess.TokenHash] = &model.User{ID: sess.UserID, Username: "mobile_user", DisplayName: "Mobile User", XP: 120}
	return nil
}
func (m *interactiveMockStore) GetUserBySessionHash(_ context.Context, tokenHash string) (*model.User, error) {
	if u, ok := m.sessions[tokenHash]; ok {
		return u, nil
	}
	return nil, store.ErrNotFound
}
func (m *interactiveMockStore) ListLoungeMessages(_ context.Context, _ int) ([]model.LoungeMessage, error) {
	return []model.LoungeMessage{{ID: 1, AuthorDisplayName: "管理员", Body: "欢迎来到实时广场", IsDanmaku: true, ColorTone: "blue"}}, nil
}
func (m *interactiveMockStore) CreateLoungeMessage(_ context.Context, msg *model.LoungeMessage) error {
	msg.ID = 2
	msg.CreatedAt = time.Now()
	return nil
}
func (m *interactiveMockStore) GetFollowStats(_ context.Context, _, _ int64) (int, int, bool, error) {
	return 5, 3, false, nil
}
func (m *interactiveMockStore) GetUserAchievementStats(_ context.Context, _ int64) (model.UserAchievementsStats, error) {
	return model.UserAchievementsStats{PostCount: 2, CommentCount: 5, CheckInStreak: 4, WikiLinkCount: 1, DebateCount: 1}, nil
}
func (m *interactiveMockStore) ListPredictions(_ context.Context, _ int64, _ int) ([]model.Prediction, error) {
	return []model.Prediction{{ID: 1, Title: "测试预测", YesLabel: "YES", NoLabel: "NO", YesPool: 60, NoPool: 40, TotalPool: 100, YesPercent: 60, NoPercent: 40, Status: "open", ClosesAt: time.Now().Add(24 * time.Hour)}}, nil
}
func (m *interactiveMockStore) PlacePredictionBet(_ context.Context, predID, _ int64, _ string, amount int) (*model.Prediction, error) {
	return &model.Prediction{ID: predID, TotalPool: 100 + amount, YesPercent: 70, NoPercent: 30, BetCount: 2}, nil
}
func (m *interactiveMockStore) ListTimeCapsules(_ context.Context, _ int64, _ int) ([]model.TimeCapsule, error) {
	return []model.TimeCapsule{{ID: 1, Title: "未来胶囊", IsUnlocked: false, DaysRemaining: 30, UnlockAt: time.Now().Add(30 * 24 * time.Hour)}}, nil
}
func (m *interactiveMockStore) ToggleCapsuleWitness(_ context.Context, _, _ int64) (bool, int, error) {
	return true, 3, nil
}

var _ store.Store = (*interactiveMockStore)(nil)

func TestAPIPreviewAndSanitization(t *testing.T) {
	st := &interactiveMockStore{}
	s, err := NewServer(st, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/preview", strings.NewReader(`{"body":"# 标题\n\n你好 @admin <script>alert(1)</script>"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "fetch")
	req = req.WithContext(context.WithValue(req.Context(), currentUserKey, &model.User{ID: 1, Username: "tester"}))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		HTML        string   `json:"html"`
		ReadMinutes int      `json:"read_minutes"`
		Mentions    []string `json:"mentions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.HTML, "<script") || !strings.Contains(out.HTML, "/u/admin") {
		t.Fatalf("unexpected preview html: %s", out.HTML)
	}
	if len(out.Mentions) != 1 || out.Mentions[0] != "admin" {
		t.Fatalf("unexpected mentions: %+v", out.Mentions)
	}
}

func TestAjaxInteractiveEndpoints(t *testing.T) {
	st := &interactiveMockStore{notifUnread: 2}
	s, err := NewServer(st, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	user := &model.User{ID: 1, Username: "tester", DisplayName: "Tester"}
	doFetch := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req.Header.Set("X-Requested-With", "fetch")
		req = req.WithContext(context.WithValue(req.Context(), currentUserKey, user))
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		return rec
	}

	// Check-in
	rec := doFetch(http.MethodPost, "/checkin", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"xp_gained":25`) {
		t.Fatalf("checkin failed: %d %s", rec.Code, rec.Body.String())
	}
	// Like
	rec = doFetch(http.MethodPost, "/posts/10/like", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"liked":true`) {
		t.Fatalf("ajax like failed: %d %s", rec.Code, rec.Body.String())
	}
	// Bookmark
	rec = doFetch(http.MethodPost, "/posts/10/bookmark", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"bookmarked":true`) {
		t.Fatalf("ajax bookmark failed: %d %s", rec.Code, rec.Body.String())
	}
	// Reaction
	rec = doFetch(http.MethodPost, "/posts/10/react", url.Values{"emoji": {"fire"}}.Encode())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"reacted":true`) {
		t.Fatalf("ajax react failed: %d %s", rec.Code, rec.Body.String())
	}
	// Poll vote
	rec = doFetch(http.MethodPost, "/polls/5/vote", url.Values{"option_id": {"9"}}.Encode())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total_votes":1`) {
		t.Fatalf("ajax poll vote failed: %d %s", rec.Code, rec.Body.String())
	}
	// Follow
	rec = doFetch(http.MethodPost, "/u/linus_gopher/follow", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"following":true`) {
		t.Fatalf("ajax follow failed: %d %s", rec.Code, rec.Body.String())
	}
	// Report
	rec = doFetch(http.MethodPost, "/reports", url.Values{"target_type": {"post"}, "target_id": {"10"}, "reason": {"spam"}}.Encode())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"report_id":1`) {
		t.Fatalf("ajax report failed: %d %s", rec.Code, rec.Body.String())
	}
	// Notifications + read-all
	rec = doFetch(http.MethodGet, "/api/v1/notifications", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unread":2`) {
		t.Fatalf("notifications API failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doFetch(http.MethodPost, "/notifications/read-all", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unread":0`) {
		t.Fatalf("read-all failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRSSFeedAndSSEEventStream(t *testing.T) {
	st := &interactiveMockStore{}
	broker := realtime.NewBroker(nil)
	s, err := NewServerWithOptions(st, nil, nil, nil, Options{Broker: broker})
	if err != nil {
		t.Fatal(err)
	}

	// RSS Feed
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/feed.xml", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<rss") || !strings.Contains(rec.Body.String(), "Go 博客文章") {
		t.Fatalf("unexpected RSS output: %d %s", rec.Code, rec.Body.String())
	}

	// SSE Stream
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/events/stream?post_id=42", nil).WithContext(ctx)
	sseRec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.ServeHTTP(sseRec, req)
	}()

	// Wait briefly for subscription, publish an event, then cancel stream.
	deadline := time.Now().Add(time.Second)
	for broker.SubscriberCount("post:42") == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	broker.Publish(realtime.Message{
		Channel: "post:42",
		Event:   "new_reply",
		Data:    map[string]any{"comment_id": 77, "author": "小林"},
	})
	time.Sleep(40 * time.Millisecond)
	cancel()
	<-done

	if !strings.Contains(sseRec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("missing SSE content type: %s", sseRec.Header().Get("Content-Type"))
	}
	body := sseRec.Body.String()
	if !strings.Contains(body, "event: new_reply") || !strings.Contains(body, `"comment_id":77`) {
		t.Fatalf("SSE stream missing published event: %s", body)
	}
}

func TestPostDetailTemplateWithFloorsPollAndTOC(t *testing.T) {
	tmpls, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	data := postDetailViewData{
		Post: &model.Post{
			ID: 8, Title: "深度专栏", PostType: model.PostTypeArticle, SeriesName: "实战系列",
			AuthorID: 1, AuthorUsername: "alice", AuthorDisplayName: "Alice", AuthorXP: 500,
			IsFeatured: true, LikeCount: 12,
			Reactions: []model.ReactionSummary{{Emoji: "fire", Icon: "🔥", Label: "很燃", Count: 3}},
		},
		RenderedBody: "<h2>概览</h2><p>正文</p>",
		ReadMinutes:  3,
		TotalFloors:  2,
		Poll: &model.Poll{
			ID: 1, Question: "你喜欢吗？", TotalVotes: 5,
			Options: []model.PollOption{{ID: 1, Label: "喜欢", VoteCount: 5, Percent: 100}},
		},
		Comments: []model.Comment{
			{
				ID: 101, PostID: 8, FloorNo: 2, AuthorID: 2, AuthorUsername: "bob", AuthorDisplayName: "Bob",
				RenderedHTML: "<p>二楼支持</p>",
				SubReplies: []model.Comment{
					{ID: 102, PostID: 8, AuthorUsername: "alice", AuthorDisplayName: "Alice", IsOP: true, ReplyToDisplayName: "Bob", RenderedHTML: "<p>谢谢！</p>"},
				},
			},
		},
	}
	err = tmpls["post_detail.html"].ExecuteTemplate(&out, "layout.html", PageData{
		Title: "深度专栏", Data: data, CurrentUser: &model.User{ID: 1, Username: "alice", DisplayName: "Alice", XP: 500},
	})
	if err != nil {
		t.Fatal(err)
	}
	html := out.String()
	for _, want := range []string{"#2楼", "只看楼主", "楼中楼", "投票：你喜欢吗？", "floating-composer", "timeline-scrubber", "marginalia-drawer", "反向引用"} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered post_detail missing %q", want)
		}
	}
}

func TestSignatureGraphMarginaliaPWAAndMobileBearerAuth(t *testing.T) {
	hash, err := auth.HashPassword("MobilePass123!")
	if err != nil {
		t.Fatal(err)
	}
	st := &interactiveMockStore{pwdHash: hash}
	s, err := NewServer(st, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	// 1. PWA Manifest & Service Worker
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"short_name": "Agora"`) {
		t.Fatalf("unexpected manifest: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sw.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "agora-shell-v2") {
		t.Fatalf("unexpected sw.js: %d", rec.Code)
	}

	// 2. Knowledge Graph HTML & JSON API
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/graph", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "knowledge-graph-canvas") {
		t.Fatalf("unexpected /graph page: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/graph", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"post:1"`) {
		t.Fatalf("unexpected /api/v1/graph: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Mobile / Desktop Bearer Login -> Bearer Auth -> Paragraph Annotation -> Post Detail JSON
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"login":"mobile_user","password":"MobilePass123!"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	s.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("mobile login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var loginOut struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(loginRec.Body.Bytes(), &loginOut); err != nil || loginOut.Token == "" {
		t.Fatalf("missing bearer token: %s", loginRec.Body.String())
	}

	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+loginOut.Token)
	meRec := httptest.NewRecorder()
	s.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), `"mobile_user"`) {
		t.Fatalf("bearer /api/v1/auth/me failed: %d %s", meRec.Code, meRec.Body.String())
	}

	annReq := httptest.NewRequest(http.MethodPost, "/posts/10/annotations", strings.NewReader(`{"paragraph_key":"p-1","quote_text":"核心观点","body":"这一段写得太棒了！"}`))
	annReq.Header.Set("Content-Type", "application/json")
	annReq.Header.Set("Authorization", "Bearer "+loginOut.Token)
	annRec := httptest.NewRecorder()
	s.ServeHTTP(annRec, annReq)
	if annRec.Code != http.StatusCreated || !strings.Contains(annRec.Body.String(), `"paragraph_key":"p-1"`) {
		t.Fatalf("create annotation failed: %d %s", annRec.Code, annRec.Body.String())
	}

	detailRec := httptest.NewRecorder()
	s.ServeHTTP(detailRec, httptest.NewRequest(http.MethodGet, "/api/v1/posts/10", nil))
	if detailRec.Code != http.StatusOK || !strings.Contains(detailRec.Body.String(), `"backlinks"`) || !strings.Contains(detailRec.Body.String(), `"annotations"`) {
		t.Fatalf("mobile post detail API failed: %d %s", detailRec.Code, detailRec.Body.String())
	}

	// 4. Live Lounge + Danmaku, Hover User Card, Predictions & Time Capsules
	loungeRec := httptest.NewRecorder()
	s.ServeHTTP(loungeRec, httptest.NewRequest(http.MethodGet, "/api/v1/lounge", nil))
	if loungeRec.Code != http.StatusOK || !strings.Contains(loungeRec.Body.String(), "欢迎来到实时广场") {
		t.Fatalf("lounge list failed: %d %s", loungeRec.Code, loungeRec.Body.String())
	}
	postLounge := httptest.NewRequest(http.MethodPost, "/api/v1/lounge", strings.NewReader(`{"body":"弹幕测试","is_danmaku":true,"color_tone":"pink"}`))
	postLounge.Header.Set("Content-Type", "application/json")
	postLounge.Header.Set("Authorization", "Bearer "+loginOut.Token)
	postLoungeRec := httptest.NewRecorder()
	s.ServeHTTP(postLoungeRec, postLounge)
	if postLoungeRec.Code != http.StatusCreated || !strings.Contains(postLoungeRec.Body.String(), `"is_danmaku":true`) {
		t.Fatalf("lounge post failed: %d %s", postLoungeRec.Code, postLoungeRec.Body.String())
	}

	cardRec := httptest.NewRecorder()
	s.ServeHTTP(cardRec, httptest.NewRequest(http.MethodGet, "/api/v1/users/mobile_user/card", nil))
	if cardRec.Code != http.StatusOK || !strings.Contains(cardRec.Body.String(), "图谱织网者") {
		t.Fatalf("user hover card failed: %d %s", cardRec.Code, cardRec.Body.String())
	}

	predPageRec := httptest.NewRecorder()
	s.ServeHTTP(predPageRec, httptest.NewRequest(http.MethodGet, "/predictions", nil))
	if predPageRec.Code != http.StatusOK || !strings.Contains(predPageRec.Body.String(), "社区经验预测市场") {
		t.Fatalf("predictions page failed: %d", predPageRec.Code)
	}

	betReq := httptest.NewRequest(http.MethodPost, "/predictions/1/bet", strings.NewReader(`{"side":"yes","amount_xp":30}`))
	betReq.Header.Set("Content-Type", "application/json")
	betReq.Header.Set("X-Requested-With", "fetch")
	betReq.Header.Set("Authorization", "Bearer "+loginOut.Token)
	betRec := httptest.NewRecorder()
	s.ServeHTTP(betRec, betReq)
	if betRec.Code != http.StatusOK || !strings.Contains(betRec.Body.String(), `"total_pool":130`) {
		t.Fatalf("prediction bet failed: %d %s", betRec.Code, betRec.Body.String())
	}

	capPageRec := httptest.NewRecorder()
	s.ServeHTTP(capPageRec, httptest.NewRequest(http.MethodGet, "/capsules", nil))
	if capPageRec.Code != http.StatusOK || !strings.Contains(capPageRec.Body.String(), "社区时光胶囊馆") {
		t.Fatalf("capsules page failed: %d", capPageRec.Code)
	}
}
