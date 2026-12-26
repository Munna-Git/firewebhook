package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Header names defined by the Standard Webhooks specification.
const (
	HeaderWebhookID        = "webhook-id"
	HeaderWebhookTimestamp = "webhook-timestamp"
	HeaderWebhookSignature = "webhook-signature"
)

// Errors returned by VerifyWebhook.
var (
	ErrMissingHeaders      = errors.New("security: missing webhook headers")
	ErrTimestampOutOfRange = errors.New("security: webhook timestamp is outside the tolerance window")
	ErrInvalidSignature    = errors.New("security: no valid webhook signature")
)

// Sign returns base64(HMAC-SHA256(key, id + "." + timestamp + "." + body)),
// the signed content defined by Standard Webhooks. timestamp is Unix seconds.
func Sign(key []byte, id string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id))
	mac.Write([]byte("."))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// SignatureHeader builds the webhook-signature value: one "v1,<signature>"
// entry per key, separated by spaces. Several keys are present while a secret
// rotation is in progress, so receivers can verify with either secret.
func SignatureHeader(keys [][]byte, id string, timestamp int64, body []byte) string {
	parts := make([]string, len(keys))
	for i, key := range keys {
		parts[i] = "v1," + Sign(key, id, timestamp, body)
	}
	return strings.Join(parts, " ")
}

// VerifyWebhook checks a received webhook the way a receiver should: the
// timestamp must be within tolerance of now (replay protection), and at least
// one "v1" entry in the signature header must match a signature computed with
// one of the secrets ("whsec_..." strings). Comparisons are constant-time.
func VerifyWebhook(secrets []string, id, timestamp, signatureHeader string, body []byte, tolerance time.Duration, now time.Time) error {
	if id == "" || timestamp == "" || signatureHeader == "" {
		return ErrMissingHeaders
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrMissingHeaders
	}
	if diff := now.Sub(time.Unix(ts, 0)); diff > tolerance || diff < -tolerance {
		return ErrTimestampOutOfRange
	}

	for _, secret := range secrets {
		key, err := SigningKey(secret)
		if err != nil {
			continue
		}
		want := Sign(key, id, ts, body)
		for _, entry := range strings.Fields(signatureHeader) {
			version, sig, found := strings.Cut(entry, ",")
			if !found || version != "v1" {
				continue
			}
			if hmac.Equal([]byte(sig), []byte(want)) {
				return nil
			}
		}
	}
	return ErrInvalidSignature
}
