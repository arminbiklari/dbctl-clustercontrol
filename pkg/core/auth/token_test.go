package auth

import (
	"strings"
	"testing"
	"time"
)

func TestSignAndParseRoundTrip(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes-long!!")
	c := Claims{
		Subject:  "alice",
		Role:     RoleDBA,
		Clusters: []string{"prod", "staging"},
		IssuedAt: time.Now().Unix(),
		Expiry:   time.Now().Add(time.Hour).Unix(),
	}
	tok, err := signToken(secret, c)
	if err != nil {
		t.Fatalf("signToken: %v", err)
	}
	got, err := parseToken(secret, tok)
	if err != nil {
		t.Fatalf("parseToken: %v", err)
	}
	if got.Subject != "alice" || got.Role != RoleDBA || len(got.Clusters) != 2 {
		t.Fatalf("claims round-trip mismatch: %+v", got)
	}
}

func TestParseRejectsWrongSecret(t *testing.T) {
	good := []byte("test-secret-at-least-32-bytes-long!!")
	tok, _ := signToken(good, Claims{Subject: "a", Role: RoleViewer, Expiry: time.Now().Add(time.Hour).Unix()})
	if _, err := parseToken([]byte("another-different-secret-key-32bytes"), tok); err == nil {
		t.Fatal("expected error verifying with wrong secret")
	}
}

func TestParseRejectsExpired(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes-long!!")
	tok, _ := signToken(secret, Claims{Subject: "a", Role: RoleViewer, Expiry: time.Now().Add(-time.Minute).Unix()})
	if _, err := parseToken(secret, tok); err == nil {
		t.Fatal("expected error for expired token")
	}
}

func TestParseRejectsAlgNone(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes-long!!")
	// Forge a token with alg:none and no signature.
	hdr := b64.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload := b64.EncodeToString([]byte(`{"sub":"attacker","role":"admin","exp":9999999999}`))
	forged := hdr + "." + payload + "."
	if _, err := parseToken(secret, forged); err == nil {
		t.Fatal("expected alg:none token to be rejected")
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes-long!!")
	for _, bad := range []string{"", "abc", "a.b", "a.b.c.d", strings.Repeat("x", 10)} {
		if _, err := parseToken(secret, bad); err == nil {
			t.Errorf("expected error for malformed token %q", bad)
		}
	}
}

func TestPasswordHashVerify(t *testing.T) {
	hash, err := hashPassword("correct horse battery")
	if err != nil {
		t.Fatalf("hashPassword: %v", err)
	}
	if !verifyPassword(hash, "correct horse battery") {
		t.Error("expected matching password to verify")
	}
	if verifyPassword(hash, "wrong password here!") {
		t.Error("expected wrong password to fail")
	}
}

func TestValidatePassword(t *testing.T) {
	if err := validatePassword("short"); err == nil {
		t.Error("expected short password rejected")
	}
	if err := validatePassword("twelve-chars-ok"); err != nil {
		t.Errorf("expected 12+ char password accepted: %v", err)
	}
	if err := validatePassword(strings.Repeat("a", 73)); err == nil {
		t.Error("expected >72-byte password rejected (bcrypt cap)")
	}
}

// BenchmarkParseToken measures the per-request JWT verification cost, which the
// Authenticator middleware pays on every authenticated API call.
func BenchmarkParseToken(b *testing.B) {
	secret := []byte("test-secret-at-least-32-bytes-long!!")
	tok, err := signToken(secret, Claims{
		Subject:  "alice",
		Role:     RoleDBA,
		Clusters: []string{"prod", "staging"},
		IssuedAt: time.Now().Unix(),
		Expiry:   time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		b.Fatalf("signToken: %v", err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := parseToken(secret, tok); err != nil {
			b.Fatalf("parseToken: %v", err)
		}
	}
}

// BenchmarkSignToken measures token issuance cost (login / refresh path).
func BenchmarkSignToken(b *testing.B) {
	secret := []byte("test-secret-at-least-32-bytes-long!!")
	c := Claims{
		Subject:  "alice",
		Role:     RoleDBA,
		Clusters: []string{"prod", "staging"},
		IssuedAt: time.Now().Unix(),
		Expiry:   time.Now().Add(time.Hour).Unix(),
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := signToken(secret, c); err != nil {
			b.Fatalf("signToken: %v", err)
		}
	}
}
