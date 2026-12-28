package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/model"
)

type throttleMockStore struct {
	interactiveMockStore
	createdNotifs []*model.Notification
	loungeMsgs    []*model.LoungeMessage
}

func (m *throttleMockStore) CreateNotification(_ context.Context, n *model.Notification) error {
	n.ID = int64(len(m.createdNotifs) + 1)
	m.createdNotifs = append(m.createdNotifs, n)
	return nil
}

func (m *throttleMockStore) CreateLoungeMessage(_ context.Context, msg *model.LoungeMessage) error {
	msg.ID = int64(len(m.loungeMsgs) + 1)
	m.loungeMsgs = append(m.loungeMsgs, msg)
	return nil
}

func (m *throttleMockStore) GetUserBySessionHash(_ context.Context, _ string) (*model.User, error) {
	return &model.User{ID: 1, Username: "admin1", DisplayName: "那一瞬间", Role: model.RoleMember}, nil
}

func (m *throttleMockStore) CreateComment(_ context.Context, cm *model.Comment) error {
	cm.ID = 99
	cm.FloorNo = 2
	return nil
}

func (m *throttleMockStore) ListPosts(_ context.Context, _ model.PostFilter) ([]model.Post, int, error) {
	return []model.Post{
		{ID: 1, CategoryName: "综合讨论", AuthorDisplayName: "管理员", Title: "置顶欢迎帖", Body: "置顶内容", IsPinned: true, IsFeatured: true, CreatedAt: time.Now()},
		{ID: 2, CategoryName: "技术讨论", AuthorDisplayName: "小林", Title: "非置顶活跃讨论帖", Body: "热议正文", LikeCount: 5, CommentCount: 4, CreatedAt: time.Now()},
	}, 2, nil
}

func TestActionThrottleWindowAndNotifyDedup(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	th := newActionThrottle()
	th.nowFn = func() time.Time { return now }

	// Allow 3 quick bursts within 10s, gently deny 4th.
	for i := 0; i < 3; i++ {
		if ok, _ := th.Allow("lounge:1", 3, 10*time.Second); !ok {
			t.Fatalf("attempt %d should be allowed", i+1)
		}
		now = now.Add(time.Second)
	}
	if ok, wait := th.Allow("lounge:1", 3, 10*time.Second); ok || wait <= 0 {
		t.Fatalf("4th rapid message should be gently throttled, got ok=%v wait=%v", ok, wait)
	}

	// After window expires, sending works again.
	now = now.Add(10 * time.Second)
	if ok, _ := th.Allow("lounge:1", 3, 10*time.Second); !ok {
		t.Fatal("expected action to be allowed again after cooldown")
	}

	// Notification dedup: only first follow notification passes within 10 minutes.
	if !th.ShouldNotify("follow:2:1", 10*time.Minute) {
		t.Fatal("first follow notification should pass")
	}
	now = now.Add(30 * time.Second)
	if th.ShouldNotify("follow:2:1", 10*time.Minute) {
		t.Fatal("duplicate follow notification within 10m should be suppressed")
	}
	now = now.Add(10 * time.Minute)
	if !th.ShouldNotify("follow:2:1", 10*time.Minute) {
		t.Fatal("follow notification after 10m cooldown should pass again")
	}
}

