package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/oauth"
	"github.com/LC-crypto-max/agora/internal/store"
)

type fakeOAuthProvider struct {
	name    string
	display string
	profile *oauth.Profile
}

func (f *fakeOAuthProvider) Name() string        { return f.name }
func (f *fakeOAuthProvider) DisplayName() string { return f.display }
func (f *fakeOAuthProvider) AuthURL(state, redirectURI string) string {
	return "https://idp.example/auth?state=" + url.QueryEscape(state) + "&redirect_uri=" + url.QueryEscape(redirectURI)
}
func (f *fakeOAuthProvider) ExchangeAndFetchProfile(_ context.Context, _, _ string) (*oauth.Profile, error) {
	return f.profile, nil
}

type oauthMockStore struct {
	interactiveMockStore
	nextUserID int64
	usersByID  map[int64]*model.User
	identities map[string]*model.UserIdentity // key: provider:providerUserID
}

func newOAuthMockStore() *oauthMockStore {
	return &oauthMockStore{
		nextUserID: 100,
		usersByID:  make(map[int64]*model.User),
		identities: make(map[string]*model.UserIdentity),
	}
}

func (m *oauthMockStore) CreateUser(_ context.Context, u *model.User) error {
	m.nextUserID++
	u.ID = m.nextUserID
	cp := *u
	m.usersByID[u.ID] = &cp
	return nil
}

func (m *oauthMockStore) GetUserByIdentity(_ context.Context, provider, providerUserID string) (*model.User, error) {
	id, ok := m.identities[provider+":"+providerUserID]
	if !ok {
		return nil, store.ErrNotFound
	}
	u, ok := m.usersByID[id.UserID]
	if !ok {
		return nil, store.ErrNotFound
	}
	return u, nil
}

func (m *oauthMockStore) UpsertUserIdentity(_ context.Context, ident *model.UserIdentity) error {
	key := ident.Provider + ":" + ident.ProviderUserID
	if existing, ok := m.identities[key]; ok && existing.UserID != ident.UserID {
		return store.ErrConflict
	}
	cp := *ident
	m.identities[key] = &cp
	return nil
}

func (m *oauthMockStore) ListUserIdentities(_ context.Context, userID int64) ([]model.UserIdentity, error) {
	var out []model.UserIdentity
	for _, id := range m.identities {
		if id.UserID == userID {
			out = append(out, *id)
		}
	}
	return out, nil
}

func (m *oauthMockStore) DeleteUserIdentity(_ context.Context, userID int64, provider string) error {
	for k, id := range m.identities {
		if id.UserID == userID && id.Provider == provider {
			delete(m.identities, k)
			return nil
		}
	}
	return store.ErrNotFound
}

