package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/mailer"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/oauth"
	"github.com/LC-crypto-max/agora/internal/store"
)

type loginViewData struct {
	Login          string
	Next           string
	OAuthProviders []oauth.ProviderStatus
}

type registerViewData struct {
	Username           string
	Email              string
	EmailCode          string
	DisplayName        string
	Next               string
	SMTPConfigured     bool
	RequireEmailVerify bool
	OAuthProviders     []oauth.ProviderStatus
}

type accountViewData struct {
	User           *model.User
	SMTPConfigured bool
	Badges         []model.Badge
	OAuthBindings  []oauthAccountBinding
	Posts          []model.Post
	Comments       []model.Comment
	Bookmarks      []model.Post
	Notifications  []model.Notification
	AllUsers       []model.User
	ModerationLogs []model.ModerationLog
	OpenReports    []model.Report
	BlockedWords   []model.BlockedWord
}

type profileViewData struct {
	Profile  *model.User
	Badges   []model.Badge
	Posts    []model.Post
	Comments []model.Comment
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if s.currentUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, r, "login.html", http.StatusOK, PageData{
		Title: "登录 · Agora",
		Nav:   "login",
		Data:  loginViewData{Next: safeNextURL(r.URL.Query().Get("next")), OAuthProviders: s.oauth.StatusList()},
	})
}

func (s *Server) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无效的表单提交", http.StatusBadRequest)
		return
	}
	login := strings.TrimSpace(r.FormValue("login"))
	password := r.FormValue("password")
	nextURL := safeNextURL(r.FormValue("next"))

	renderErr := func(msg string) {
		s.render(w, r, "login.html", http.StatusUnauthorized, PageData{
			Title: "登录 · Agora",
			Nav:   "login",
			Error: msg,
			Data:  loginViewData{Login: login, Next: nextURL, OAuthProviders: s.oauth.StatusList()},
		})
	}

	if login == "" || password == "" {
		renderErr("请输入用户名/邮箱和密码。")
		return
	}
	if locked, wait := s.loginGuard.Check(login); locked {
		mins := int(wait.Minutes()) + 1
		s.render(w, r, "login.html", http.StatusTooManyRequests, PageData{
			Title: "登录 · Agora",
			Nav:   "login",
			Error: fmt.Sprintf("该账号连续输错密码次数过多，已临时保护锁定，请约 %d 分钟后再试。", mins),
			Data:  loginViewData{Login: login, Next: nextURL, OAuthProviders: s.oauth.StatusList()},
		})
		return
	}

	user, err := s.store.GetUserByLogin(r.Context(), login)
	if err != nil {
		auth.VerifyDummyPassword(password)
		s.loginGuard.RecordFailure(login)
		renderErr("账号或密码不正确。")
		return
	}
	if !auth.VerifyPassword(user.PasswordHash, password) {
		s.loginGuard.RecordFailure(login)
		if !strings.EqualFold(login, user.Username) {
			s.loginGuard.RecordFailure(user.Username)
		}
		renderErr("账号或密码不正确。")
		return
	}
	if user.IsBanned {
		renderErr("该账号已被停用，请联系管理员。")
		return
	}
	s.loginGuard.Reset(login, user.Username, user.Email)

	if err := s.startSession(w, r, user); err != nil {
		http.Error(w, "创建登录会话失败", http.StatusInternalServerError)
		return
	}

	s.emit(r.Context(), "user.login", user.Username, user.DisplayName+" 登录了论坛", nil)
	http.Redirect(w, r, nextURL, http.StatusSeeOther)
}

func (s *Server) handleRegisterPage(w http.ResponseWriter, r *http.Request) {
	if s.currentUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, r, "register.html", http.StatusOK, PageData{
		Title: "注册账号 · Agora",
		Nav:   "register",
		Data: registerViewData{
			Next:               safeNextURL(r.URL.Query().Get("next")),
			SMTPConfigured:     s.mailer.Configured(),
			RequireEmailVerify: s.mailer.RequireOnRegister(),
			OAuthProviders:     s.oauth.StatusList(),
		},
	})
}

