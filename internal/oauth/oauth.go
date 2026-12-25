package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	ProviderGitHub = "github"
	ProviderQQ     = "qq"
	ProviderWeChat = "wechat"
)

// Profile is the normalized external identity returned by any OAuth2 provider.
type Profile struct {
	Provider       string
	ProviderUserID string
	Username       string
	DisplayName    string
	Email          string
	AvatarURL      string
}

// ProviderStatus describes a supported OAuth provider for UI rendering.
type ProviderStatus struct {
	Name         string
	DisplayName  string
	Configured   bool
	CallbackPath string
	EnvHint      string
}

// Provider defines the OAuth2 authorization and profile exchange contract.
type Provider interface {
	Name() string
	DisplayName() string
	AuthURL(state, redirectURI string) string
	ExchangeAndFetchProfile(ctx context.Context, code, redirectURI string) (*Profile, error)
}

type Registry struct {
	providers map[string]Provider
}

func NewRegistry(list ...Provider) *Registry {
	r := &Registry{providers: make(map[string]Provider)}
	for _, p := range list {
		if p != nil {
			r.providers[p.Name()] = p
		}
	}
	return r
}

// FromEnv constructs an OAuth Registry from environment variables.
func FromEnv(getenv func(string) string) *Registry {
	var list []Provider
	if id, sec := strings.TrimSpace(getenv("AGORA_OAUTH_GITHUB_CLIENT_ID")), strings.TrimSpace(getenv("AGORA_OAUTH_GITHUB_CLIENT_SECRET")); id != "" && sec != "" {
		list = append(list, NewGitHubProvider(id, sec))
	}
	if id, sec := strings.TrimSpace(getenv("AGORA_OAUTH_QQ_CLIENT_ID")), strings.TrimSpace(getenv("AGORA_OAUTH_QQ_CLIENT_SECRET")); id != "" && sec != "" {
		list = append(list, NewQQProvider(id, sec))
	}
	if id, sec := strings.TrimSpace(getenv("AGORA_OAUTH_WECHAT_APP_ID")), strings.TrimSpace(getenv("AGORA_OAUTH_WECHAT_APP_SECRET")); id != "" && sec != "" {
		list = append(list, NewWeChatProvider(id, sec))
	}
	return NewRegistry(list...)
}

func (r *Registry) Get(name string) (Provider, bool) {
	if r == nil {
		return nil, false
	}
	p, ok := r.providers[strings.ToLower(strings.TrimSpace(name))]
	return p, ok
}

func (r *Registry) HasAny() bool {
	return r != nil && len(r.providers) > 0
}

func (r *Registry) StatusList() []ProviderStatus {
	specs := []struct {
		name, display, envHint string
	}{
		{ProviderGitHub, "GitHub", "AGORA_OAUTH_GITHUB_CLIENT_ID / AGORA_OAUTH_GITHUB_CLIENT_SECRET"},
		{ProviderQQ, "QQ 互联", "AGORA_OAUTH_QQ_CLIENT_ID / AGORA_OAUTH_QQ_CLIENT_SECRET"},
		{ProviderWeChat, "微信扫码", "AGORA_OAUTH_WECHAT_APP_ID / AGORA_OAUTH_WECHAT_APP_SECRET"},
	}
	out := make([]ProviderStatus, 0, len(specs))
	for _, sp := range specs {
		_, configured := r.Get(sp.name)
		out = append(out, ProviderStatus{
			Name:         sp.name,
			DisplayName:  sp.display,
			Configured:   configured,
			CallbackPath: "/auth/oauth/" + sp.name + "/callback",
			EnvHint:      sp.envHint,
		})
	}
	return out
}

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second}
}

// ---------- GitHub OAuth2 Provider ----------

type GitHubProvider struct {
	ClientID     string
	ClientSecret string
	AuthBaseURL  string
	APIBaseURL   string
	HTTPClient   *http.Client
}

func NewGitHubProvider(clientID, clientSecret string) *GitHubProvider {
	return &GitHubProvider{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		AuthBaseURL:  "https://github.com",
		APIBaseURL:   "https://api.github.com",
		HTTPClient:   defaultHTTPClient(),
	}
}

func (p *GitHubProvider) Name() string        { return ProviderGitHub }
func (p *GitHubProvider) DisplayName() string { return "GitHub" }

func (p *GitHubProvider) AuthURL(state, redirectURI string) string {
	q := url.Values{
		"client_id":    {p.ClientID},
		"redirect_uri": {redirectURI},
		"scope":        {"read:user user:email"},
		"state":        {state},
	}
	return strings.TrimRight(p.AuthBaseURL, "/") + "/login/oauth/authorize?" + q.Encode()
}

