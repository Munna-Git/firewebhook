package security

import (
	"strings"
	"testing"
)

func TestSigningSecret(t *testing.T) {
	s := NewSigningSecret()
	if !strings.HasPrefix(s, "whsec_") {
		t.Fatalf("missing prefix: %s", s)
	}
	key, err := SigningKey(s)
	if err != nil || len(key) != 32 {
		t.Fatalf("SigningKey = %d bytes, %v", len(key), err)
	}
	if s == NewSigningSecret() {
		t.Error("two secrets are identical")
	}
	if _, err := SigningKey("nope"); err == nil {
		t.Error("secret without prefix accepted")
	}
}
