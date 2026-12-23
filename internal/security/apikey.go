package security

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// APIKeyPrefix starts every API key, so a leaked key is recognisable (and
// secret scanners can be configured to look for it).
const APIKeyPrefix = "fwk_"

// displayPrefixLen is how much of the key is stored in clear for display.
const displayPrefixLen = len(APIKeyPrefix) + 8

// GenerateAPIKey returns a new key, the prefix to display in the UI, and the
// hash to store. 32 random bytes make the key unguessable, so a plain SHA-256
// is enough here (unlike passwords, there is nothing to brute force).
func GenerateAPIKey() (key, prefix string, hash []byte) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic("security: crypto/rand unavailable: " + err.Error())
	}
	key = APIKeyPrefix + base64.RawURLEncoding.EncodeToString(raw)
	return key, key[:displayPrefixLen], HashAPIKey(key)
}

// HashAPIKey returns the SHA-256 digest used to look a key up.
func HashAPIKey(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

// LooksLikeAPIKey tells API keys apart from session tokens in an
// Authorization header without touching the database.
func LooksLikeAPIKey(token string) bool {
	return strings.HasPrefix(token, APIKeyPrefix)
}
