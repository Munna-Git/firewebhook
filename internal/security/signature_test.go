package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSignMatchesTheSpecifiedConstruction(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	body := []byte(`{"test": 2432232314}`)

	// Computed here independently, straight from the spec's definition:
	// base64(HMAC-SHA256(key, "{id}.{timestamp}.{body}")).
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("msg_p5jXN8AQM9LWM0D4loKWxJek.1614265330." + string(body)))
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	if got := Sign(key, "msg_p5jXN8AQM9LWM0D4loKWxJek", 1614265330, body); got != want {
		t.Fatalf("Sign = %s, want %s", got, want)
	}
}

func TestSignatureHeaderCarriesOneEntryPerKey(t *testing.T) {
	k1, k2 := []byte("key-one-key-one-key-one-key-one!"), []byte("key-two-key-two-key-two-key-two!")
	h := SignatureHeader([][]byte{k1, k2}, "evt_1", 100, []byte("{}"))
	parts := strings.Split(h, " ")
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "v1,") || !strings.HasPrefix(parts[1], "v1,") {
		t.Fatalf("unexpected header %q", h)
	}
	if parts[0] == parts[1] {
		t.Error("different keys produced the same signature")
	}
}

func TestVerifyWebhook(t *testing.T) {
	s1, s2 := NewSigningSecret(), NewSigningSecret()
	k1, _ := SigningKey(s1)
	k2, _ := SigningKey(s2)
	now := time.Now()
	ts := now.Unix()
	body := []byte(`{"id":"evt_1","type":"order.completed"}`)
	header := SignatureHeader([][]byte{k1, k2}, "evt_1", ts, body) // as during a rotation
	tsStr := strconv.FormatInt(ts, 10)
	tol := 5 * time.Minute

	// Either secret verifies a rotation-time header.
	for name, secrets := range map[string][]string{"old": {s1}, "new": {s2}, "both": {s1, s2}} {
		if err := VerifyWebhook(secrets, "evt_1", tsStr, header, body, tol, now); err != nil {
			t.Errorf("%s secret: %v", name, err)
		}
	}

	bad := []struct {
		name string
		call func() error
		want error
	}{
		{"unknown secret", func() error {
			return VerifyWebhook([]string{NewSigningSecret()}, "evt_1", tsStr, header, body, tol, now)
		}, ErrInvalidSignature},
		{"tampered body", func() error {
			return VerifyWebhook([]string{s1}, "evt_1", tsStr, header, []byte(`{"id":"evt_1","type":"order.refunded"}`), tol, now)
		}, ErrInvalidSignature},
		{"different message id", func() error {
			return VerifyWebhook([]string{s1}, "evt_2", tsStr, header, body, tol, now)
		}, ErrInvalidSignature},
		{"different timestamp", func() error {
			return VerifyWebhook([]string{s1}, "evt_1", strconv.FormatInt(ts+1, 10), header, body, tol, now)
		}, ErrInvalidSignature},
		{"old timestamp (replay)", func() error {
			return VerifyWebhook([]string{s1}, "evt_1", tsStr, header, body, tol, now.Add(10*time.Minute))
		}, ErrTimestampOutOfRange},
		{"future timestamp", func() error {
			return VerifyWebhook([]string{s1}, "evt_1", tsStr, header, body, tol, now.Add(-10*time.Minute))
		}, ErrTimestampOutOfRange},
		{"missing header", func() error {
			return VerifyWebhook([]string{s1}, "evt_1", tsStr, "", body, tol, now)
		}, ErrMissingHeaders},
		{"non-numeric timestamp", func() error {
			return VerifyWebhook([]string{s1}, "evt_1", "yesterday", header, body, tol, now)
		}, ErrMissingHeaders},
		{"unsupported signature version is ignored", func() error {
			return VerifyWebhook([]string{s1}, "evt_1", tsStr, "v2,"+strings.TrimPrefix(strings.Fields(header)[0], "v1,"), body, tol, now)
		}, ErrInvalidSignature},
	}
	for _, tt := range bad {
		if err := tt.call(); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
	}
}
