package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
)

// SecretKeyLen is the AES-256 key size in bytes.
const SecretKeyLen = 32

// ErrDecrypt is returned when data cannot be decrypted: wrong key, tampered
// ciphertext, or ciphertext that belongs to a different record.
var ErrDecrypt = errors.New("security: cannot decrypt secret")

// SecretBox encrypts small secrets (endpoint signing secrets) with AES-256-GCM.
type SecretBox struct{ aead cipher.AEAD }

// NewSecretBox creates a SecretBox from a 32-byte key.
func NewSecretBox(key []byte) (*SecretBox, error) {
	if len(key) != SecretKeyLen {
		return nil, fmt.Errorf("security: secret key must be %d bytes, got %d", SecretKeyLen, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("security: create cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("security: create GCM: %w", err)
	}
	return &SecretBox{aead: aead}, nil
}

// Seal encrypts plaintext and returns nonce||ciphertext. aad is authenticated
// but not stored: pass the owning record's ID so a ciphertext copied into
// another row fails to decrypt.
func (b *SecretBox) Seal(plaintext, aad []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("security: generate nonce: %w", err)
	}
	return b.aead.Seal(nonce, nonce, plaintext, aad), nil
}

// Open reverses Seal. aad must match the value used to seal.
func (b *SecretBox) Open(data, aad []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(data) < n+b.aead.Overhead() {
		return nil, ErrDecrypt
	}
	plain, err := b.aead.Open(nil, data[:n], data[n:], aad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}
