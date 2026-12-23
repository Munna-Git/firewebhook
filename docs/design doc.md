# FireWebhook -  Design Document

## 1. What FireWebhook does

FireWebhook is a multi-tenant webhook delivery platform. A client app sends an event to the API with an API key and an Idempotency-Key. FireWebhook stores the event and creates one delivery for each endpoint whose event-type filter matches. A separate worker process then signs each delivery (Standard Webhooks style HMAC), POSTs it to the customer's endpoint, and records every attempt. Failed deliveries are retried with exponential backoff and jitter, and honour Retry-After. Deliveries that exhaust their retries go to a dead-letter state, from which they can be replayed manually. Delivery is at-least-once, never exactly-once.

## 2. Goals
- Project and API-key management, with one owner per project
- Endpoint CRUD with event-type filters and a signing secret
- Event ingestion with idempotency keys
- Fan-out: one event creates one delivery per matching endpoint, in a single transaction
- At-least-once delivery, with a stable webhook-id so receivers can dedupe
- Lease-based job claiming, so jobs from crashed workers are recovered
- Retries with exponential backoff, jitter and Retry-After support
- Dead-letter state and manual replay
- HMAC signing (Standard Webhooks) and secret rotation
- SSRF protection, enforced at connect time
- Tenant isolation: project_id on every row and every query
- Delivery log API plus a thin dashboard
- Structured logging and Prometheus metrics
- Docker Compose, CI, and one live deployment
- Verified reliability: chaos tests and a load-test report with real numbers

## 3. Non-goals
- Kafka
- Redis
- Kubernetes
- Microservices
- Exactly-once delivery
- Per-endpoint ordering guarantees (ordering is not guaranteed)
- Billing
- Teams/RBAC (one owner per project)
- Social login

### Stretch items, to be done only after the MVP is deployed:

- Per-endpoint rate limiting and concurrency caps
- Circuit breaker / auto-disable
- Public Go SDK
- Email/Slack alerts
- Playwright tests
- Terraform for AWS
- OpenTelemetry tracing



## 4. Architecture

### 4.1 High-level flow
```
Client Application
       |
       | POST /v1/events
       | API Key + Idempotency-Key
       v
+----------------------+
|      API (Gin)       |
|                      |
| 1. Authenticate      |
| 2. Validate          |
| 3. Begin transaction |
| 4. Insert event      |
| 5. Insert deliveries |
| 6. Commit            |
+----------------------+
       |
       | HTTP 202
       | Event ID
       v
   Client Application


       PostgreSQL
       (Events + Deliveries)
              |
              v
+--------------------------+
|      Worker Pool         |
|                          |
| 1. Claim due deliveries  |
| 2. Sign request          |
| 3. POST to endpoint      |
| 4. Record attempt        |
| 5. Update delivery state |
+--------------------------+
              |
              v
       Registered Endpoint
              |
              v
       Delivery Outcome


+--------------------------+
|          Reaper          |
|                          |
| Find expired leases      |
| Return deliveries to     |
| pending state            |
+--------------------------+
```

## Key design decisions (Refer ARD's for detailed information)

- Postgres is the queue. The event and its deliveries are created in one transaction (the transactional outbox idea), so an event can never exist without its deliveries.
- At-least-once delivery. A worker can crash after the receiver processed the request but before the result was saved, so duplicates are possible.
- Leases for crash recovery. A claimed job gets locked_until. If the worker dies, the reaper returns the job to pending.
- Ordering is not guaranteed.


## Delivery rules

| Situation | Behavior |
|---|---|
| 2xx | Success |
| 3xx | Failure, redirects not followed (SSRF risk) |
| 4xx except 408, 429 | Failure, retry, recorded clearly |
| 429 or 503 with Retry-After | Next attempt = max(backoff, Retry-After), capped |
| 5xx, network error, timeout | Retry |
| Timeout | 10s default per request |

The plan also lists 410 Gone as an optional "mark endpoint for disabling" case.

- Backoff: 5s, 30s, 2m, 10m, 1h, 6h, 24h, then dead letter. That is 8 attempts, configurable per project, with ±20% jitter, implemented as a pure function.
- Stored response: the first 1 to 4 KB of the body, plus status and latency.
- Signing: headers webhook-id, webhook-timestamp, webhook-signature. The signature is HMAC-SHA256 over id.timestamp.body, base64-encoded. During rotation an endpoint holds two active secrets and the header carries both signatures.


## 5. ER diagram