func (p *GitHubProvider) ExchangeAndFetchProfile(ctx context.Context, code, redirectURI string) (*Profile, error) {
	client := p.HTTPClient
	if client == nil {
		client = defaultHTTPClient()
	}
	form := url.Values{
		"client_id":     {p.ClientID},
		"client_secret": {p.ClientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.AuthBaseURL, "/")+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github token request: %w", err)
	}
	defer resp.Body.Close()

	var tok struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tok); err != nil {
		return nil, fmt.Errorf("decode github token: %w", err)
	}
	if tok.AccessToken == "" {
		return nil, fmt.Errorf("github oauth failed: %s %s", tok.Error, tok.ErrorDesc)
	}

	userReq, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(p.APIBaseURL, "/")+"/user", nil)
	if err != nil {
		return nil, err
	}
	userReq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	userReq.Header.Set("Accept", "application/vnd.github+json")
	userReq.Header.Set("User-Agent", "Agora-Forum")

	userResp, err := client.Do(userReq)
	if err != nil {
		return nil, fmt.Errorf("github user request: %w", err)
	}
	defer userResp.Body.Close()
	if userResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github user api status %d", userResp.StatusCode)
	}

	var ghUser struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := json.NewDecoder(io.LimitReader(userResp.Body, 1<<20)).Decode(&ghUser); err != nil {
		return nil, fmt.Errorf("decode github user: %w", err)
	}
	if ghUser.ID <= 0 {
		return nil, errors.New("github returned empty user id")
	}

	email := strings.TrimSpace(ghUser.Email)
	if email == "" {
		email = p.fetchPrimaryEmail(ctx, client, tok.AccessToken)
	}
	display := strings.TrimSpace(ghUser.Name)
	if display == "" {
		display = ghUser.Login
	}
	return &Profile{
		Provider:       ProviderGitHub,
		ProviderUserID: strconv.FormatInt(ghUser.ID, 10),
		Username:       ghUser.Login,
		DisplayName:    display,
		Email:          email,
		AvatarURL:      ghUser.AvatarURL,
	}, nil
}

func (p *GitHubProvider) fetchPrimaryEmail(ctx context.Context, client *http.Client, token string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(p.APIBaseURL, "/")+"/user/emails", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Agora-Forum")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&emails); err != nil {
		return ""
	}
	for _, e := range emails {
		if e.Primary && e.Verified {
			return strings.TrimSpace(e.Email)
		}
	}
	for _, e := range emails {
		if e.Verified {
			return strings.TrimSpace(e.Email)
		}
	}
	return ""
}

// ---------- QQ Connect OAuth2 Provider ----------

type QQProvider struct {
	ClientID     string
	ClientSecret string
	BaseURL      string
	HTTPClient   *http.Client
}

func NewQQProvider(clientID, clientSecret string) *QQProvider {
	return &QQProvider{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		BaseURL:      "https://graph.qq.com",
		HTTPClient:   defaultHTTPClient(),
	}
}

func (p *QQProvider) Name() string        { return ProviderQQ }
func (p *QQProvider) DisplayName() string { return "QQ 互联" }

func (p *QQProvider) AuthURL(state, redirectURI string) string {
	q := url.Values{
		"response_type": {"code"},
		"client_id":     {p.ClientID},
		"redirect_uri":  {redirectURI},
		"state":         {state},
		"scope":         {"get_user_info"},
	}
	return strings.TrimRight(p.BaseURL, "/") + "/oauth2.0/authorize?" + q.Encode()
}

func (p *QQProvider) ExchangeAndFetchProfile(ctx context.Context, code, redirectURI string) (*Profile, error) {
	client := p.HTTPClient
	if client == nil {
		client = defaultHTTPClient()
	}
	base := strings.TrimRight(p.BaseURL, "/")

	// 1. Exchange authorization code for access_token
	tq := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {p.ClientID},
		"client_secret": {p.ClientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"fmt":           {"json"},
	}
	tReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/oauth2.0/token?"+tq.Encode(), nil)
	if err != nil {
		return nil, err
	}
	tResp, err := client.Do(tReq)
	if err != nil {
		return nil, fmt.Errorf("qq token request: %w", err)
	}
	defer tResp.Body.Close()

	var tok struct {
		AccessToken string `json:"access_token"`
		ErrorDesc   string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(tResp.Body, 1<<20)).Decode(&tok); err != nil {
		return nil, fmt.Errorf("decode qq token: %w", err)
	}
	if tok.AccessToken == "" {
		return nil, fmt.Errorf("qq oauth failed: %s", tok.ErrorDesc)
	}

	// 2. Fetch OpenID / UnionID
	mq := url.Values{
		"access_token": {tok.AccessToken},
		"unionid":      {"1"},
		"fmt":          {"json"},
	}
	mReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/oauth2.0/me?"+mq.Encode(), nil)
	if err != nil {
		return nil, err
	}
	mResp, err := client.Do(mReq)
	if err != nil {
		return nil, fmt.Errorf("qq me request: %w", err)
	}
	defer mResp.Body.Close()

	var me struct {
		OpenID  string `json:"openid"`
		UnionID string `json:"unionid"`
	}
	if err := json.NewDecoder(io.LimitReader(mResp.Body, 1<<20)).Decode(&me); err != nil {
		return nil, fmt.Errorf("decode qq openid: %w", err)
	}
	if me.OpenID == "" {
		return nil, errors.New("qq returned empty openid")
	}

	// 3. Fetch Nickname & Avatar
	uq := url.Values{
		"access_token":       {tok.AccessToken},
		"oauth_consumer_key": {p.ClientID},
		"openid":             {me.OpenID},
	}
	uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/user/get_user_info?"+uq.Encode(), nil)
	if err != nil {
		return nil, err
	}
	uResp, err := client.Do(uReq)
	if err != nil {
		return nil, fmt.Errorf("qq userinfo request: %w", err)
	}
	defer uResp.Body.Close()

	var info struct {
		Ret        int    `json:"ret"`
		Nickname   string `json:"nickname"`
		FigureURL2 string `json:"figureurl_qq_2"`
		FigureURL1 string `json:"figureurl_qq_1"`
	}
	_ = json.NewDecoder(io.LimitReader(uResp.Body, 1<<20)).Decode(&info)

	stableID := me.UnionID
	if stableID == "" {
		stableID = me.OpenID
	}
	nick := strings.TrimSpace(info.Nickname)
	if nick == "" {
		nick = "QQ用户"
	}
	avatar := info.FigureURL2
	if avatar == "" {
		avatar = info.FigureURL1
	}
	return &Profile{
		Provider:       ProviderQQ,
		ProviderUserID: stableID,
		Username:       nick,
		DisplayName:    nick,
		AvatarURL:      avatar,
	}, nil
}

