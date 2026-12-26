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
	"unicode/utf8"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/mailer"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/moderation"
	"github.com/LC-crypto-max/agora/internal/store"
)

type forgotPasswordViewData struct {
	Email          string
	SMTPConfigured bool
}

// reloadBlockedWords refreshes the in-memory moderation filter from PostgreSQL.
func (s *Server) reloadBlockedWords(ctx context.Context) {
	if s.store == nil || s.filter == nil {
		return
	}
	defer func() { _ = recover() }()
	words, err := s.store.ListBlockedWords(ctx)
	if err != nil {
		return
	}
	rules := make([]moderation.Rule, 0, len(words))
	for _, bw := range words {
		rules = append(rules, moderation.Rule{
			Word:     bw.Word,
			Category: bw.Category,
			Action:   bw.Action,
		})
	}
	s.filter.SetCustomRules(rules)
}

func (s *Server) safeBlockedWords(ctx context.Context) (words []model.BlockedWord) {
	defer func() {
		if recover() != nil {
			words = nil
		}
	}()
	w, err := s.store.ListBlockedWords(ctx)
	if err != nil {
		return nil
	}
	return w
}

// handleAPISendEmailCode generates a 6-digit verification code and dispatches it via SMTP (or dev fallback).
func (s *Server) handleAPISendEmailCode(w http.ResponseWriter, r *http.Request) {
	var email, purpose string
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var p struct {
			Email   string `json:"email"`
			Purpose string `json:"purpose"`
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 JSON 请求"})
			return
		}
		email = strings.TrimSpace(p.Email)
		purpose = strings.TrimSpace(p.Purpose)
	} else {
		email = strings.TrimSpace(r.FormValue("email"))
		purpose = strings.TrimSpace(r.FormValue("purpose"))
	}

	if err := auth.ValidateEmail(email); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	switch purpose {
	case mailer.PurposeRegister:
		if s.opts.RegistrationClosed {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "本站暂未开放注册"})
			return
		}
		if existing, err := s.store.GetUserByLogin(r.Context(), email); err == nil && existing != nil {
			s.writeJSON(w, http.StatusConflict, map[string]string{"error": "该邮箱已被注册，请直接登录或找回密码"})
			return
		}
	case mailer.PurposeBindEmail:
		u := s.currentUser(r)
		if u == nil {
			s.writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录后再绑定邮箱"})
			return
		}
		if existing, err := s.store.GetUserByLogin(r.Context(), email); err == nil && existing != nil && existing.ID != u.ID {
			s.writeJSON(w, http.StatusConflict, map[string]string{"error": "该邮箱已被其他账号占用"})
			return
		}
	case mailer.PurposeResetPassword:
		// Do not reveal whether the email exists to prevent enumeration; only send if found.
	default:
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "不支持的验证码用途"})
		return
	}

	// Enforce 60-second resend cooldown per (email, purpose).
	if lastAt, err := s.store.LatestEmailVerificationCodeTime(r.Context(), email, purpose); err == nil && !lastAt.IsZero() {
		if wait := mailer.ResendCooldown - time.Since(lastAt); wait > 0 {
			sec := int(wait.Seconds()) + 1
			s.writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":            fmt.Sprintf("发送过于频繁，请 %d 秒后再试", sec),
				"cooldown_seconds": sec,
			})
			return
		}
	}

	// For password reset on non-existent email, return a uniform success response without storing or sending.
	var userIDPtr *int64
	if purpose == mailer.PurposeBindEmail {
		if u := s.currentUser(r); u != nil {
			uid := u.ID
			userIDPtr = &uid
		}
	} else if purpose == mailer.PurposeResetPassword {
		u, err := s.store.GetUserByLogin(r.Context(), email)
		if err != nil || u == nil {
			s.writeJSON(w, http.StatusOK, map[string]any{
				"sent":             true,
				"smtp_configured":  s.mailer.Configured(),
				"cooldown_seconds": int(mailer.ResendCooldown.Seconds()),
				"message":          "如果该邮箱已注册，验证码已发送（10 分钟内有效）",
			})
			return
		}
		uid := u.ID
		userIDPtr = &uid
	}

	rawCode, codeHash, err := mailer.GenerateCode()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "生成验证码失败"})
		return
	}
	rec := &model.EmailVerificationCode{
		Email:     strings.ToLower(email),
		Purpose:   purpose,
		UserID:    userIDPtr,
		CodeHash:  codeHash,
		ExpiresAt: time.Now().Add(mailer.CodeTTL),
	}
	if err := s.store.CreateEmailVerificationCode(r.Context(), rec); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存验证码失败"})
		return
	}

	sentSMTP, err := s.mailer.SendVerificationCode(r.Context(), email, rawCode, purpose)
	if err != nil {
		s.logger().Error("send email verification code failed", "purpose", purpose, "error", err)
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "邮件服务器发送失败，请检查 SMTP 配置后重试"})
		return
	}

	resp := map[string]any{
		"sent":             true,
		"smtp_configured":  sentSMTP,
		"cooldown_seconds": int(mailer.ResendCooldown.Seconds()),
		"message":          "验证码已发送至邮箱，10 分钟内有效",
	}
	// In local/dev mode when no SMTP server is connected yet, return a dev preview code
	// so the full binding/registration/reset workflow can be verified immediately.
	// Never expose raw codes in production (PublicOrigin != "").
	if !sentSMTP {
		if s.opts.PublicOrigin == "" {
			resp["dev_code"] = rawCode
			resp["message"] = fmt.Sprintf("未配置 SMTP 服务器（本地调试模式），测试验证码：%s（10 分钟内有效）", rawCode)
		} else {
			resp["message"] = "当前站点尚未配置 SMTP 邮件服务器，请联系管理员在环境变量中配置 AGORA_SMTP_HOST"
		}
	}
	s.writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleBindEmail(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	email := strings.TrimSpace(r.FormValue("email"))
	code := strings.TrimSpace(r.FormValue("code"))

	if err := auth.ValidateEmail(email); err != nil {
		s.redirectWithFlash(w, r, "/account#email-binding", "err", err.Error())
		return
	}
	if len(code) != 6 {
		s.redirectWithFlash(w, r, "/account#email-binding", "err", "请输入 6 位邮箱验证码")
		return
	}
	if err := s.store.VerifyAndConsumeEmailCode(r.Context(), email, mailer.PurposeBindEmail, mailer.HashCode(code), mailer.MaxVerifyErrors); err != nil {
		s.redirectWithFlash(w, r, "/account#email-binding", "err", err.Error())
		return
	}
	if err := s.store.UpdateUserEmailVerified(r.Context(), u.ID, email); err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.redirectWithFlash(w, r, "/account#email-binding", "err", "该邮箱已被其他账号使用")
			return
		}
		s.redirectWithFlash(w, r, "/account#email-binding", "err", "邮箱绑定失败，请重试")
		return
	}
	s.emit(r.Context(), "user.email_verified", u.Username, "完成了邮箱验证绑定", nil)
	s.redirectWithFlash(w, r, "/account#email-binding", "ok", "邮箱已验证并成功绑定")
}