```mermaid
erDiagram
    users ||--o{ projects : "owns"
    projects ||--o{ api_keys : "has"
    projects ||--o{ endpoints : "has"
    projects ||--o{ events : "has"
    projects ||--o{ deliveries : "has"
    projects ||--o{ audit_logs : "has"
    endpoints ||--o{ endpoint_secrets : "has"
    events ||--o{ deliveries : "fans out to"
    endpoints ||--o{ deliveries : "receives"
    deliveries ||--o{ delivery_attempts : "records"

    users {
        col id PK
        col email UK
        col password_hash
        col created_at
    }
    projects {
        col id PK
        col owner_user_id FK
        col name
        col settings "retry policy, timeout"
    }
    api_keys {
        col id PK
        col project_id FK
        col prefix "shown in UI"
        col key_hash "SHA-256"
        col last_used_at
        col revoked_at
    }
    endpoints {
        col id PK
        col project_id FK
        col url
        col description
        text[] event_types
        col status "active, disabled"
        col consecutive_failures
        col disabled_reason
    }
    endpoint_secrets {
        col id PK
        col endpoint_id FK
        col secret_ciphertext "AES-GCM"
        col created_at
        col expires_at "for rotation"
    }
    events {
        col id PK
        col project_id FK
        col event_type
        jsonb payload
        col idempotency_key "unique with project_id"
        col created_at
    }
    deliveries {
        col id PK
        col event_id FK
        col endpoint_id FK
        col project_id FK
        col status "pending, in_flight, succeeded, dead"
        col attempt_count
        col next_attempt_at
        col locked_until
        col locked_by
        col last_error
        col created_at
    }
    delivery_attempts {
        col id PK
        col delivery_id FK
        col attempt_number
        col started_at
        col duration_ms
        col response_status
        col response_body_snippet
        col error
    }
    audit_logs {
        col id PK
        col project_id FK
        col actor
        col action
        col target
        col created_at
    }
```
The plan only specifies column types for text[] and jsonb. I used col as a placeholder for the rest, so replace it once you write the migrations. The cardinalities are inferred from the foreign keys in the plan.

Indexes from the plan

- Partial index on deliveries (next_attempt_at) WHERE status = 'pending', for the claim query
- deliveries (project_id, created_at DESC), for the dashboard
- delivery_attempts (delivery_id)
- Unique (project_id, idempotency_key) on events

Idempotency behavior: the same key with the same payload returns the original event (200). The same key with a different payload returns 409 or 422, which is still open and should be settled in ADR-006.

Retention: a daily cleanup job deletes attempts and payloads older than N days (default 30).

## 6. Failure modes

| Failure                                                                                                                     | Expected behavior                                                                                                                         |
| --------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| Worker crashes mid-delivery                                                                                                 | Lease expires, the reaper returns the row to `pending`, the job is redelivered and nothing is lost                                        |
| Worker crashes after the receiver returned 200 but before the result was saved                                              | The delivery is repeated (duplicate). This is accepted under at-least-once, and the stable `webhook-id` lets receivers dedupe             |
| Receiver returns 500 N times, then 200                                                                                      | N retries, then success                                                                                                                   |
| Receiver returns 429 with Retry-After                                                                                       | Next attempt respects it: max(backoff, Retry-After), capped                                                                               |
| Receiver hangs past the 10s timeout                                                                                         | Timeout recorded, then retried                                                                                                            |
| Receiver always down                                                                                                        | Dead letter after max attempts; manual replay works                                                                                       |
| Receiver returns a 3xx                                                                                                      | Treated as failure, redirect not followed                                                                                                 |
| Same Idempotency-Key sent twice (including concurrently)                                                                    | One event and one set of deliveries, enforced by the unique `(project_id, idempotency_key)` constraint                                    |
| Failure between inserting the event and its deliveries                                                                      | Cannot leave a partial state, because both are in one transaction                                                                         |
| Multiple workers claim at once                                                                                              | `FOR UPDATE SKIP LOCKED` prevents two workers claiming the same row                                                                       |
| Postgres restarts briefly                                                                                                   | Worker reconnects with no crash loop                                                                                                      |
| Endpoint URL resolves to a private, loopback, link-local, multicast or unspecified IP (including IPv6 and IPv4-mapped IPv6) | Blocked and recorded. The check runs in the dialer's Control function at connect time, so DNS rebinding is covered, not just registration |
| Oversized payload                                                                                                           | Rejected by the max payload size limit (e.g. 256 KB)                                                                                      |
| Cross-project access                                                                                                        | Returns 404; every query filters by `project_id`                                                                                          |
| Replayed signed request                                                                                                     | Receivers should reject timestamps older than 5 minutes                                                                                   |
| Worker receives SIGTERM                                                                                                     | Stops claiming, lets in-flight deliveries finish within a deadline, releases the rest                                                     |
| One slow customer starving others                                                                                           | **Not solved in the MVP.** Per-endpoint concurrency caps are a stretch item, so note this as a known limitation                           |