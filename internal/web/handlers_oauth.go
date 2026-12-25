package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/oauth"
	"github.com/LC-crypto-max/agora/internal/store"
)

const oauthStateCookieName = "agora_oauth_state"

var nonUsernameRe = regexp.MustCompile(`[^a-z0-9_-]+`)

type oauthAccountBinding struct {
	Status oauth.ProviderStatus
	Linked *model.UserIdentity
}

func (s *Server) oauthCallbackURL(r *http.Request, providerName string) string {
	base := s.opts.PublicOrigin
	if base == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	return strings.TrimRight(base, "/") + "/auth/oauth/" + providerName + "/callback"
}

func (s *Server) handleOAuthStart(w http.ResponseWriter, r *http.Request) {
	providerName := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	intent := "login"
	fallbackTarget := "/login"
	if r.URL.Query().Get("intent") == "bind" && s.currentUser(r) != nil {
		intent = "bind"
		fallbackTarget = "/account"
	}

	prov, ok := s.oauth.Get(providerName)
	if !ok {
		s.redirectWithFlash(w, r, fallbackTarget, "err", fmt.Sprintf("尚未配置 %s 登录凭据，请先在环境变量中配置对应 ClientID/Secret", strings.ToUpper(providerName)))
		return
	}

	var stateBytes [24]byte
	if _, err := rand.Read(stateBytes[:]); err != nil {
		http.Error(w, "生成授权状态失败", http.StatusInternalServerError)
		return
	}
	state := hex.EncodeToString(stateBytes[:])
	nextURL := safeNextURL(r.URL.Query().Get("next"))
	if intent == "bind" {
		nextURL = "/account"
	}

	payload := state + "|" + providerName + "|" + intent + "|" + url.QueryEscape(nextURL)
	encoded := base64.RawURLEncoding.EncodeToString([]byte(payload))
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    encoded,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.isSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   600,
	})

	redirectURI := s.oauthCallbackURL(r, providerName)
	http.Redirect(w, r, prov.AuthURL(state, redirectURI), http.StatusFound)
}