func (s *Server) handleForgotPasswordPage(w http.ResponseWriter, r *http.Request) {
	if s.currentUser(r) != nil {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	s.render(w, r, "forgot_password.html", http.StatusOK, PageData{
		Title: "找回密码 · Agora",
		Nav:   "login",
		Data: forgotPasswordViewData{
			SMTPConfigured: s.mailer.Configured(),
		},
	})
}

func (s *Server) handleForgotPasswordSubmit(w http.ResponseWriter, r *http.Request) {
	email := strings.TrimSpace(r.FormValue("email"))
	code := strings.TrimSpace(r.FormValue("code"))
	newPwd := r.FormValue("new_password")
	confirmPwd := r.FormValue("confirm_password")

	renderErr := func(status int, msg string) {
		s.render(w, r, "forgot_password.html", status, PageData{
			Title: "找回密码 · Agora",
			Nav:   "login",
			Error: msg,
			Data: forgotPasswordViewData{
				Email:          email,
				SMTPConfigured: s.mailer.Configured(),
			},
		})
	}

	if err := auth.ValidateEmail(email); err != nil {
		renderErr(http.StatusBadRequest, err.Error())
		return
	}
	if len(code) != 6 {
		renderErr(http.StatusBadRequest, "请输入 6 位邮箱验证码。")
		return
	}
	if err := auth.ValidatePassword(newPwd); err != nil {
		renderErr(http.StatusBadRequest, err.Error())
		return
	}
	if newPwd != confirmPwd {
		renderErr(http.StatusBadRequest, "两次输入的新密码不一致。")
		return
	}
	if err := s.store.VerifyAndConsumeEmailCode(r.Context(), email, mailer.PurposeResetPassword, mailer.HashCode(code), mailer.MaxVerifyErrors); err != nil {
		renderErr(http.StatusBadRequest, err.Error())
		return
	}

	user, err := s.store.GetUserByLogin(r.Context(), email)
	if err != nil || user == nil {
		renderErr(http.StatusBadRequest, "验证码无效或账号不存在。")
		return
	}
	if user.IsBanned {
		renderErr(http.StatusForbidden, "该账号已被停用，无法重置密码。")
		return
	}
	hash, err := auth.HashPassword(newPwd)
	if err != nil {
		renderErr(http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.UpdateUserPassword(r.Context(), user.ID, hash); err != nil {
		renderErr(http.StatusInternalServerError, "密码重置失败，请稍后重试。")
		return
	}
	s.emit(r.Context(), "user.password_reset", user.Username, "通过邮箱验证码重置了密码", nil)
	s.redirectWithFlash(w, r, "/login", "ok", "密码已重置，所有旧设备会话已下线，请用新密码登录")
}

func (s *Server) handleAddBlockedWord(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if !u.IsAdmin() {
		http.Error(w, "仅管理员可管理屏蔽词库", http.StatusForbidden)
		return
	}
	word := strings.TrimSpace(r.FormValue("word"))
	category := strings.TrimSpace(r.FormValue("category"))
	action := strings.TrimSpace(r.FormValue("action"))

	if utf8.RuneCountInString(word) < 2 || utf8.RuneCountInString(word) > 40 {
		s.redirectWithFlash(w, r, "/account#blocked-words", "err", "屏蔽词长度需在 2-40 个字符之间")
		return
	}
	uid := u.ID
	bw := &model.BlockedWord{
		Word:      word,
		Category:  category,
		Action:    action,
		CreatedBy: &uid,
	}
	if err := s.store.AddBlockedWord(r.Context(), bw); err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.redirectWithFlash(w, r, "/account#blocked-words", "err", "该屏蔽词已存在")
			return
		}
		s.redirectWithFlash(w, r, "/account#blocked-words", "err", "添加屏蔽词失败")
		return
	}
	s.reloadBlockedWords(r.Context())
	s.recordModeration(r.Context(), u.ID, "filter.add", "blocked_word", bw.ID, fmt.Sprintf("%s (%s/%s)", bw.Word, bw.Category, bw.Action))
	s.redirectWithFlash(w, r, "/account#blocked-words", "ok", "已添加屏蔽词并立即生效")
}

func (s *Server) handleDeleteBlockedWord(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if !u.IsAdmin() {
		http.Error(w, "仅管理员可管理屏蔽词库", http.StatusForbidden)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.store.DeleteBlockedWord(r.Context(), id); err != nil {
		s.redirectWithFlash(w, r, "/account#blocked-words", "err", "删除屏蔽词失败")
		return
	}
	s.reloadBlockedWords(r.Context())
	s.recordModeration(r.Context(), u.ID, "filter.delete", "blocked_word", id, "")
	s.redirectWithFlash(w, r, "/account#blocked-words", "ok", "已移除屏蔽词")
}

func (s *Server) handleRevokeDemoSessions(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if !u.IsAdmin() {
		http.Error(w, "仅管理员可执行该操作", http.StatusForbidden)
		return
	}
	n, err := s.store.RevokeDemoSessions(r.Context())
	if err != nil {
		s.redirectWithFlash(w, r, "/account", "err", "注销演示账号会话失败")
		return
	}
	s.recordModeration(r.Context(), u.ID, "session.revoke_demo", "system", 0, fmt.Sprintf("revoked=%d", n))
	s.redirectWithFlash(w, r, "/account", "ok", fmt.Sprintf("已注销默认演示账号的 %d 个活跃会话（在线统计仅计真实登录用户）", n))
}
