# Architecture

FireWebhook accepts events over HTTP and delivers them, signed, to customer endpoints. It
retries failures, recovers from crashed workers and keeps a full attempt history. This
document describes how it is built. Each claim about failure handling names the automated
test that proves it.

## Components

```mermaid
flowchart LR
    client["Client backend"] -- "POST /v1/events<br/>API key + Idempotency-Key" --> api
    user["Dashboard user<br/>(browser)"] -- "httpOnly session cookie" --> web["Dashboard (web/)<br/>Next.js server"]
    web -- "bearer token, added server-side" --> api
    subgraph FireWebhook
        api["API (cmd/api)<br/>Gin, stateless"]
        db[("PostgreSQL<br/>events, deliveries,<br/>attempts, endpoints")]
        w1["Worker (cmd/worker)"]
        w2["Worker ..."]
    end
    api -- "one transaction:<br/>event + deliveries" --> db
    w1 -- "claim / complete / reap" --> db
    w2 -- "claim / complete / reap" --> db
    w1 -- "signed POST" --> ep["Customer endpoints"]
    w2 -- "signed POST" --> ep
    prom["Prometheus"] -. ":9101 / :9102 /metrics" .-> api
    prom -.-> w1
```

- **Dashboard** (`web/`): a Next.js app for managing endpoints and keys and following
  deliveries. Its server keeps the session token in an httpOnly cookie and proxies API calls,
  so browser JavaScript never handles the token (ADR-0009). Its API client is generated from
  `docs/openapi.yaml`.
- **API** (`cmd/api`): authentication, validation, idempotent ingestion and fan-out, and the
  management and history endpoints. It is stateless, so you can run as many copies as you
  like.
- **PostgreSQL** is the only stateful component, and it is also the job queue (ADR-0001).
- **Worker** (`cmd/worker`): claims due deliveries, signs and sends them, records every
  attempt, runs the reaper and the retention job. Workers coordinate only through the database
  (ADR-0002, ADR-0004).

Code is layered so the rules can be tested without infrastructure:

| Package | Role | Depends on |
|---|---|---|
| `internal/domain` | Types and pure rules (retry policy, statuses, IDs) | nothing |
| `internal/app` | Use cases: ingest, replay, process a delivery | domain, small interfaces it defines |
| `internal/store/postgres` | All SQL | domain |
| `internal/httpapi` | Routes, auth middleware, DTOs, error mapping | app |
| `internal/sender` | Outgoing HTTP with SSRF protection | security |
| `internal/worker` | Claim loop, reaper, retention, shutdown | app, store, sender |
| `internal/server` | Wires the API together (used by `cmd/api` and the tests) | all of the above |

## Ingesting an event

```mermaid
sequenceDiagram
    participant C as Client
    participant A as API
    participant P as PostgreSQL
    C->>A: POST /v1/events (Idempotency-Key: k)
    A->>A: authenticate key, validate, canonicalise payload, hash request
    A->>P: BEGIN
    A->>P: INSERT event ... ON CONFLICT (project_id, idempotency_key) DO NOTHING
    alt new key
        A->>P: INSERT one delivery per matching active endpoint
        A->>P: COMMIT
        A-->>C: 202 Accepted (event id, deliveries_created)
    else key seen before
        A->>P: SELECT existing event
        A->>P: COMMIT
        A-->>C: 200 same request / 409 different request
    end
```

The event and its deliveries commit together, so an event can never exist without its
deliveries. This is the transactional-outbox idea. The unique constraint makes concurrent
duplicates safe: of 50 identical requests sent at the same moment, exactly one creates the
event (`TestIngestConcurrentDuplicates`).

## Delivering

```mermaid
stateDiagram-v2
    [*] --> pending: event accepted
    pending --> in_flight: worker claims (lease, attempt_count + 1)
    in_flight --> succeeded: 2xx
    in_flight --> pending: failure, attempts left (backoff, Retry-After)
    in_flight --> dead: failure, no attempts left
    in_flight --> pending: lease expired (reaper)
    in_flight --> dead: lease expired on the last attempt (reaper)
    pending --> dead: endpoint deleted
    succeeded --> pending: manual replay
    dead --> pending: manual replay
```

1. **Claim.** One statement selects due rows with `FOR UPDATE SKIP LOCKED`, marks them
   `in_flight` with a lease (`locked_until`, `locked_by`) and increments `attempt_count`.
   Concurrent workers never receive the same row (`TestConcurrentClaimsNeverOverlap`,
   `TestManyWorkersDeliverEachDeliveryExactlyOnce`). A worker claims only as many rows as it
   has free slots, so a claimed delivery never waits idle while its lease runs down.
2. **Send.** The body is `{id, type, created_at, data}`. It carries Standard Webhooks headers,
   with one signature per active secret during a rotation
   (`TestProcessSignsWithEveryActiveSecretDuringRotation`). Redirects are not followed, the
   per-project timeout applies, and the dialer refuses private addresses (see Security).
3. **Complete.** One transaction records the attempt and moves the delivery on. The update
   only applies if this worker still holds the lease, so a worker presumed dead cannot
   overwrite its successor (`TestLateResultFromAnExpiredLeaseIsDiscarded`).
4. **Reap.** Every worker periodically returns rows whose lease expired to `pending`, or to
   `dead` if that was the last attempt (`TestCrashedWorkerDeliveryIsRecovered`,
   `TestCrashOnTheLastAttemptEndsDead`).