// ---------- WeChat Open Platform Website QR Login Provider ----------

type WeChatProvider struct {
	AppID       string
	AppSecret   string
	OpenBaseURL string
	APIBaseURL  string
	HTTPClient  *http.Client
}

func NewWeChatProvider(appID, appSecret string) *WeChatProvider {
	return &WeChatProvider{
		AppID:       appID,
		AppSecret:   appSecret,
		OpenBaseURL: "https://open.weixin.qq.com",
		APIBaseURL:  "https://api.weixin.qq.com",
		HTTPClient:  defaultHTTPClient(),
	}
}

func (p *WeChatProvider) Name() string        { return ProviderWeChat }
func (p *WeChatProvider) DisplayName() string { return "微信扫码" }

func (p *WeChatProvider) AuthURL(state, redirectURI string) string {
	q := url.Values{
		"appid":         {p.AppID},
		"redirect_uri":  {redirectURI},
		"response_type": {"code"},
		"scope":         {"snsapi_login"},
		"state":         {state},
	}
	return strings.TrimRight(p.OpenBaseURL, "/") + "/connect/qrconnect?" + q.Encode() + "#wechat_redirect"
}

func (p *WeChatProvider) ExchangeAndFetchProfile(ctx context.Context, code, _ string) (*Profile, error) {
	client := p.HTTPClient
	if client == nil {
		client = defaultHTTPClient()
	}
	api := strings.TrimRight(p.APIBaseURL, "/")

	tq := url.Values{
		"appid":      {p.AppID},
		"secret":     {p.AppSecret},
		"code":       {code},
		"grant_type": {"authorization_code"},
	}
	tReq, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"/sns/oauth2/access_token?"+tq.Encode(), nil)
	if err != nil {
		return nil, err
	}
	tResp, err := client.Do(tReq)
	if err != nil {
		return nil, fmt.Errorf("wechat token request: %w", err)
	}
	defer tResp.Body.Close()

	var tok struct {
		AccessToken string `json:"access_token"`
		OpenID      string `json:"openid"`
		UnionID     string `json:"unionid"`
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
	}
	if err := json.NewDecoder(io.LimitReader(tResp.Body, 1<<20)).Decode(&tok); err != nil {
		return nil, fmt.Errorf("decode wechat token: %w", err)
	}
	if tok.ErrCode != 0 || tok.AccessToken == "" || tok.OpenID == "" {
		return nil, fmt.Errorf("wechat oauth failed: %d %s", tok.ErrCode, tok.ErrMsg)
	}

	uq := url.Values{
		"access_token": {tok.AccessToken},
		"openid":       {tok.OpenID},
		"lang":         {"zh_CN"},
	}
	uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"/sns/userinfo?"+uq.Encode(), nil)
	if err != nil {
		return nil, err
	}
	uResp, err := client.Do(uReq)
	if err != nil {
		return nil, fmt.Errorf("wechat userinfo request: %w", err)
	}
	defer uResp.Body.Close()

	var info struct {
		Nickname   string `json:"nickname"`
		HeadImgURL string `json:"headimgurl"`
		UnionID    string `json:"unionid"`
	}
	_ = json.NewDecoder(io.LimitReader(uResp.Body, 1<<20)).Decode(&info)

	stableID := info.UnionID
	if stableID == "" {
		stableID = tok.UnionID
	}
	if stableID == "" {
		stableID = tok.OpenID
	}
	nick := strings.TrimSpace(info.Nickname)
	if nick == "" {
		nick = "微信用户"
	}
	return &Profile{
		Provider:       ProviderWeChat,
		ProviderUserID: stableID,
		Username:       nick,
		DisplayName:    nick,
		AvatarURL:      info.HeadImgURL,
	}, nil
}
