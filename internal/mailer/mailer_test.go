package mailer

import (
	"context"
	"testing"
)

func TestGenerateCodeAndFallbackDelivery(t *testing.T) {
	raw, hash, err := GenerateCode()
	if err != nil {
		t.Fatalf("GenerateCode failed: %v", err)
	}
	if len(raw) != 6 {
		t.Fatalf("expected 6-digit code, got %q", raw)
	}
	if HashCode(raw) != hash || len(hash) != 64 {
		t.Fatalf("unexpected code hash: %q", hash)
	}

	svc := NewService(Config{}, nil)
	if svc.Configured() {
		t.Fatal("empty config should not be marked configured")
	}
	sentSMTP, err := svc.SendVerificationCode(context.Background(), "dev@example.com", raw, PurposeBindEmail)
	if err != nil || sentSMTP {
		t.Fatalf("expected dev fallback success without SMTP, got sentSMTP=%v err=%v", sentSMTP, err)
	}
}