func (s *Server) handleOAuthCallback(w http.ResponseWriter, r *http.Request) {
	providerName := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	cookie, err := r.Cookie(oauthStateCookieName)
	// Always clear one-shot state cookie immediately.
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   s.isSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	if err != nil || cookie.Value == "" {
		s.redirectWithFlash(w, r, "/login", "err", "第三方登录状态已过期，请重新发起登录")
		return
	}
	rawBytes, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		s.redirectWithFlash(w, r, "/login", "err", "第三方登录状态无效")
		return
	}
	parts := strings.SplitN(string(rawBytes), "|", 4)
	if len(parts) != 4 {
		s.redirectWithFlash(w, r, "/login", "err", "第三方登录状态损坏")
		return
	}
	wantState, wantProv, intent, nextEsc := parts[0], parts[1], parts[2], parts[3]
	nextURL, _ := url.QueryUnescape(nextEsc)
	nextURL = safeNextURL(nextURL)
	fallback := "/login"
	if intent == "bind" {
		fallback = "/account"
	}

	gotState := strings.TrimSpace(r.URL.Query().Get("state"))
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if wantProv != providerName || subtle.ConstantTimeCompare([]byte(wantState), []byte(gotState)) != 1 || code == "" {
		s.redirectWithFlash(w, r, fallback, "err", "第三方登录安全校验失败（state 不匹配或用户取消授权）")
		return
	}

	prov, ok := s.oauth.Get(providerName)
	if !ok {
		s.redirectWithFlash(w, r, fallback, "err", "该第三方登录方式未启用")
		return
	}

	profile, err := prov.ExchangeAndFetchProfile(r.Context(), code, s.oauthCallbackURL(r, providerName))
	if err != nil {
		s.logger().Warn("oauth profile exchange failed", "provider", providerName, "error", err)
		s.redirectWithFlash(w, r, fallback, "err", fmt.Sprintf("%s 授权校验失败，请重试", prov.DisplayName()))
		return
	}

	// Flow 1: Bind external provider to currently authenticated Agora account.
	if intent == "bind" {
		cu := s.currentUser(r)
		if cu == nil {
			s.redirectWithFlash(w, r, "/login", "err", "请先登录后再绑定第三方账号")
			return
		}
		err := s.store.UpsertUserIdentity(r.Context(), &model.UserIdentity{
			UserID:           cu.ID,
			Provider:         providerName,
			ProviderUserID:   profile.ProviderUserID,
			ProviderUsername: profile.Username,
			ProviderEmail:    profile.Email,
			AvatarURL:        profile.AvatarURL,
		})
		if err != nil {
			if errors.Is(err, store.ErrConflict) {
				s.redirectWithFlash(w, r, "/account", "err", fmt.Sprintf("该 %s 账号已被其他 Agora 用户绑定", prov.DisplayName()))
				return
			}
			s.redirectWithFlash(w, r, "/account", "err", "绑定第三方账号失败")
			return
		}
		s.emit(r.Context(), "user.oauth_bound", cu.Username, "绑定了 "+prov.DisplayName()+" 账号", nil)
		s.redirectWithFlash(w, r, "/account", "ok", fmt.Sprintf("已成功绑定 %s（%s）", prov.DisplayName(), profile.DisplayName))
		return
	}

	// Flow 2: Sign in existing linked user.
	user, err := s.store.GetUserByIdentity(r.Context(), providerName, profile.ProviderUserID)
	if err == nil && user != nil {
		if user.IsBanned {
			s.redirectWithFlash(w, r, "/login", "err", "该账号已被停用，请联系管理员")
			return
		}
		if err := s.startSession(w, r, user); err != nil {
			s.redirectWithFlash(w, r, "/login", "err", "创建会话失败")
			return
		}
		s.emit(r.Context(), "user.login", user.Username, user.DisplayName+" 通过 "+prov.DisplayName()+" 登录", nil)
		s.redirectWithFlash(w, r, nextURL, "ok", fmt.Sprintf("欢迎回来，%s（%s 登录）", user.DisplayName, prov.DisplayName()))
		return
	}

	// Flow 3: Auto-register new Agora account via OAuth (respecting RegistrationClosed).
	if s.opts.RegistrationClosed {
		s.redirectWithFlash(w, r, "/login", "err", "本站暂未开放新账号注册；如已有账号，请先登录后在个人中心绑定第三方登录")
		return
	}

	newUser, err := s.createOAuthUser(r, profile)
	if err != nil {
		s.logger().Error("create oauth user failed", "provider", providerName, "error", err)
		s.redirectWithFlash(w, r, "/login", "err", "通过第三方账号创建新用户失败，请稍后重试")
		return
	}
	if err := s.startSession(w, r, newUser); err != nil {
		s.redirectWithFlash(w, r, "/login", "err", "账号已创建，但登录会话初始化失败")
		return
	}
	s.emit(r.Context(), "user.registered", newUser.Username, "通过 "+prov.DisplayName()+" 注册加入社区", map[string]string{"provider": providerName})
	s.redirectWithFlash(w, r, nextURL, "ok", fmt.Sprintf("欢迎加入 Agora，%s！（已自动关联 %s）", newUser.DisplayName, prov.DisplayName()))
}

func (s *Server) handleOAuthUnbind(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	providerName := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if err := s.store.DeleteUserIdentity(r.Context(), u.ID, providerName); err != nil {
		s.redirectWithFlash(w, r, "/account", "err", "解绑失败，可能尚未绑定该平台")
		return
	}
	s.emit(r.Context(), "user.oauth_unbound", u.Username, "解绑了 "+providerName+" 账号", nil)
	s.redirectWithFlash(w, r, "/account", "ok", "已解除第三方账号绑定")
}

