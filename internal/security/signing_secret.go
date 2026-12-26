package security

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
)

// SigningSecretPrefix starts every endpoint signing secret. The part after it
// is the base64 of the HMAC key, as in the Standard Webhooks specification.
const SigningSecretPrefix = "whsec_"

// NewSigningSecret returns a fresh secret: "whsec_" + base64(32 random bytes).
func NewSigningSecret() string {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("security: crypto/rand unavailable: " + err.Error())
	}
	return SigningSecretPrefix + base64.StdEncoding.EncodeToString(key)
}

// SigningKey returns the raw HMAC key inside a signing secret.
func SigningKey(secret string) ([]byte, error) {
	encoded, ok := strings.CutPrefix(secret, SigningSecretPrefix)
	if !ok {
		return nil, errors.New("security: signing secret has no whsec_ prefix")
	}
	return base64.StdEncoding.DecodeString(encoded)
}
