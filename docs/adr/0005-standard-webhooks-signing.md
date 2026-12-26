# ADR-0005: Standard Webhooks signatures and zero-downtime rotation

Status: Accepted

## Context

Receivers need to verify that a request came from FireWebhook, was not modified, and is not a
replay of an old request. Inventing a signature format would force every receiver to write
custom verification code.

## Decision

Follow the Standard Webhooks specification:

- Headers `webhook-id`, `webhook-timestamp` (Unix seconds) and `webhook-signature`.
- Signature = base64(HMAC-SHA256(key, `id.timestamp.body`)), with `v1,` before each entry.
- Secrets look like `whsec_<base64 key>`. They are generated server-side, never chosen by the
  client.
- **Rotation**: rotating creates a new secret, and the old one stays valid for a grace period
  (default 24 h, configurable 0-7 days). During that window every request carries one signature
  per active secret, so receivers can switch secrets without downtime.
- Receivers are told to reject timestamps more than 5 minutes old (replay protection) and to
  compare signatures in constant time.

## Consequences

- Existing Standard Webhooks libraries can verify our requests.
- The timestamp is inside the signed content, so it cannot be changed to dodge the replay window.
- Secrets must be recoverable to sign with, so they are encrypted (AES-256-GCM), not hashed. The
  encryption key is one environment variable. Rotating that key would need a re-encryption job,
  which is not built yet.

## Alternatives considered

- **Custom header and format**: no benefit, and more work for receivers.
- **Asymmetric signatures (Ed25519)**: receivers would not need a secret at all, but HMAC is what
  receivers and libraries expect today.
