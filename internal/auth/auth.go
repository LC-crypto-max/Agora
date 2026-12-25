package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	SessionCookieName = "AGORA_session"
	FlashCookieName   = "AGORA_flash"
	SessionTTL        = 14 * 24 * time.Hour
)

// dummyPasswordHash is a precomputed bcrypt hash used to equalize login timing when a user does not exist.
var dummyPasswordHash = func() string {
	b, _ := bcrypt.GenerateFromPassword([]byte("Agora-dummy-timing-guard"), bcrypt.DefaultCost)
	return string(b)
}()

var (
	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{2,23}$`)
	emailPattern    = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
)

func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func VerifyPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// VerifyDummyPassword performs a constant-cost bcrypt check to prevent username enumeration via timing.
func VerifyDummyPassword(password string) {
	_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(password))
}

func NewSessionToken() (rawToken string, tokenHash string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", err
	}
	rawToken = hex.EncodeToString(buf)
	tokenHash = HashToken(rawToken)
	return rawToken, tokenHash, nil
}

func HashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func ValidateUsername(username string) error {
	u := strings.TrimSpace(username)
	if !usernamePattern.MatchString(u) {
		return errors.New("用户名需为 3-24 位字母、数字、下划线或短横线，且以字母或数字开头")
	}
	return nil
}

func ValidateEmail(email string) error {
	e := strings.TrimSpace(email)
	if len(e) > 254 || !emailPattern.MatchString(e) {
		return errors.New("请输入有效的邮箱地址")
	}
	return nil
}

func ValidatePassword(password string) error {
	n := utf8.RuneCountInString(password)
	if n < 8 {
		return errors.New("密码长度至少为 8 位")
	}
	if len(password) > 72 {
		return errors.New("密码长度不能超过 72 字节")
	}
	return nil
}

func ValidateDisplayName(name string) error {
	n := utf8.RuneCountInString(strings.TrimSpace(name))
	if n < 1 || n > 40 {
		return errors.New("显示昵称长度需在 1-40 个字符之间")
	}
	return nil
}

func SetSessionCookie(w http.ResponseWriter, secure bool, rawToken string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   int(time.Until(expiresAt).Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

func ClearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

// SetFlashCookie stores a short-lived, HttpOnly flash notice so redirects do not trust URL query params.
func SetFlashCookie(w http.ResponseWriter, secure bool, kind, message string) {
	if kind != "err" {
		kind = "ok"
	}
	encoded := base64.RawURLEncoding.EncodeToString([]byte(kind + "|" + message))
	http.SetCookie(w, &http.Cookie{
		Name:     FlashCookieName,
		Value:    encoded,
		Path:     "/",
		MaxAge:   60,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

// PopFlashCookie reads and clears a one-time flash notice cookie.
func PopFlashCookie(w http.ResponseWriter, r *http.Request, secure bool) (kind, message string) {
	c, err := r.Cookie(FlashCookieName)
	if err != nil || c.Value == "" {
		return "", ""
	}
	http.SetCookie(w, &http.Cookie{
		Name:     FlashCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return "", ""
	}
	k, msg, ok := strings.Cut(string(raw), "|")
	if !ok || (k != "ok" && k != "err") || utf8.RuneCountInString(msg) > 200 {
		return "", ""
	}
	return k, msg
}
