# Threat model

Scope: the API, the worker and PostgreSQL as built in this repository. The method is STRIDE:
for each part of the system, what could an attacker do, and what stops them? "Test" names the
automated test that proves the control works.

## Assets

| Asset | Why it matters |
|---|---|
| Event payloads | Customer business data (orders, users, payments) |
| Endpoint signing secrets | Anyone holding one can forge webhooks that a receiver will trust |
| API keys and session tokens | Full control of a project |
| Delivery history | Response bodies may contain receiver internals |
| The worker's network position | It can reach the internal network and cloud metadata (SSRF) |

## Trust boundaries

1. Internet → API (untrusted clients, API keys, session tokens), and internet → dashboard
   (browsers with a session cookie; the dashboard server calls the API)
2. Worker → internet (untrusted customer endpoints, which may be malicious)
3. API and worker → PostgreSQL (trusted, private network)
4. Operators → metrics ports (internal only, ADR-0008)

## Threats and controls

| STRIDE | Threat | Control | Test |
|---|---|---|---|
| Spoofing | Guessing or stealing an API key | 32 random bytes, `fwk_` prefix (easy for secret scanners to find), stored only as SHA-256, revocable at once | `TestAPIKeyLifecycle`, `TestProjectAuthModes` |
| Spoofing | Forged session token (`alg=none`, wrong key) | HS256 pinned, issuer and expiry checked | `TestSessionRejectsForgeries` |
| Spoofing | Password guessing | Argon2id, 10 login attempts per minute per IP; spoofed `X-Forwarded-For` ignored unless the proxy is trusted | `TestLoginRateLimitIgnoresSpoofedForwardedFor` |
| Spoofing | Finding out which emails are registered | Same error message and same timing for "no such user" and "wrong password" | `TestLoginFailuresLookIdentical` |
| Spoofing | A third party forging webhooks to a receiver | Standard Webhooks HMAC signatures; the timestamp is signed, receivers reject old ones | `TestVerifyWebhook`, `TestDeliveryEndToEnd` |
| Tampering | Modifying a webhook in transit | HMAC over id, timestamp and body; https required in production | `TestVerifyWebhook` |
| Tampering | Swapping an encrypted secret between endpoints in the database | AES-GCM with the endpoint ID as authenticated data | `TestSecretsAreEncryptedAndBoundToTheirEndpoint` |
| Tampering | A slow worker overwriting a newer result | Fenced completion: the update requires the current lease holder | `TestLateResultFromAnExpiredLeaseIsDiscarded` |
| Repudiation | "I never read or rotated that secret" | Audit log of endpoint changes, secret reads and rotations, and replays, recording the actor (user or API key) | `TestAuditLog` |
| Information disclosure | Reading another tenant's data | Every query is scoped by `project_id`; foreign IDs return 404, never 403 | `TestTenantIsolation`, `TestEndpointTenantIsolation`, `TestEventAndDeliveryTenantIsolation` |
| Information disclosure | **SSRF**: endpoints pointing at metadata or internal services | Checked at registration and in the dialer at connect time (defeats DNS rebinding); no redirects; proxy settings ignored | `TestEndpointValidation`, `TestSendBlocksPrivateAddressesAtConnectTime`, `TestWorkerBlocksPrivateAddressesAtConnectTime`, `TestRedirectIsNotFollowed` |
| Information disclosure | Secrets in API responses or logs | Secrets shown only on creation, rotation and the audited read endpoint; logs carry IDs, never keys or payloads | `TestEndpointLifecycle` |
| Information disclosure | Internal errors leaking to clients | Unexpected errors become a generic 500 with a `request_id`; details go only to the logs | `TestPanicBecomesJSON500` |
| Information disclosure | Metrics revealing traffic | Served on internal ports, never the public one; labels use route patterns, not raw IDs | `TestAPIMetricsUseRoutePatterns` |
| Denial of service | Flooding the API | Per-project token bucket (`RATE_LIMIT_RPS`), per-IP limit on auth routes, 256 KB body limit, server timeouts | `TestRateLimits`, `TestIngestValidation` |
| Denial of service | A receiver that hangs or streams forever | Per-request timeout (1-30 s), response body read capped at 4 KB plus 64 KB drained | `TestTimeoutIsAFailedAttempt`, `TestSendSnippetIsBoundedAndStorable` |
| Denial of service | A delivery that crashes workers forever ("poison") | The attempt counts at claim time, so it goes dead after max attempts even if every try crashed the worker | `TestCrashOnTheLastAttemptEndsDead` |
| Denial of service | Unbounded data growth | Per-project retention job, in batches | `TestRetentionDeletesOnlyExpiredFinishedEvents` |
| Spoofing | Stealing the dashboard session through XSS | The token lives in an httpOnly cookie; the browser only talks to the dashboard's own proxy, which refuses the login endpoints (ADR-0009) | e2e `wrong passwords and cross-site requests are refused` |
| Tampering | Cross-site request forgery against the dashboard | SameSite=Strict cookie, plus the proxy rejects non-GET requests whose Origin is not the dashboard | e2e `wrong passwords and cross-site requests are refused` |
| Spoofing | Faking X-Forwarded-For through the dashboard to dodge login limits | The client IP is forwarded only with `FORWARD_CLIENT_IP=true`, behind a proxy that overwrites the header | Code review (`web/src/lib/session.ts`) |
| Elevation of privilege | Using an API key for account-level actions | Project and API-key management accept only session tokens | `TestProjectAuthModes` |
| Elevation of privilege | Using `X-Project-ID` to escape an API key's project | With an API key the header is ignored; with a session the project must belong to the user | `TestProjectAuthModes` |

## Deployment controls

See `docs/deployment.md`. Only ports 22, 80 and 443 are open; PostgreSQL and the metrics ports
live on a private Docker network. Caddy terminates TLS (Let's Encrypt), sends HSTS and replaces
client-supplied `X-Forwarded-For`, so the API's per-IP limits see real addresses. That was
verified end to end: a faked header never reached the API, while the real client address did.
Deploys authenticate to the registry with a short-lived token passed over SSH stdin, and the
server's SSH host key is pinned in `DEPLOY_KNOWN_HOSTS`.

## Known gaps

- **Slow receivers**: one slow endpoint can occupy many worker slots and delay other tenants.
  The fix is per-endpoint concurrency caps (a stretch item).
- **Encryption key rotation**: `SECRETS_ENCRYPTION_KEY` cannot yet be rotated without a
  re-encryption job.
- **Sessions**: tokens are stateless JWTs, so there is no server-side logout. Expiry is the
  control (`SESSION_TTL`, default 24 h).
- **Rate limits are per process**: with N API instances the effective limit is N times the
  setting. A shared limiter (Redis or Postgres) would fix this.
- **Webhook payloads are stored in plaintext** in PostgreSQL. Disk or volume encryption is the
  deployment's job.
- **Single server**: no redundancy, and backups live on the same disk until copied off it
  (ADR-0010).
