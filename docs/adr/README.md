# Architecture Decision Records

Each record captures one significant decision: the context, what was decided, what it costs,
and what was rejected. Records are not edited after acceptance. A changed decision gets a new
record that supersedes the old one.

| # | Decision | Status |
|---|---|---|
| [0001](0001-postgres-as-the-queue.md) | PostgreSQL is the job queue (no Kafka, Redis or SQS) | Accepted |
| [0002](0002-separate-worker-process.md) | Deliveries are sent by a separate worker process | Accepted |
| [0003](0003-at-least-once-delivery.md) | At-least-once delivery with a stable `webhook-id` | Accepted |
| [0004](0004-lease-based-claiming.md) | Lease-based claiming, a reaper and fenced completion | Accepted |
| [0005](0005-standard-webhooks-signing.md) | Standard Webhooks signatures and zero-downtime rotation | Accepted |
| [0006](0006-idempotency-key-semantics.md) | Idempotency keys: 200 for a repeat, 409 for a conflicting reuse | Accepted |
| [0007](0007-ssrf-defense-at-dial-time.md) | SSRF is checked at registration and again at connect time | Accepted |
| [0008](0008-metrics-on-an-internal-port.md) | Metrics are served on an internal port, not the public API | Accepted |
| [0009](0009-dashboard-session-through-a-server-side-proxy.md) | The dashboard keeps the session token server-side (httpOnly cookie and proxy) | Accepted |
| [0010](0010-single-server-compose-deployment.md) | Deploy to one server with Docker Compose and Caddy | Accepted |
