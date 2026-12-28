package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

const prefixV1 = "enc:v1:"

// Box performs authenticated encryption (AES-256-GCM) for database fields at rest
// and keyed HMAC-SHA256 blind indexing for exact case-insensitive lookups (e.g., email).
// When key is nil (Disabled), Encrypt/Decrypt act as transparent pass-throughs for local dev.
type Box struct {
	aead    cipher.AEAD
	hmacKey []byte
}

// ParseKey decodes a 32-byte master key from either 64 hex characters or standard/raw base64.
// An empty string returns a disabled pass-through Box (nil error).
func ParseKey(raw string) (*Box, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return &Box{}, nil
	}

	var key []byte
	var err error
	if len(raw) == 64 {
		key, err = hex.DecodeString(raw)
	}
	if len(key) != 32 {
		if b, bErr := base64.StdEncoding.DecodeString(raw); bErr == nil && len(b) == 32 {
			key = b
			err = nil
		} else if b, bErr := base64.RawStdEncoding.DecodeString(raw); bErr == nil && len(b) == 32 {
			key = b
			err = nil
		} else if b, bErr := base64.RawURLEncoding.DecodeString(raw); bErr == nil && len(b) == 32 {
			key = b
			err = nil
		}
	}
	if err != nil || len(key) != 32 {
		return nil, errors.New("AGORA_DATA_KEY 必须为 32 字节密钥（64 位十六进制或 Base64 编码）")
	}

	// Derive distinct subkeys for AES-GCM encryption and HMAC blind indexing.
	encSub := deriveSubkey(key, "agora:enc:v1")
	macSub := deriveSubkey(key, "agora:mac:v1")

	block, err := aes.NewCipher(encSub)
	if err != nil {
		return nil, fmt.Errorf("init aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init gcm: %w", err)
	}
	return &Box{aead: aead, hmacKey: macSub}, nil
}

// GenerateRandomKeyHex generates a fresh 32-byte key encoded as 64 lowercase hex chars.
func GenerateRandomKeyHex() (string, error) {
	buf := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (b *Box) Enabled() bool {
	return b != nil && b.aead != nil
}

func (b *Box) IsEncrypted(val string) bool {
	return strings.HasPrefix(val, prefixV1)
}

// Encrypt seals plaintext into "enc:v1:<base64(nonce || ciphertext || tag)>".
// Empty strings remain empty; already-encrypted values are returned untouched.
func (b *Box) Encrypt(plaintext string) (string, error) {
	if !b.Enabled() || plaintext == "" || b.IsEncrypted(plaintext) {
		return plaintext, nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := b.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return prefixV1 + base64.RawStdEncoding.EncodeToString(sealed), nil
}

// Decrypt opens an "enc:v1:..." value. Legacy unencrypted plaintext values are returned as-is
// so existing databases upgrade seamlessly without downtime.
func (b *Box) Decrypt(stored string) (string, error) {
	if stored == "" || !b.IsEncrypted(stored) {
		return stored, nil
	}
	if !b.Enabled() {
		return "", errors.New("检测到加密数据但未配置 AGORA_DATA_KEY，无法解密")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(stored, prefixV1))
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	ns := b.aead.NonceSize()
	if len(raw) < ns {
		return "", errors.New("invalid ciphertext length")
	}
	plain, err := b.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt field: %w", err)
	}
	return string(plain), nil
}

// BlindIndex computes a deterministic 64-hex lookup token for case-insensitive values (like email).
// Uses HMAC-SHA256 when encryption key is enabled, or SHA-256 fallback when disabled.
func (b *Box) BlindIndex(normalized string) string {
	val := strings.ToLower(strings.TrimSpace(normalized))
	if val == "" {
		return ""
	}
	if b != nil && len(b.hmacKey) > 0 {
		mac := hmac.New(sha256.New, b.hmacKey)
		_, _ = mac.Write([]byte(val))
		return hex.EncodeToString(mac.Sum(nil))
	}
	sum := sha256.Sum256([]byte(val))
	return hex.EncodeToString(sum[:])
}

func deriveSubkey(master []byte, label string) []byte {
	mac := hmac.New(sha256.New, master)
	_, _ = mac.Write([]byte(label))
	return mac.Sum(nil)
}
