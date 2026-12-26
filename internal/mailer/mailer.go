package mailer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/smtp"
	"strings"
	"time"
)

const (
	PurposeRegister      = "register"
	PurposeBindEmail     = "bind_email"
	PurposeResetPassword = "reset_password"

	CodeTTL         = 10 * time.Minute
	ResendCooldown  = 60 * time.Second
	MaxVerifyErrors = 5
)

type Config struct {
	Host              string
	Port              string
	Username          string
	Password          string
	From              string
	TLSMode           string // starttls (default), ssl, none
	RequireOnRegister bool
}

func ConfigFromEnv(getenv func(string) string) Config {
	port := strings.TrimSpace(getenv("AGORA_SMTP_PORT"))
	if port == "" {
		port = "587"
	}
	tlsMode := strings.ToLower(strings.TrimSpace(getenv("AGORA_SMTP_TLS")))
	if tlsMode == "" {
		if port == "465" {
			tlsMode = "ssl"
		} else {
			tlsMode = "starttls"
		}
	}
	reqRaw := strings.ToLower(strings.TrimSpace(getenv("AGORA_REQUIRE_EMAIL_VERIFY")))
	return Config{
		Host:              strings.TrimSpace(getenv("AGORA_SMTP_HOST")),
		Port:              port,
		Username:          strings.TrimSpace(getenv("AGORA_SMTP_USER")),
		Password:          getenv("AGORA_SMTP_PASS"),
		From:              strings.TrimSpace(getenv("AGORA_SMTP_FROM")),
		TLSMode:           tlsMode,
		RequireOnRegister: reqRaw == "1" || reqRaw == "true" || reqRaw == "yes",
	}
}

type Service struct {
	cfg    Config
	logger *slog.Logger
}

func NewService(cfg Config, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.From == "" && cfg.Username != "" {
		cfg.From = cfg.Username
	}
	return &Service{cfg: cfg, logger: logger}
}

func (s *Service) Configured() bool {
	return s != nil && s.cfg.Host != "" && s.cfg.From != ""
}

func (s *Service) RequireOnRegister() bool {
	if s == nil {
		return false
	}
	return s.Configured() || s.cfg.RequireOnRegister
}

// GenerateCode creates a cryptographically random 6-digit numeric verification code and its SHA-256 hash.
func GenerateCode() (raw string, hash string, err error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", "", err
	}
	raw = fmt.Sprintf("%06d", n.Int64())
	return raw, HashCode(raw), nil
}

func HashCode(code string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(code)))
	return hex.EncodeToString(sum[:])
}

func PurposeLabel(purpose string) string {
	switch purpose {
	case PurposeRegister:
		return "注册账号"
	case PurposeBindEmail:
		return "绑定/更换邮箱"
	case PurposeResetPassword:
		return "找回并重置密码"
	default:
		return "邮箱验证"
	}
}

// SendVerificationCode sends the 6-digit code via SMTP when configured,
// or logs it cleanly in fallback mode when no SMTP server is connected yet.
func (s *Service) SendVerificationCode(ctx context.Context, toEmail, code, purpose string) (sentViaSMTP bool, err error) {
	label := PurposeLabel(purpose)
	if !s.Configured() {
		s.logger.Info("email verification code generated (SMTP not configured; dev fallback mode)",
			"to", toEmail,
			"purpose", purpose,
			"code", code,
			"expires_in", CodeTTL.String(),
		)
		return false, nil
	}

	subject := fmt.Sprintf("[Agora] %s验证码：%s", label, code)
	body := fmt.Sprintf("你好，\r\n\r\n你正在 Agora 进行「%s」操作，本次邮箱验证码为：\r\n\r\n    %s\r\n\r\n验证码 10 分钟内有效，请勿泄露给他人。如非本人操作，请忽略此邮件。\r\n", label, code)
	msg := strings.Join([]string{
		"From: " + s.cfg.From,
		"To: " + toEmail,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		body,
	}, "\r\n")

	if err := s.sendSMTP(ctx, toEmail, []byte(msg)); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) sendSMTP(ctx context.Context, toEmail string, msg []byte) error {
	addr := net.JoinHostPort(s.cfg.Host, s.cfg.Port)
	dialer := &net.Dialer{Timeout: 8 * time.Second}

	var conn net.Conn
	var err error
	if s.cfg.TLSMode == "ssl" {
		tlsDialer := &tls.Dialer{
			NetDialer: dialer,
			Config:    &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12},
		}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("dial smtp %s: %w", addr, err)
	}

	client, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("create smtp client: %w", err)
	}
	defer func() { _ = client.Close() }()

	if s.cfg.TLSMode == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		}
	}
	if s.cfg.Username != "" {
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(s.cfg.From); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	if err := client.Rcpt(toEmail); err != nil {
		return fmt.Errorf("smtp RCPT TO: %w", err)
	}
	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}
	if _, err := wc.Write(msg); err != nil {
		_ = wc.Close()
		return fmt.Errorf("smtp write body: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}
	return client.Quit()
}