func TestOAuthLoginAutoRegisterBindAndUnbind(t *testing.T) {
	st := newOAuthMockStore()
	gh := &fakeOAuthProvider{
		name:    oauth.ProviderGitHub,
		display: "GitHub",
		profile: &oauth.Profile{Provider: oauth.ProviderGitHub, ProviderUserID: "gh-777", Username: "octo", DisplayName: "Octo Dev", Email: "octo@example.com"},
	}
	qq := &fakeOAuthProvider{
		name:    oauth.ProviderQQ,
		display: "QQ 互联",
		profile: &oauth.Profile{Provider: oauth.ProviderQQ, ProviderUserID: "qq-888", Username: "企鹅", DisplayName: "企鹅"},
	}
	s, err := NewServerWithOptions(st, nil, nil, nil, Options{OAuth: oauth.NewRegistry(gh, qq)})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Start GitHub OAuth -> sets HttpOnly state cookie and redirects to provider
	startRec := httptest.NewRecorder()
	s.ServeHTTP(startRec, httptest.NewRequest(http.MethodGet, "/auth/oauth/github?next=/graph", nil))
	if startRec.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d", startRec.Code)
	}
	loc, _ := url.Parse(startRec.Header().Get("Location"))
	state := loc.Query().Get("state")
	if state == "" {
		t.Fatal("missing state param in redirect")
	}
	cookies := startRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("missing oauth state cookie")
	}

	// 2. Tampered state must be rejected
	badReq := httptest.NewRequest(http.MethodGet, "/auth/oauth/github/callback?state=tampered&code=abc", nil)
	badReq.AddCookie(cookies[0])
	badRec := httptest.NewRecorder()
	s.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusSeeOther || badRec.Header().Get("Location") != "/login" {
		t.Fatalf("expected redirect to /login on bad state, got %d %s", badRec.Code, badRec.Header().Get("Location"))
	}

	// 3. Valid callback creates user, links GitHub identity, starts session, redirects to /graph
	cbReq := httptest.NewRequest(http.MethodGet, "/auth/oauth/github/callback?state="+state+"&code=good_code", nil)
	cbReq.AddCookie(cookies[0])
	cbRec := httptest.NewRecorder()
	s.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusSeeOther || cbRec.Header().Get("Location") != "/graph" {
		t.Fatalf("expected redirect to /graph, got %d %s", cbRec.Code, cbRec.Header().Get("Location"))
	}
	if len(st.usersByID) != 1 || len(st.identities) != 1 {
		t.Fatalf("expected 1 created user and 1 linked identity, got users=%d idents=%d", len(st.usersByID), len(st.identities))
	}
	var createdUser *model.User
	for _, u := range st.usersByID {
		createdUser = u
	}

	// 4. Bind QQ to the same logged-in Agora user
	bindStartReq := httptest.NewRequest(http.MethodGet, "/auth/oauth/qq?intent=bind", nil)
	bindStartReq = bindStartReq.WithContext(context.WithValue(bindStartReq.Context(), currentUserKey, createdUser))
	bindStartRec := httptest.NewRecorder()
	s.ServeHTTP(bindStartRec, bindStartReq)
	bindLoc, _ := url.Parse(bindStartRec.Header().Get("Location"))
	bindState := bindLoc.Query().Get("state")

	bindCbReq := httptest.NewRequest(http.MethodGet, "/auth/oauth/qq/callback?state="+bindState+"&code=qq_code", nil)
	bindCbReq = bindCbReq.WithContext(context.WithValue(bindCbReq.Context(), currentUserKey, createdUser))
	for _, c := range bindStartRec.Result().Cookies() {
		bindCbReq.AddCookie(c)
	}
	bindCbRec := httptest.NewRecorder()
	s.ServeHTTP(bindCbRec, bindCbReq)
	if bindCbRec.Code != http.StatusSeeOther || bindCbRec.Header().Get("Location") != "/account" {
		t.Fatalf("expected bind redirect to /account, got %d %s", bindCbRec.Code, bindCbRec.Header().Get("Location"))
	}
	if len(st.identities) != 2 {
		t.Fatalf("expected 2 linked identities (github + qq), got %d", len(st.identities))
	}

	// 5. Unbind QQ cleanly
	unbindReq := httptest.NewRequest(http.MethodPost, "/account/oauth/qq/unbind", nil)
	unbindReq = unbindReq.WithContext(context.WithValue(unbindReq.Context(), currentUserKey, createdUser))
	unbindRec := httptest.NewRecorder()
	s.ServeHTTP(unbindRec, unbindReq)
	if unbindRec.Code != http.StatusSeeOther || len(st.identities) != 1 {
		t.Fatalf("expected unbind success leaving 1 identity, got status=%d idents=%d", unbindRec.Code, len(st.identities))
	}

	// 6. Login page renders OAuth buttons cleanly
	loginRec := httptest.NewRecorder()
	s.ServeHTTP(loginRec, httptest.NewRequest(http.MethodGet, "/login", nil))
	if !strings.Contains(loginRec.Body.String(), "/auth/oauth/github") || !strings.Contains(loginRec.Body.String(), "/auth/oauth/qq") {
		t.Fatalf("login page missing configured OAuth links")
	}
}
