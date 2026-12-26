package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/plugin"
	"github.com/LC-crypto-max/agora/internal/search"
	"github.com/LC-crypto-max/agora/internal/store"
	"github.com/LC-crypto-max/agora/internal/web"
	"github.com/jackc/pgx/v5"
)

// Each test gets a private schema. Never fall back to the application database.
func testDatabase(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("set TEST_DATABASE_URL to an isolated PostgreSQL test database")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("invalid TEST_DATABASE_URL")
	}
	ctx := context.Background()
	db, err := pgx.Connect(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("forum_test_%d", time.Now().UnixNano())
	if _, err = db.Exec(ctx, "CREATE SCHEMA "+name); err != nil {
		db.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer db.Close(ctx)
		if _, err := db.Exec(ctx, "DROP SCHEMA "+name+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	q := u.Query()
	q.Set("search_path", name)
	u.RawQuery = q.Encode()
	return u.String()
}

func TestReleaseConfig(t *testing.T) {
	for _, input := range []struct {
		mode, origin, addr, registration string
		seed, ok                         bool
	}{
		{"local", "", "127.0.0.1:8080", "", true, true},
		{"local", "", "0.0.0.0:8080", "", true, false},
		{"prod", "", "127.0.0.1:8080", "", false, false},
		{"production", "https://forum.example.org", "127.0.0.1:8080", "", false, true},
		{"production", "https://forum.example.org", "127.0.0.1:8080", "open", false, true},
		{"production", "https://forum.example.org", "127.0.0.1:8080", "yes", false, false},
		{"production", "https://forum.example.org", "127.0.0.1:8080", "", true, false},
		{"production", "https://forum.example.org", ":8080", "", false, false},
		{"production", "", "127.0.0.1:8080", "", false, false},
		{"production", "http://forum.example.org", "127.0.0.1:8080", "", false, false},
		{"production", "https://host/path", "127.0.0.1:8080", "", false, false},
		{"local", "https://forum.example.org", "127.0.0.1:8080", "", false, false},
	} {
		opts, err := releaseOptions(input.mode, input.origin, input.addr, input.registration, input.seed)
		if (err == nil) != input.ok {
			t.Errorf("%+v got %v", input, err)
		}
		if err == nil && input.mode == "production" && (opts.RegistrationClosed != (input.registration != "open") || opts.Demo) {
			t.Errorf("bad defaults: %+v", opts)
		}
	}
}

func TestProductionBootstrap(t *testing.T) {
	ctx := context.Background()
	st, err := store.NewPostgresStore(ctx, testDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.Prepare(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := st.CheckAdmin(ctx); err == nil {
		t.Fatal("production must require admin")
	}
	if err := st.Prepare(ctx, false); err == nil {
		t.Fatal("local mode accepted production database")
	}
	if err := st.Seed(ctx); err == nil {
		t.Fatal("demo seed accepted production database")
	}
	const pw = "a-long-random-test-value"
	if err := createAdmin(ctx, st, "owner", "owner@example.org", strings.NewReader(pw+"\n")); err != nil {
		t.Fatal(err)
	}
	if err := createAdmin(ctx, st, "other", "other@example.org", strings.NewReader(pw)); err == nil {
		t.Fatal("repeated bootstrap")
	}
	if err := st.CheckAdmin(ctx); err != nil {
		t.Fatal(err)
	}
	stats, err := st.Stats(ctx)
	if err != nil || stats.UserCount != 1 || stats.PostCount != 0 || stats.CategoryCount == 0 {
		t.Fatalf("unexpected data: %+v %v", stats, err)
	}
	user, err := st.GetUserByLogin(ctx, "owner")
	if err != nil || !user.IsAdmin() || !auth.VerifyPassword(user.PasswordHash, pw) {
		t.Fatal("incorrect admin")
	}
	const origin = "https://forum.example.org"
	s, err := web.NewServerWithOptions(st, nil, nil, nil, web.Options{PublicOrigin: origin})
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"username": {"member"}, "email": {"member@example.org"}, "password": {pw}, "confirm_password": {pw}}
	req := httptest.NewRequest("POST", origin+"/register", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", origin)
	req.TLS = nil
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-For", "192.0.2.11")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("registration %d: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Error("missing secure session")
	}
	m, err := st.GetUserByLogin(ctx, "member")
	if err != nil || m.Role != model.RoleMember {
		t.Error("registration must create a member")
	}
}

func TestExistingLocalUsersCannotBecomeProduction(t *testing.T) {
	ctx := context.Background()
	st, err := store.NewPostgresStore(ctx, testDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(ctx, &model.User{Username: "legacy", Email: "old@example.org", Role: model.RoleAdmin, DisplayName: "legacy", PasswordHash: "disabled"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Prepare(ctx, true); err == nil {
		t.Fatal("legacy users adopted")
	}
	if err := st.Prepare(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := st.Prepare(ctx, true); err == nil {
		t.Fatal("development database adopted")
	}
}

func TestVersionedMigrationsModerationAndSessionPurge(t *testing.T) {
	ctx := context.Background()
	st, err := store.NewPostgresStore(ctx, testDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	// Re-running Migrate must be idempotent.
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("second Migrate failed: %v", err)
	}
	versions, err := st.AppliedMigrations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) < 2 || versions[0] != "001_init.sql" || versions[1] != "002_moderation.sql" {
		t.Fatalf("unexpected applied migrations: %v", versions)
	}
	if err := st.Prepare(ctx, true); err != nil {
		t.Fatal(err)
	}

	const adminPW = "admin-super-secret-pass"
	const memberPW = "member-secret-pass"
	if err := createAdmin(ctx, st, "modadmin", "modadmin@example.org", strings.NewReader(adminPW+"\n")); err != nil {
		t.Fatal(err)
	}
	memberHash, err := auth.HashPassword(memberPW)
	if err != nil {
		t.Fatal(err)
	}
	member := &model.User{
		Username:     "alice_mem",
		Email:        "alice@example.org",
		DisplayName:  "Alice",
		Role:         model.RoleMember,
		PasswordHash: memberHash,
	}
	if err := st.CreateUser(ctx, member); err != nil {
		t.Fatal(err)
	}

	// Test expired session cleanup
	_, expiredHash, _ := auth.NewSessionToken()
	if err := st.CreateSession(ctx, &model.Session{
		TokenHash: expiredHash,
		UserID:    member.ID,
		ExpiresAt: time.Now().Add(-1 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	purged, err := st.PurgeExpiredSessions(ctx)
	if err != nil || purged != 1 {
		t.Fatalf("expected 1 expired session purged, got %d (err=%v)", purged, err)
	}

	const origin = "https://forum.example.org"
	rl := plugin.NewRateLimiterPlugin(20, time.Minute)
	audit := plugin.NewActivityAuditPlugin(30)
	reg := plugin.NewRegistry(rl, audit)
	srv, err := web.NewServerWithOptions(st, search.NewEngine(st), reg, audit, web.Options{PublicOrigin: origin, RegistrationClosed: true})
	if err != nil {
		t.Fatal(err)
	}

	doReq := func(method, path, ip string, body url.Values, cookies []*http.Cookie) *httptest.ResponseRecorder {
		var reader *strings.Reader
		if body != nil {
			reader = strings.NewReader(body.Encode())
		} else {
			reader = strings.NewReader("")
		}
		req := httptest.NewRequest(method, origin+path, reader)
		req.RemoteAddr = "127.0.0.1:4321"
		req.TLS = nil
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-For", ip)
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", origin)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	// Login both admin and member from distinct proxied client IPs.
	adminLogin := doReq(http.MethodPost, "/login", "198.51.100.10", url.Values{"login": {"modadmin"}, "password": {adminPW}}, nil)
	if adminLogin.Code != http.StatusSeeOther {
		t.Fatalf("admin login failed: %d", adminLogin.Code)
	}
	adminCookies := adminLogin.Result().Cookies()

	memberLogin := doReq(http.MethodPost, "/login", "198.51.100.11", url.Values{"login": {"alice_mem"}, "password": {memberPW}}, nil)
	if memberLogin.Code != http.StatusSeeOther {
		t.Fatalf("member login failed: %d", memberLogin.Code)
	}
	memberCookies := memberLogin.Result().Cookies()

	// Member creates a post.
	cats, _ := st.ListCategories(ctx)
	createRec := doReq(http.MethodPost, "/posts", "198.51.100.11", url.Values{
		"category_id": {fmt.Sprintf("%d", cats[0].ID)},
		"title":       {"治理测试帖子"},
		"body":        {"用于验证置顶、锁帖与封禁功能的完整帖子正文内容。"},
	}, memberCookies)
	if createRec.Code != http.StatusSeeOther {
		t.Fatalf("create post failed: %d", createRec.Code)
	}
	postPath := createRec.Header().Get("Location")

	// Member cannot pin or lock.
	if rec := doReq(http.MethodPost, postPath+"/pin", "198.51.100.11", url.Values{}, memberCookies); rec.Code != http.StatusForbidden {
		t.Fatalf("member should not pin post, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, postPath+"/lock", "198.51.100.11", url.Values{}, memberCookies); rec.Code != http.StatusForbidden {
		t.Fatalf("member should not lock post, got %d", rec.Code)
	}

	// Admin pins and locks the post.
	if rec := doReq(http.MethodPost, postPath+"/pin", "198.51.100.10", url.Values{}, adminCookies); rec.Code != http.StatusSeeOther {
		t.Fatalf("admin pin failed: %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, postPath+"/lock", "198.51.100.10", url.Values{}, adminCookies); rec.Code != http.StatusSeeOther {
		t.Fatalf("admin lock failed: %d", rec.Code)
	}

	// Member commenting on locked post must get 403; admin commenting succeeds.
	if rec := doReq(http.MethodPost, postPath+"/comments", "198.51.100.11", url.Values{"body": {"尝试回复锁定帖"}}, memberCookies); rec.Code != http.StatusForbidden {
		t.Fatalf("member comment on locked post should be 403, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, postPath+"/comments", "198.51.100.10", url.Values{"body": {"管理员说明：本帖已归档。"}}, adminCookies); rec.Code != http.StatusSeeOther {
		t.Fatalf("admin comment on locked post failed: %d", rec.Code)
	}

	// Admin bans member -> existing member session immediately revoked & re-login denied.
	banPath := fmt.Sprintf("/account/users/%d/ban", member.ID)
	if rec := doReq(http.MethodPost, banPath, "198.51.100.10", url.Values{"banned": {"1"}, "reason": {"spam test"}}, adminCookies); rec.Code != http.StatusSeeOther {
		t.Fatalf("admin ban failed: %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/account", "198.51.100.11", nil, memberCookies); rec.Code != http.StatusSeeOther {
		t.Fatalf("banned member session should redirect to login, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/login", "198.51.100.11", url.Values{"login": {"alice_mem"}, "password": {memberPW}}, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("banned member login must be rejected, got %d", rec.Code)
	}

	// Verify durable moderation logs were written.
	logs, err := st.ListModerationLogs(ctx, 10)
	if err != nil || len(logs) < 3 {
		t.Fatalf("expected >= 3 moderation logs, got %d (err=%v)", len(logs), err)
	}
}

func TestDanmakuFilterEmailVerificationAndDemoSessionRevocation(t *testing.T) {
	ctx := context.Background()
	st, err := store.NewPostgresStore(ctx, testDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.Seed(ctx); err != nil {
		t.Fatal(err)
	}

	// Simulate an active demo account session and verify RevokeDemoSessions clears only demo accounts.
	demoAdmin, err := st.GetUserByUsername(ctx, "admin")
	if err != nil || !demoAdmin.IsDemoAccount() {
		t.Fatalf("expected seeded admin to be recognized as demo account: %+v %v", demoAdmin, err)
	}
	_, demoSessHash, _ := auth.NewSessionToken()
	if err := st.CreateSession(ctx, &model.Session{
		TokenHash: demoSessHash,
		UserID:    demoAdmin.ID,
		ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	srv, err := web.NewServerWithOptions(st, search.NewEngine(st), nil, nil, web.Options{Demo: true})
	if err != nil {
		t.Fatal(err)
	}

	// Register a real user and verify demo session revocation leaves real user session intact.
	regForm := url.Values{
		"username":         {"realhuman"},
		"email":            {"realhuman@example.com"},
		"password":         {"RealHuman123!"},
		"confirm_password": {"RealHuman123!"},
	}
	regReq := httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(regForm.Encode()))
	regReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusSeeOther {
		t.Fatalf("register real user failed: %d", regRec.Code)
	}
	userCookies := regRec.Result().Cookies()

	revoked, err := st.RevokeDemoSessions(ctx)
	if err != nil || revoked != 1 {
		t.Fatalf("expected 1 demo session revoked, got %d (err=%v)", revoked, err)
	}
	if _, err := st.GetUserBySessionHash(ctx, demoSessHash); err == nil {
		t.Fatal("demo account session should have been revoked")
	}

	// 1. Danmaku blocked word / external URL rejection
	badDanmaku := httptest.NewRequest(http.MethodPost, "/api/v1/lounge", strings.NewReader(`{"body":"来玩赌.博稳赚 https://evil.example.com","is_danmaku":true}`))
	badDanmaku.Header.Set("Content-Type", "application/json")
	for _, c := range userCookies {
		badDanmaku.AddCookie(c)
	}
	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, badDanmaku)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blocked danmaku, got %d: %s", badRec.Code, badRec.Body.String())
	}

	// Clean danmaku succeeds
	okDanmaku := httptest.NewRequest(http.MethodPost, "/api/v1/lounge", strings.NewReader(`{"body":"大家好，Agora 体验很不错！","is_danmaku":true}`))
	okDanmaku.Header.Set("Content-Type", "application/json")
	for _, c := range userCookies {
		okDanmaku.AddCookie(c)
	}
	okRec := httptest.NewRecorder()
	srv.ServeHTTP(okRec, okDanmaku)
	if okRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for clean danmaku, got %d: %s", okRec.Code, okRec.Body.String())
	}

	// 2. Email verification code: send -> cooldown check -> bind email -> verify DB updated
	sendReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/email-code", strings.NewReader(`{"email":"bound@example.com","purpose":"bind_email"}`))
	sendReq.Header.Set("Content-Type", "application/json")
	for _, c := range userCookies {
		sendReq.AddCookie(c)
	}
	sendRec := httptest.NewRecorder()
	srv.ServeHTTP(sendRec, sendReq)
	if sendRec.Code != http.StatusOK || !strings.Contains(sendRec.Body.String(), `"dev_code"`) {
		t.Fatalf("expected 200 with dev_code in local mode, got %d: %s", sendRec.Code, sendRec.Body.String())
	}
	// Extract dev_code
	bodyStr := sendRec.Body.String()
	_, after, ok := strings.Cut(bodyStr, `"dev_code":"`)
	if !ok || len(after) < 6 {
		t.Fatalf("could not parse dev_code from %s", bodyStr)
	}
	code := after[:6]

	// Immediate resend must hit 60s cooldown (429)
	resendReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/email-code", strings.NewReader(`{"email":"bound@example.com","purpose":"bind_email"}`))
	resendReq.Header.Set("Content-Type", "application/json")
	for _, c := range userCookies {
		resendReq.AddCookie(c)
	}
	resendRec := httptest.NewRecorder()
	srv.ServeHTTP(resendRec, resendReq)
	if resendRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 resend cooldown, got %d", resendRec.Code)
	}

	// Submit bind email form with the 6-digit code
	bindForm := url.Values{"email": {"bound@example.com"}, "code": {code}}
	bindReq := httptest.NewRequest(http.MethodPost, "/account/email/bind", strings.NewReader(bindForm.Encode()))
	bindReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range userCookies {
		bindReq.AddCookie(c)
	}
	bindRec := httptest.NewRecorder()
	srv.ServeHTTP(bindRec, bindReq)
	if bindRec.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 after bind email, got %d", bindRec.Code)
	}

	updatedUser, err := st.GetUserByUsername(ctx, "realhuman")
	if err != nil || updatedUser.Email != "bound@example.com" || !updatedUser.EmailVerified {
		t.Fatalf("expected email to be bound and verified, got: %+v (err=%v)", updatedUser, err)
	}

	// 3. Forgot password flow with email code
	fpSend := httptest.NewRequest(http.MethodPost, "/api/v1/auth/email-code", strings.NewReader(`{"email":"bound@example.com","purpose":"reset_password"}`))
	fpSend.Header.Set("Content-Type", "application/json")
	fpSendRec := httptest.NewRecorder()
	srv.ServeHTTP(fpSendRec, fpSend)
	if fpSendRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on reset_password code send, got %d: %s", fpSendRec.Code, fpSendRec.Body.String())
	}
	_, fpAfter, ok := strings.Cut(fpSendRec.Body.String(), `"dev_code":"`)
	if !ok || len(fpAfter) < 6 {
		t.Fatalf("missing reset dev_code: %s", fpSendRec.Body.String())
	}
	resetCode := fpAfter[:6]

	resetForm := url.Values{
		"email":            {"bound@example.com"},
		"code":             {resetCode},
		"new_password":     {"BrandNewPass456!"},
		"confirm_password": {"BrandNewPass456!"},
	}
	resetReq := httptest.NewRequest(http.MethodPost, "/forgot-password", strings.NewReader(resetForm.Encode()))
	resetReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resetRec := httptest.NewRecorder()
	srv.ServeHTTP(resetRec, resetReq)
	if resetRec.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 after password reset, got %d: %s", resetRec.Code, resetRec.Body.String())
	}
	afterReset, err := st.GetUserByUsername(ctx, "realhuman")
	if err != nil || !auth.VerifyPassword(afterReset.PasswordHash, "BrandNewPass456!") {
		t.Fatal("password should have been updated via email verification code")
	}
}
