package security

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func TestSessionRoundTrip(t *testing.T) {
	s := NewSessionTokens(testSecret, time.Hour)
	token, exp, err := s.Issue("usr_123")
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) < 59*time.Minute {
		t.Errorf("expiry too soon: %s", exp)
	}
	got, err := s.Verify(token)
	if err != nil || got != "usr_123" {
		t.Fatalf("Verify = %q, %v", got, err)
	}
}

func TestSessionExpired(t *testing.T) {
	s := NewSessionTokens(testSecret, time.Hour)
	token, _, _ := s.Issue("usr_123")

	later := NewSessionTokens(testSecret, time.Hour)
	later.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, err := later.Verify(token); err == nil {
		t.Fatal("expired token accepted")
	}
}

func TestSessionRejectsForgeries(t *testing.T) {
	s := NewSessionTokens(testSecret, time.Hour)
	token, _, _ := s.Issue("usr_123")

	other := NewSessionTokens("another-secret-another-secret-12", time.Hour)
	if _, err := other.Verify(token); err == nil {
		t.Error("token signed with a different secret was accepted")
	}

	parts := strings.Split(token, ".")
	tampered := parts[0] + "." + parts[1] + "x." + parts[2]
	if _, err := s.Verify(tampered); err == nil {
		t.Error("tampered token was accepted")
	}

	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.RegisteredClaims{
		Issuer:    sessionIssuer,
		Subject:   "usr_123",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := s.Verify(none); err == nil {
		t.Error("alg=none token was accepted")
	}

	for _, junk := range []string{"", "abc", "a.b.c"} {
		if _, err := s.Verify(junk); err == nil {
			t.Errorf("junk token %q was accepted", junk)
		}
	}
}
