package security

import (
	"bytes"
	"errors"
	"testing"
)

func newTestBox(t *testing.T, fill byte) *SecretBox {
	t.Helper()
	b, err := NewSecretBox(bytes.Repeat([]byte{fill}, SecretKeyLen))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSecretBoxRoundTrip(t *testing.T) {
	box := newTestBox(t, 1)
	sealed, err := box.Seal([]byte("whsec_supersecret"), []byte("ep_1"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("supersecret")) {
		t.Fatal("plaintext visible in ciphertext")
	}
	got, err := box.Open(sealed, []byte("ep_1"))
	if err != nil || string(got) != "whsec_supersecret" {
		t.Fatalf("Open = %q, %v", got, err)
	}
}

func TestSecretBoxRejectsMisuse(t *testing.T) {
	box := newTestBox(t, 1)
	sealed, _ := box.Seal([]byte("secret"), []byte("ep_1"))

	if _, err := box.Open(sealed, []byte("ep_2")); !errors.Is(err, ErrDecrypt) {
		t.Errorf("ciphertext moved to another record decrypted: %v", err)
	}
	if _, err := newTestBox(t, 2).Open(sealed, []byte("ep_1")); !errors.Is(err, ErrDecrypt) {
		t.Errorf("wrong key decrypted: %v", err)
	}
	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-1] ^= 1
	if _, err := box.Open(tampered, []byte("ep_1")); !errors.Is(err, ErrDecrypt) {
		t.Errorf("tampered ciphertext decrypted: %v", err)
	}
	if _, err := box.Open([]byte("short"), nil); !errors.Is(err, ErrDecrypt) {
		t.Errorf("truncated data: %v", err)
	}
}

func TestSecretBoxUsesFreshNonces(t *testing.T) {
	box := newTestBox(t, 1)
	a, _ := box.Seal([]byte("same"), nil)
	b, _ := box.Seal([]byte("same"), nil)
	if bytes.Equal(a, b) {
		t.Fatal("sealing the same plaintext twice gave identical output; nonce is reused")
	}
}

func TestNewSecretBoxKeyLength(t *testing.T) {
	if _, err := NewSecretBox(make([]byte, 16)); err == nil {
		t.Error("16-byte key accepted")
	}
}