func TestFollowAndLoungeGentleRateLimitAndNotificationDedup(t *testing.T) {
	st := &throttleMockStore{}
	srv, err := NewServer(st, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: auth.SessionCookieName, Value: "valid-token"}

	// Rapid follow/unfollow: first 2 clicks succeed, 3rd returns 429 gentle prompt.
	for i := 1; i <= 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/u/linus_gopher/follow", nil)
		req.Header.Set("Accept", "application/json")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("click %d: expected 200, got %d (%s)", i, rec.Code, rec.Body.String())
		}
	}
	req3 := httptest.NewRequest(http.MethodPost, "/u/linus_gopher/follow", nil)
	req3.Header.Set("Accept", "application/json")
	req3.AddCookie(cookie)
	rec3 := httptest.NewRecorder()
	srv.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusTooManyRequests || !strings.Contains(rec3.Body.String(), "稍等") {
		t.Fatalf("expected 429 gentle hint on 3rd rapid follow click, got %d: %s", rec3.Code, rec3.Body.String())
	}

	// Simulate window moving past 10s so user can re-follow again, but still within 10m notification dedup.
	baseNow := time.Now().Add(15 * time.Second)
	srv.throttle.nowFn = func() time.Time { return baseNow }
	req4 := httptest.NewRequest(http.MethodPost, "/u/linus_gopher/follow", nil)
	req4.Header.Set("Accept", "application/json")
	req4.AddCookie(cookie)
	rec4 := httptest.NewRecorder()
	srv.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusOK {
		t.Fatalf("expected 200 after 15s cooldown, got %d", rec4.Code)
	}

	// Recipient should have received AT MOST 1 follow notification despite re-following!
	followNotifs := 0
	for _, n := range st.createdNotifs {
		if n.Kind == "follow" {
			followNotifs++
		}
	}
	if followNotifs != 1 {
		t.Fatalf("expected exactly 1 deduplicated follow notification, got %d", followNotifs)
	}

	// Rapid lounge messages: first 3 succeed, 4th returns 429 gentle prompt.
	for i := 1; i <= 3; i++ {
		body := fmt.Sprintf(`{"body":"短消息测试 %d","is_danmaku":false}`, i)
		lReq := httptest.NewRequest(http.MethodPost, "/api/v1/lounge", strings.NewReader(body))
		lReq.Header.Set("Content-Type", "application/json")
		lReq.AddCookie(cookie)
		lRec := httptest.NewRecorder()
		srv.ServeHTTP(lRec, lReq)
		if lRec.Code != http.StatusCreated {
			t.Fatalf("lounge msg %d: expected 201, got %d (%s)", i, lRec.Code, lRec.Body.String())
		}
	}
	lReq4 := httptest.NewRequest(http.MethodPost, "/api/v1/lounge", strings.NewReader(`{"body":"短消息测试 4","is_danmaku":false}`))
	lReq4.Header.Set("Content-Type", "application/json")
	lReq4.AddCookie(cookie)
	lRec4 := httptest.NewRecorder()
	srv.ServeHTTP(lRec4, lReq4)
	if lRec4.Code != http.StatusTooManyRequests || !strings.Contains(lRec4.Body.String(), "稍等") {
		t.Fatalf("expected 429 gentle hint on 4th rapid lounge message, got %d: %s", lRec4.Code, lRec4.Body.String())
	}
}

func TestReplyMentionDedupAndHomeSpotlightAndPresenceSSR(t *testing.T) {
	st := &throttleMockStore{}
	srv, err := NewServer(st, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: auth.SessionCookieName, Value: "valid-token"}

	// 1. Replying to post (AuthorID=2, username=linus_gopher) AND @linus_gopher in body must send ONLY 1 notification!
	form := url.Values{"body": {"赞同 @linus_gopher 的观点，写得很清楚"}}
	cReq := httptest.NewRequest(http.MethodPost, "/posts/10/comments", strings.NewReader(form.Encode()))
	cReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cReq.Header.Set("Accept", "application/json")
	cReq.AddCookie(cookie)
	cRec := httptest.NewRecorder()
	srv.ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusCreated || !strings.Contains(cRec.Body.String(), `"redirect_url":"/posts/10#comment-99"`) {
		t.Fatalf("expected 201 JSON comment response with redirect_url, got %d: %s", cRec.Code, cRec.Body.String())
	}
	if len(st.createdNotifs) != 1 {
		t.Fatalf("expected exactly 1 deduplicated notification (not reply+mention duplicate), got %d", len(st.createdNotifs))
	}

	// 2. Home SSR picks non-pinned post for Spotlight AND includes logged-in real user in online count & names.
	hReq := httptest.NewRequest(http.MethodGet, "/", nil)
	hReq.AddCookie(cookie)
	hRec := httptest.NewRecorder()
	srv.ServeHTTP(hRec, hReq)
	if hRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on home, got %d", hRec.Code)
	}
	html := hRec.Body.String()
	// The feed also contains both titles, so check the spotlight in isolation.
	spotIdx := strings.Index(html, "bento-spotlight")
	feedIdx := strings.Index(html, `id="feed-discussion-list"`)
	liveIdx := strings.Index(html, "bento-live")
	if spotIdx < 0 || feedIdx <= spotIdx || liveIdx <= feedIdx {
		t.Fatal("expected focus story, discussion list and online panel in reading order")
	}
	cover := html[spotIdx:feedIdx]
	if !strings.Contains(cover, "非置顶活跃讨论帖") || strings.Contains(cover, "置顶欢迎帖") {
		t.Fatal("expected spotlight to feature the active non-pinned post")
	}
	if !strings.Contains(cover, `class="cover-art"`) || !strings.Contains(cover, `data-peek-post=`) {
		t.Fatal("expected illustration and quick preview for the focus story")
	}
	if !strings.Contains(html, `id="home-online-count">1<`) || !strings.Contains(html, "当前在线：那一瞬间") {
		t.Fatal("expected SSR home page to display steady online count 1 and active user name immediately")
	}
}