func (s *Server) handleRegisterSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无效的表单提交", http.StatusBadRequest)
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	email := strings.TrimSpace(r.FormValue("email"))
	emailCode := strings.TrimSpace(r.FormValue("email_code"))
	displayName := strings.TrimSpace(r.FormValue("display_name"))
	password := r.FormValue("password")
	confirm := r.FormValue("confirm_password")
	nextURL := safeNextURL(r.FormValue("next"))

	if displayName == "" {
		displayName = username
	}

	renderErr := func(status int, msg string) {
		s.render(w, r, "register.html", status, PageData{
			Title: "注册账号 · Agora",
			Nav:   "register",
			Error: msg,
			Data: registerViewData{
				Username:           username,
				Email:              email,
				EmailCode:          emailCode,
				DisplayName:        displayName,
				Next:               nextURL,
				SMTPConfigured:     s.mailer.Configured(),
				RequireEmailVerify: s.mailer.RequireOnRegister(),
				OAuthProviders:     s.oauth.StatusList(),
			},
		})
	}

	if err := auth.ValidateUsername(username); err != nil {
		renderErr(http.StatusBadRequest, err.Error())
		return
	}
	if err := auth.ValidateEmail(email); err != nil {
		renderErr(http.StatusBadRequest, err.Error())
		return
	}
	if err := auth.ValidateDisplayName(displayName); err != nil {
		renderErr(http.StatusBadRequest, err.Error())
		return
	}
	if s.filter != nil {
		if dRes := s.filter.SanitizePublicText(displayName); dRes.Blocked {
			renderErr(http.StatusBadRequest, "昵称包含受限词语，请更换后再试。")
			return
		} else {
			displayName = dRes.CleanText
		}
	}
	if err := auth.ValidatePassword(password); err != nil {
		renderErr(http.StatusBadRequest, err.Error())
		return
	}
	if password != confirm {
		renderErr(http.StatusBadRequest, "两次输入的密码不一致。")
		return
	}

	emailVerified := false
	if s.mailer.RequireOnRegister() || emailCode != "" {
		if len(emailCode) != 6 {
			renderErr(http.StatusBadRequest, "请先获取并填写 6 位邮箱验证码。")
			return
		}
		if err := s.store.VerifyAndConsumeEmailCode(r.Context(), email, mailer.PurposeRegister, mailer.HashCode(emailCode), mailer.MaxVerifyErrors); err != nil {
			renderErr(http.StatusBadRequest, err.Error())
			return
		}
		emailVerified = true
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		renderErr(http.StatusBadRequest, err.Error())
		return
	}

	user := &model.User{
		Username:     username,
		Email:        email,
		DisplayName:  displayName,
		Role:         model.RoleMember,
		PasswordHash: hash,
	}
	if err := s.store.CreateUser(r.Context(), user); err != nil {
		if errors.Is(err, store.ErrConflict) {
			renderErr(http.StatusConflict, "用户名或邮箱已被注册，请换一个试试。")
			return
		}
		http.Error(w, "注册失败，请稍后重试", http.StatusInternalServerError)
		return
	}
	if emailVerified {
		_ = s.store.UpdateUserEmailVerified(r.Context(), user.ID, user.Email)
		user.EmailVerified = true
	}

	if err := s.startSession(w, r, user); err != nil {
		http.Error(w, "账号已创建，但自动登录失败，请手动登录", http.StatusInternalServerError)
		return
	}

	s.emit(r.Context(), "user.registered", user.Username, "新成员 "+user.DisplayName+" 加入社区", map[string]string{"role": user.Role})
	http.Redirect(w, r, nextURL, http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" {
		if err := s.store.DeleteSession(r.Context(), auth.HashToken(cookie.Value)); err != nil {
			http.Error(w, "退出失败，请重试", http.StatusInternalServerError)
			return
		}
	}
	if u != nil && u.ID > 0 && s.broker != nil {
		s.broker.MarkUserOffline(u.ID)
	}
	auth.ClearSessionCookie(w, s.isSecure(r))
	s.redirectWithFlash(w, r, "/", "ok", "已安全退出登录")
}

