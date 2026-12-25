package auth

import "testing"

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("SecretPass123!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword(hash, "SecretPass123!") {
		t.Fatal("expected password to verify")
	}
	if VerifyPassword(hash, "WrongPass123!") {
		t.Fatal("expected wrong password to fail")
	}
}

func TestValidators(t *testing.T) {
	if err := ValidateUsername("gopher_01"); err != nil {
		t.Fatalf("valid username rejected: %v", err)
	}
	if err := ValidateUsername("ab"); err == nil {
		t.Fatal("too-short username should fail")
	}
	if err := ValidateEmail("dev@example.com"); err != nil {
		t.Fatalf("valid email rejected: %v", err)
	}
	if err := ValidateEmail("not-an-email"); err == nil {
		t.Fatal("invalid email should fail")
	}
	if err := ValidatePassword("short"); err == nil {
		t.Fatal("short password should fail")
	}
}

func TestSessionTokenGeneration(t *testing.T) {
	raw1, hash1, err := NewSessionToken()
	if err != nil {
		t.Fatalf("NewSessionToken failed: %v", err)
	}
	raw2, hash2, err := NewSessionToken()
	if err != nil {
		t.Fatalf("NewSessionToken failed: %v", err)
	}
	if raw1 == raw2 || hash1 == hash2 {
		t.Fatal("expected unique session tokens")
	}
	if HashToken(raw1) != hash1 || len(hash1) != 64 {
		t.Fatalf("unexpected token hash: %s", hash1)
	}
}
