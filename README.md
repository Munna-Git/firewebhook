# FireWebhook

Reliable, signed, at-least-once webhook delivery. Go, PostgreSQL, Next.js.

> Work in progress. See `docs/design.md` for the design and `docs/openapi.yaml` for the API contract.

## What works today

- Accounts, projects and API keys (hashed, revocable), with strict tenant isolation
- Endpoints with event-type filters, encrypted signing secrets and zero-downtime rotation
- Event ingestion with idempotency keys (safe under concurrent retries) and fan-out
- A delivery worker: lease-based claiming with `FOR UPDATE SKIP LOCKED`, Standard Webhooks
  signatures, exponential backoff with jitter, `Retry-After`, dead letters and replay
- Crash recovery: a reaper returns deliveries from dead workers to the queue
- SSRF protection at registration and again at connect time (defeats DNS rebinding)
- Graceful shutdown, rate limiting, audit log, and a chaos receiver for failure testing
- Prometheus metrics on internal ports, a Grafana dashboard and tested alert rules
- A per-project data-retention job that never deletes an event with deliveries in progress
- A load-test tool with measured results, including a `kill -9` crash test (`docs/benchmarks.md`)

## Guarantees and non-goals

- **At-least-once.** A delivery can arrive more than once (for example if a worker dies after the
  receiver answered but before the result was saved). Receivers must deduplicate on `webhook-id`.
- **No ordering guarantee**, even for one endpoint.
- Not built: exactly-once delivery, Kafka/Redis, Kubernetes, teams/RBAC, billing.

## Quickstart (development)

Requirements: Go 1.26+, Docker (with Compose), make, openssl, perl.

```bash
make setup MODULE=github.com/<you>/firewebhook   # .env with generated secrets, go.mod, go mod tidy
make doctor                                       # checks your machine and repo
make db-up                                        # Postgres in Docker
make migrate-up                                   # create the tables
make check                                        # format check, vet, all tests
```

Run `make help` for every command. Re-run `make setup` whenever new files are added.

## See a delivery happen

Use three terminals. `.env` must contain `ALLOW_LOCAL_DESTINATIONS=true` (development only) so
endpoints on `localhost` are allowed.

```bash
make run-api        # terminal 1: http://localhost:8080
make run-worker     # terminal 2: the delivery worker
make run-receiver   # terminal 3: a receiver on :9000 that logs every webhook
```

Then, in a fourth terminal:

```bash
API=http://localhost:8080
TOKEN=$(curl -s $API/v1/auth/signup -d '{"email":"me@example.com","password":"a-long-enough-password"}' | sed 's/.*"token":"\([^"]*\)".*/\1/')
PROJECT=$(curl -s $API/v1/projects -H "Authorization: Bearer $TOKEN" -d '{"name":"demo"}' | sed 's/.*"id":"\([^"]*\)".*/\1/')
KEY=$(curl -s $API/v1/projects/$PROJECT/api-keys -H "Authorization: Bearer $TOKEN" -d '{"name":"dev"}' | sed 's/.*"key":"\([^"]*\)".*/\1/')

# An endpoint that fails twice, then succeeds:
curl -s $API/v1/endpoints -H "Authorization: Bearer $KEY" \
  -d '{"url":"http://localhost:9000/flaky/2","event_types":["order.completed"]}'

# Send an event:
curl -s $API/v1/events -H "Authorization: Bearer $KEY" -H "Idempotency-Key: order-1" \
  -d '{"event_type":"order.completed","payload":{"order_id":"ord_1"}}'

# Watch the retries in terminal 3, then inspect the delivery and its attempts:
curl -s "$API/v1/deliveries" -H "Authorization: Bearer $KEY"
```

Receiver paths: `/ok`, `/status/{code}`, `/flaky/{n}`, `/slow/{ms}`, `/hang`,
`/retry-after/{secs}`, `/redirect`. To check signatures, start it with
`go run ./cmd/testreceiver -secret whsec_...` using the endpoint's secret.

## Monitoring

```bash
make up-observability   # everything in containers, plus Prometheus (:9090) and Grafana (:3000)
```

Open http://localhost:3000 for the FireWebhook dashboard. Metrics are served on internal ports
(API `:9101`, worker `:9102`), never on the public API port. See `docs/operations.md` for the
metrics, alerts and runbook.

## Load test

With the API and a worker running (`.env`: `ALLOW_LOCAL_DESTINATIONS=true`, `RATE_LIMIT_RPS=0`):

```bash
make loadtest ARGS="-events 2000 -concurrency 50"
```

It reports ingest and end-to-end delivery throughput and p50/p95/p99 latency. Measured results
are in `docs/benchmarks.md`.

## Documentation

| Document | Contents |
|---|---|
| `docs/design.md` | Goals, non-goals and the original design |
| `docs/architecture.md` | Components, delivery state machine, guarantees, failure modes mapped to tests |
| `docs/adr/` | Architecture decision records (why Postgres as the queue, leases, at-least-once, ...) |
| `docs/openapi.yaml` | The API contract |
| `docs/threat-model.md` | STRIDE threat model and known gaps |
| `docs/operations.md` | Ports, metrics, alerts and what to do, retention, tuning |
| `docs/benchmarks.md` | Load and crash test results |

## Tests

- `make test`: unit tests, no database needed.
- `make test-integration` / `make test-race`: need `make db-up`. Each test creates and drops its own
  database, so tests never touch your development data.
- `make test-race` uses Go's race detector when it is available. It needs cgo and a C compiler,
  which Windows lacks by default; there it runs the tests without `-race` and says so. CI on Linux
  always uses `-race`.