func (s *Server) createOAuthUser(r *http.Request, profile *oauth.Profile) (*model.User, error) {
	var randPwd [24]byte
	_, _ = rand.Read(randPwd[:])
	hash, err := auth.HashPassword(hex.EncodeToString(randPwd[:]))
	if err != nil {
		return nil, err
	}

	baseUsername := buildOAuthUsername(profile.Provider, profile.Username, profile.ProviderUserID)
	email := strings.ToLower(strings.TrimSpace(profile.Email))
	sum := sha256.Sum256([]byte(profile.Provider + ":" + profile.ProviderUserID))
	shortHash := hex.EncodeToString(sum[:])[:10]
	if email == "" || auth.ValidateEmail(email) != nil {
		email = fmt.Sprintf("%s_%s@oauth.agora.local", profile.Provider, shortHash)
	}
	display := strings.TrimSpace(profile.DisplayName)
	if len([]rune(display)) < 2 {
		display = baseUsername
	}
	if len([]rune(display)) > 40 {
		display = string([]rune(display)[:40])
	}

	var created *model.User
	for attempt := 0; attempt < 5; attempt++ {
		uname := baseUsername
		eml := email
		if attempt > 0 {
			var suffix [3]byte
			_, _ = rand.Read(suffix[:])
			tag := hex.EncodeToString(suffix[:])
			maxBase := 24
			if len(uname) > maxBase {
				uname = uname[:maxBase]
			}
			uname = uname + "_" + tag
			eml = fmt.Sprintf("%s_%s_%s@oauth.agora.local", profile.Provider, shortHash, tag)
		}
		candidate := &model.User{
			Username:     uname,
			Email:        eml,
			DisplayName:  display,
			Role:         model.RoleMember,
			PasswordHash: hash,
		}
		if err := s.store.CreateUser(r.Context(), candidate); err != nil {
			if errors.Is(err, store.ErrConflict) {
				continue
			}
			return nil, err
		}
		created = candidate
		break
	}
	if created == nil {
		return nil, store.ErrConflict
	}

	if err := s.store.UpsertUserIdentity(r.Context(), &model.UserIdentity{
		UserID:           created.ID,
		Provider:         profile.Provider,
		ProviderUserID:   profile.ProviderUserID,
		ProviderUsername: profile.Username,
		ProviderEmail:    profile.Email,
		AvatarURL:        profile.AvatarURL,
	}); err != nil {
		return nil, err
	}
	return created, nil
}

func buildOAuthUsername(provider, rawName, providerUID string) string {
	prefix := map[string]string{
		oauth.ProviderGitHub: "gh",
		oauth.ProviderQQ:     "qq",
		oauth.ProviderWeChat: "wx",
	}[provider]
	if prefix == "" {
		prefix = "oa"
	}
	cleaned := nonUsernameRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(rawName)), "")
	cleaned = strings.Trim(cleaned, "_-")
	if len(cleaned) < 2 {
		sum := sha256.Sum256([]byte(provider + ":" + providerUID))
		cleaned = hex.EncodeToString(sum[:])[:8]
	}
	res := prefix + "_" + cleaned
	if len(res) > 28 {
		res = res[:28]
	}
	return res
}

func (s *Server) safeUserIdentities(r *http.Request, userID int64) (list []model.UserIdentity) {
	defer func() {
		if recover() != nil {
			list = nil
		}
	}()
	ids, err := s.store.ListUserIdentities(r.Context(), userID)
	if err != nil {
		return nil
	}
	return ids
}

func (s *Server) buildOAuthBindings(r *http.Request, userID int64) []oauthAccountBinding {
	linked := s.safeUserIdentities(r, userID)
	byProv := make(map[string]*model.UserIdentity, len(linked))
	for i := range linked {
		byProv[linked[i].Provider] = &linked[i]
	}
	statuses := s.oauth.StatusList()
	out := make([]oauthAccountBinding, 0, len(statuses))
	for _, st := range statuses {
		out = append(out, oauthAccountBinding{
			Status: st,
			Linked: byProv[st.Name],
		})
	}
	return out
}
