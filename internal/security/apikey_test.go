package security

import (
	"bytes"
	"strings"
	"testing"
)

func TestGenerateAPIKey(t *testing.T) {
	key, prefix, hash := GenerateAPIKey()
	if !strings.HasPrefix(key, "fwk_") || len(key) < 40 {
		t.Fatalf("unexpected key %q", key)
	}
	if prefix != key[:12] {
		t.Errorf("prefix %q is not the start of the key", prefix)
	}
	if !bytes.Equal(hash, HashAPIKey(key)) {
		t.Error("returned hash does not match HashAPIKey")
	}
	if !LooksLikeAPIKey(key) || LooksLikeAPIKey("eyJhbGciOi") {
		t.Error("LooksLikeAPIKey misclassified a token")
	}
}

func TestAPIKeysAreUnique(t *testing.T) {
	a, _, _ := GenerateAPIKey()
	b, _, _ := GenerateAPIKey()
	if a == b {
		t.Fatal("two generated keys are identical")
	}
}