func (s *Server) handleAccountPage(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	fullUser, err := s.store.GetUserByID(r.Context(), u.ID)
	if err != nil {
		http.Error(w, "加载账号信息失败", http.StatusInternalServerError)
		return
	}
	posts, _ := s.store.ListPostsByAuthor(r.Context(), u.ID, 20)
	comments, _ := s.store.ListCommentsByAuthor(r.Context(), u.ID, 20)
	bookmarks, _, _ := s.store.ListPosts(r.Context(), model.PostFilter{
		BookmarkedOnly: true,
		ViewerID:       u.ID,
		Sort:           "latest",
		Limit:          20,
	})
	notifications, _ := s.store.ListNotifications(r.Context(), u.ID, 20)

	var allUsers []model.User
	var modLogs []model.ModerationLog
	var openReports []model.Report
	var blockedWords []model.BlockedWord
	if fullUser.IsAdmin() {
		allUsers, _ = s.store.ListUsers(r.Context(), 100)
		modLogs, _ = s.store.ListModerationLogs(r.Context(), 25)
		openReports, _ = s.store.ListOpenReports(r.Context(), 30)
		blockedWords = s.safeBlockedWords(r.Context())
	}

	s.render(w, r, "account.html", http.StatusOK, PageData{
		Title: "账号管理 · Agora",
		Nav:   "account",
		Data: accountViewData{
			User:           fullUser,
			SMTPConfigured: s.mailer.Configured(),
			Badges:         s.safeUserBadges(r.Context(), fullUser.ID),
			OAuthBindings:  s.buildOAuthBindings(r, fullUser.ID),
			Posts:          posts,
			Comments:       comments,
			Bookmarks:      bookmarks,
			Notifications:  notifications,
			AllUsers:       allUsers,
			ModerationLogs: modLogs,
			OpenReports:    openReports,
			BlockedWords:   blockedWords,
		},
	})
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无效的表单提交", http.StatusBadRequest)
		return
	}
	displayName := strings.TrimSpace(r.FormValue("display_name"))
	bio := strings.TrimSpace(r.FormValue("bio"))
	if err := auth.ValidateDisplayName(displayName); err != nil {
		s.redirectWithFlash(w, r, "/account", "err", err.Error())
		return
	}
	if len([]rune(bio)) > 300 {
		s.redirectWithFlash(w, r, "/account", "err", "个人简介不能超过 300 字")
		return
	}
	if s.filter != nil {
		nRes := s.filter.SanitizePublicText(displayName)
		bRes := s.filter.SanitizePublicText(bio)
		if nRes.Blocked || bRes.Blocked {
			s.redirectWithFlash(w, r, "/account", "err", "昵称或简介包含社区禁止词汇，请修改后再保存")
			return
		}
		displayName, bio = nRes.CleanText, bRes.CleanText
	}
	if err := s.store.UpdateUserProfile(r.Context(), u.ID, displayName, bio); err != nil {
		s.redirectWithFlash(w, r, "/account", "err", "保存资料失败")
		return
	}
	s.redirectWithFlash(w, r, "/account", "ok", "个人资料已更新")
}

func (s *Server) handleUpdatePassword(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无效的表单提交", http.StatusBadRequest)
		return
	}
	currentPwd := r.FormValue("current_password")
	newPwd := r.FormValue("new_password")
	confirmPwd := r.FormValue("confirm_password")

	if !auth.VerifyPassword(u.PasswordHash, currentPwd) {
		s.redirectWithFlash(w, r, "/account", "err", "当前密码不正确")
		return
	}
	if err := auth.ValidatePassword(newPwd); err != nil {
		s.redirectWithFlash(w, r, "/account", "err", err.Error())
		return
	}
	if newPwd != confirmPwd {
		s.redirectWithFlash(w, r, "/account", "err", "两次输入的新密码不一致")
		return
	}
	hash, err := auth.HashPassword(newPwd)
	if err != nil {
		s.redirectWithFlash(w, r, "/account", "err", "密码更新失败")
		return
	}
	if err := s.store.UpdateUserPassword(r.Context(), u.ID, hash); err != nil {
		s.redirectWithFlash(w, r, "/account", "err", "密码更新失败")
		return
	}
	// The password update invalidates old sessions in the same transaction.
	if err := s.startSession(w, r, u); err != nil {
		auth.ClearSessionCookie(w, s.isSecure(r))
		s.redirectWithFlash(w, r, "/login", "ok", "密码已更新，请重新登录")
		return
	}
	s.redirectWithFlash(w, r, "/account", "ok", "密码已更新，其余设备的登录会话已自动下线")
}

func (s *Server) handleLogoutAll(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if err := s.store.DeleteUserSessions(r.Context(), u.ID); err != nil {
		http.Error(w, "下线失败，请重试", http.StatusInternalServerError)
		return
	}
	auth.ClearSessionCookie(w, s.isSecure(r))
	s.redirectWithFlash(w, r, "/login", "ok", "已下线所有设备会话，请重新登录")
}

