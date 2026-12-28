package crypto

import (
	"strings"
	"testing"
)

func TestBoxEncryptDecryptAndBlindIndex(t *testing.T) {
	keyHex, err := GenerateRandomKeyHex()
	if err != nil {
		t.Fatal(err)
	}
	box, err := ParseKey(keyHex)
	if err != nil {
		t.Fatal(err)
	}
	if !box.Enabled() {
		t.Fatal("expected box to be enabled")
	}

	plain := "你好 Agora！这是一条数据库密文存储测试消息。"
	enc1, err := box.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	enc2, err := box.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc1, "enc:v1:") || enc1 == plain {
		t.Fatalf("expected encrypted payload, got %q", enc1)
	}
	if enc1 == enc2 {
		t.Fatal("expected random nonces to produce distinct ciphertexts")
	}

	dec, err := box.Decrypt(enc1)
	if err != nil || dec != plain {
		t.Fatalf("decrypt mismatch: got %q err=%v", dec, err)
	}

	// Legacy plaintext passes through transparently
	legacy, err := box.Decrypt("plain legacy row")
	if err != nil || legacy != "plain legacy row" {
		t.Fatalf("legacy plaintext decrypt failed: %q err=%v", legacy, err)
	}

	// Blind index is deterministic and case-insensitive
	if box.BlindIndex("Alice@Example.COM") != box.BlindIndex("alice@example.com") {
		t.Fatal("blind index must be case-insensitive")
	}

	// Wrong key must fail authentication tag check
	otherHex, _ := GenerateRandomKeyHex()
	otherBox, _ := ParseKey(otherHex)
	if _, err := otherBox.Decrypt(enc1); err == nil {
		t.Fatal("expected decryption with wrong key to fail")
	}
}

func TestDisabledBoxPassThrough(t *testing.T) {
	box, err := ParseKey("")
	if err != nil || box.Enabled() {
		t.Fatalf("empty key should return disabled box, err=%v", err)
	}
	out, err := box.Encrypt("hello")
	if err != nil || out != "hello" {
		t.Fatalf("disabled box should pass through, got %q err=%v", out, err)
	}
}