The retry delay is a pure function, `domain.RetryPolicy.Delay`: 5s, 30s, 2m, 10m, 1h, 6h, 24h,
±20% jitter, capped at 24h. A `Retry-After` header can lengthen a delay but never shorten it
(`TestRetryPolicyDelay`, `TestRetryAfterIsHonoured`).

## Guarantees

- **At-least-once.** If a worker dies after the receiver processed a request but before the
  result was saved, the delivery is sent again. Receivers deduplicate on `webhook-id`
  (ADR-0003). The crash benchmark in `docs/benchmarks.md` shows this happening.
- **No ordering guarantee**, even for one endpoint.
- **Nothing is lost** once the API answers 202: the event and its deliveries are committed,
  and every path out of `in_flight` is covered (completion, reaper, replay).

## Failure modes and the tests that prove them

| Failure | Behaviour | Test |
|---|---|---|
| Worker killed mid-delivery | Lease expires, reaper requeues, delivered once by another worker | `TestCrashedWorkerDeliveryIsRecovered`, crash benchmark |
| Worker killed on the last attempt | Ends `dead` with a lease-expired error | `TestCrashOnTheLastAttemptEndsDead` |
| Late result from an expired lease | Attempt recorded, delivery state not overwritten | `TestLateResultFromAnExpiredLeaseIsDiscarded` |
| SIGTERM | Stops claiming, finishes in-flight work, exits cleanly | `TestGracefulShutdownFinishesInFlightDeliveries` |
| SIGTERM, delivery hangs past the deadline | Abandoned without a record; the reaper retries it | `TestShutdownTimeoutLeavesTheDeliveryForTheReaper` |
| Receiver returns 500 N times, then 200 | N retries, then success | `TestFlakyReceiverIsRetriedUntilItSucceeds` |
| Receiver always fails | `dead` after max attempts; replay works | `TestPermanentFailureEndsDeadAndCanBeReplayed` |
| 429 with Retry-After | Waits at least as long as asked | `TestRetryAfterIsHonoured` |
| Receiver hangs | Timeout recorded as a failed attempt | `TestTimeoutIsAFailedAttempt` |
| Receiver redirects | Failure; redirect not followed | `TestRedirectIsNotFollowed` |
| Endpoint disabled or deleted after ingestion | Nothing is sent | `TestDeletedAndDisabledEndpointsReceiveNothing` |
| URL resolves to a private address | Blocked at connect time | `TestWorkerBlocksPrivateAddressesAtConnectTime` |
| Same Idempotency-Key, concurrently | One event, one set of deliveries | `TestIngestConcurrentDuplicates` |
| Same key, different request | 409 | `TestIngestIdempotency` |
| Cross-project access | 404 everywhere | `TestTenantIsolation`, `TestEndpointTenantIsolation`, `TestEventAndDeliveryTenantIsolation` |
| Old data | Purged per project, never while a delivery is active | `TestRetentionDeletesOnlyExpiredFinishedEvents` |

These were also checked by mutation: 15 rules (SKIP LOCKED, the lease check, the reaper,
`ON CONFLICT`, Retry-After, the dial-time IP check and others) were broken on purpose, one
at a time, and each break made at least one of these tests fail.

## Security

Summarised here; see `docs/threat-model.md` for the full threat model.

- API keys are 32 random bytes, stored as SHA-256 hashes, revocable. Passwords use Argon2id.
  Session JWTs pin HS256.
- Every query is scoped by `project_id`. Another tenant's resource is reported as `404`, never
  `403`, so IDs cannot be probed across tenants.
- Endpoint secrets are encrypted with AES-256-GCM. The endpoint ID is bound in as
  authenticated data, so a ciphertext copied to another row fails to decrypt
  (`TestSecretsAreEncryptedAndBoundToTheirEndpoint`).
- SSRF is checked twice: when the URL is registered (DNS resolved, any blocked address
  refused) and in the dialer's `Control` hook on every connection. The second check defeats
  DNS rebinding. Proxy environment variables are ignored so the check sees the real
  destination.

## Observability

Each process serves Prometheus metrics on an internal port (ADR-0008): the API on `:9101`, the
worker on `:9102`. Logs are structured (`log/slog`) and carry `request_id`, `delivery_id`,
`event_id` and `attempt`. See `docs/operations.md` for the metrics, alerts and runbook.

## What would change at 100× scale

- **Polling.** Idle workers poll every `WORKER_POLL_INTERVAL`, which puts a floor under
  latency at low load (see the benchmarks). Postgres `LISTEN/NOTIFY` on ingestion would wake
  workers immediately.
- **Table growth.** `deliveries` and `delivery_attempts` grow fastest. The next step is
  monthly partitioning by `created_at`, so retention drops partitions instead of deleting rows.
- **Hot or slow endpoints.** One slow endpoint can occupy many worker slots. Per-endpoint
  concurrency caps and a circuit breaker (auto-disable after sustained failure) are the planned
  stretch items. `consecutive_failures` is already tracked.
- **The queue itself.** Postgres comfortably handles thousands of deliveries per second with
  `SKIP LOCKED`. Beyond that, keep Postgres as the source of truth and move dispatch to a broker
  (SQS, NATS, Kafka). That is the point where the trade-off in ADR-0001 flips.