func (s *Server) handleUpdateUserRole(w http.ResponseWriter, r *http.Request) {
	actor := s.currentUser(r)
	if !actor.IsAdmin() {
		http.Error(w, "仅管理员可调整成员角色", http.StatusForbidden)
		return
	}
	targetID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "无效的用户 ID", http.StatusBadRequest)
		return
	}
	if targetID == actor.ID {
		s.redirectWithFlash(w, r, "/account", "err", "不能修改自己的管理员角色")
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无效的请求", http.StatusBadRequest)
		return
	}
	role := r.FormValue("role")
	if role != model.RoleAdmin && role != model.RoleMember {
		s.redirectWithFlash(w, r, "/account", "err", "不支持的角色值")
		return
	}
	if err := s.store.UpdateUserRole(r.Context(), targetID, role); err != nil {
		s.redirectWithFlash(w, r, "/account", "err", "更新角色失败")
		return
	}
	s.recordModeration(r.Context(), actor.ID, "user.role", "user", targetID, "角色设为 "+role)
	s.emit(r.Context(), "moderation.user_role", actor.Username, fmt.Sprintf("调整用户 #%d 角色为 %s", targetID, role), nil)
	s.redirectWithFlash(w, r, "/account", "ok", "成员角色已更新")
}

func (s *Server) handleToggleUserBan(w http.ResponseWriter, r *http.Request) {
	actor := s.currentUser(r)
	if !actor.IsAdmin() {
		http.Error(w, "仅管理员可执行账号停用/恢复操作", http.StatusForbidden)
		return
	}
	targetID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "无效的用户 ID", http.StatusBadRequest)
		return
	}
	if targetID == actor.ID {
		s.redirectWithFlash(w, r, "/account", "err", "不能停用自己的账号")
		return
	}
	target, err := s.store.GetUserByID(r.Context(), targetID)
	if err != nil {
		s.redirectWithFlash(w, r, "/account", "err", "目标用户不存在")
		return
	}
	if target.IsAdmin() {
		s.redirectWithFlash(w, r, "/account", "err", "请先取消管理员角色后再停用该账号")
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无效的请求", http.StatusBadRequest)
		return
	}
	ban := r.FormValue("banned") == "1"
	reason := strings.TrimSpace(r.FormValue("reason"))
	if len([]rune(reason)) > 200 {
		reason = string([]rune(reason)[:200])
	}
	if err := s.store.SetUserBanned(r.Context(), targetID, ban, reason); err != nil {
		s.redirectWithFlash(w, r, "/account", "err", "更新账号状态失败")
		return
	}
	if ban {
		s.recordModeration(r.Context(), actor.ID, "user.ban", "user", targetID, "@"+target.Username+" "+reason)
		s.emit(r.Context(), "moderation.user_ban", actor.Username, "停用了账号 @"+target.Username, nil)
		s.redirectWithFlash(w, r, "/account", "ok", "已停用账号 @"+target.Username+" 并撤销其所有会话")
		return
	}
	s.recordModeration(r.Context(), actor.ID, "user.unban", "user", targetID, "@"+target.Username)
	s.emit(r.Context(), "moderation.user_unban", actor.Username, "恢复了账号 @"+target.Username, nil)
	s.redirectWithFlash(w, r, "/account", "ok", "已恢复账号 @"+target.Username)
}

func (s *Server) handleUserProfile(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	profile, err := s.store.GetUserByUsername(r.Context(), username)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "读取用户主页失败", http.StatusInternalServerError)
		return
	}
	var viewerID int64
	if u := s.currentUser(r); u != nil {
		viewerID = u.ID
	}
	followers, following, followedByViewer, _ := s.store.GetFollowStats(r.Context(), profile.ID, viewerID)
	profile.FollowerCount = followers
	profile.FollowingCount = following
	profile.FollowedByViewer = followedByViewer
	posts, _ := s.store.ListPostsByAuthor(r.Context(), profile.ID, 20)
	comments, _ := s.store.ListCommentsByAuthor(r.Context(), profile.ID, 20)
	s.render(w, r, "profile.html", http.StatusOK, PageData{
		Title: profile.DisplayName + " (@" + profile.Username + ") · Agora",
		Data: profileViewData{
			Profile:  profile,
			Badges:   s.safeUserBadges(r.Context(), profile.ID),
			Posts:    posts,
			Comments: comments,
		},
	})
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, user *model.User) error {
	rawToken, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		return err
	}
	expiresAt := time.Now().Add(auth.SessionTTL)
	err = s.store.CreateSession(r.Context(), &model.Session{
		TokenHash: tokenHash,
		UserID:    user.ID,
		UserAgent: r.UserAgent(),
		IPAddress: r.RemoteAddr,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return err
	}
	auth.SetSessionCookie(w, s.isSecure(r), rawToken, expiresAt)
	return nil
}
