# Operations

How to run, watch and troubleshoot FireWebhook. To set up production, see
`docs/deployment.md`; its "Day-to-day operations" section covers logs, rollbacks, backups and
restores on the server.

## Processes and ports

| Process | Port | Purpose | Expose publicly? |
|---|---|---|---|
| `web` | 3001 | Dashboard (Next.js); calls the API at `API_URL` | Yes, behind TLS |
| `api` | 8080 (`HTTP_ADDR`) | Public REST API, `/healthz`, `/readyz` | Yes, behind TLS |
| `api` | 9101 (`API_METRICS_ADDR`) | Prometheus `/metrics`, `/healthz` | **No** |
| `worker` | 9102 (`WORKER_METRICS_ADDR`) | Prometheus `/metrics`, `/healthz` | **No** |

Run as many API and worker instances as you like. They coordinate only through PostgreSQL.

- `/healthz` checks that the process is alive.
- `/readyz` (API only) also checks the database. Use it as the load balancer's health check.

## Dashboard settings

Set these on the `web` process (see `web/.env.example`):

| Setting | Default | Meaning |
|---|---|---|
| `API_URL` | `http://localhost:8080` | Where the Next.js server reaches the API. Browsers never use it. |
| `FORWARD_CLIENT_IP` | `false` | Pass the browser's IP to the API's per-IP login limit. Only behind a proxy that overwrites `X-Forwarded-For`; then also list the dashboard server in the API's `TRUSTED_PROXIES`. |
| `COOKIE_SECURE` | auto | Force the Secure flag on the session cookie. Normally it is set automatically when served over HTTPS. |

## Local monitoring stack

```bash
make up-observability      # db + api + worker + receiver + Prometheus + Grafana, in containers
```

- Grafana: http://localhost:3000. The **FireWebhook** dashboard is preloaded; anonymous users
  can view it, and the admin login is admin / admin (local use only).
- Prometheus: http://localhost:9090. See Status → Targets and the Alerts page.

To watch traffic flow, send events to an endpoint on the compose receiver (for example
`http://receiver:9000/flaky/2`), or run the load test.

## Metrics

All names start with `firewebhook_`.

| Metric | Type | Meaning |
|---|---|---|
| `http_requests_total{method,route,status}` | counter | API requests by route pattern and status code |
| `http_request_duration_seconds{method,route}` | histogram | API latency |
| `events_ingested_total{result}` | counter | Events accepted; `result` is `created` or `duplicate` (repeated Idempotency-Key) |
| `deliveries_processed_total{outcome}` | counter | Per worker: `succeeded`, `retry`, `dead`, `abandoned` (shutdown or database error; the reaper retries it), `lease_lost` |
| `delivery_attempt_duration_seconds{result}` | histogram | How long customer endpoints take to answer |
| `worker_in_flight_deliveries` | gauge | Deliveries a worker is sending right now |
| `deliveries_reaped_total{result}` | counter | Deliveries recovered from stopped workers (`requeued` or `dead`) |
| `claim_errors_total` | counter | Failed claim queries |
| `retention_events_deleted_total`, `retention_errors_total` | counter | Retention job activity |
| `deliveries_pending`, `deliveries_due`, `deliveries_in_flight` | gauge | Queue state, read from the database at scrape time |
| `oldest_due_delivery_age_seconds` | gauge | How long the oldest due delivery has waited past its due time. **The single most useful health signal.** |
| `queue_stats_up` | gauge | 1 if the queue gauges could be read |

The queue gauges describe one shared queue. Every worker reports the same values, so
aggregate them with `max()`, not `sum()`.

## Alerts and what to do

Rules live in `deploy/prometheus/alerts.yml` and are unit-tested (`make check-monitoring`).

| Alert | Fires when | First things to check |
|---|---|---|
| `FireWebhookTargetDown` | A process has not been scraped for 2 min | Is the process running? Is the metrics port reachable? |
| `FireWebhookDeliveryBacklog` | The oldest due delivery is more than 5 min late, for 5 min | Are any workers running? `worker_in_flight_deliveries` at `WORKER_CONCURRENCY` on every worker means they are saturated: add workers or raise concurrency. Check `claim_errors_total` and database health. |
| `FireWebhookQueueStatsUnavailable` | Workers cannot read queue stats for 5 min | Database connectivity, `DB_MAX_CONNS`, slow queries |
| `FireWebhookDeadLetters` | More than 50 deliveries went dead in 15 min | `GET /v1/deliveries?status=dead` and group by `endpoint_id`. Usually one customer's endpoint is down; they can replay once it is fixed. |
| `FireWebhookWorkerCrashRecovery` | The reaper recovered any delivery in 15 min | A worker was killed or hung. Check restarts, OOM kills, and logs for `panic`. Expect a few duplicate deliveries (at-least-once). |
| `FireWebhookAPIErrors` | More than 5% of API requests return 5xx, for 5 min | Find `request_id` values from 500 responses in the API logs; check the database. |

## Logs

Logs are structured, one JSON object per line in production (`LOG_FORMAT=json`, the default
when `APP_ENV=prod`). Useful fields:

- API: `request_id` (also returned as the `X-Request-ID` header and in every error body),
  `route`, `status`, `duration`.
- Worker: `worker_id`, `delivery_id`, `event_id`, `project_id`, `attempt`, `status`,
  `http_status`.

To trace one webhook, search for its `event_id` (the same value receivers see as
`webhook-id`).

## Data retention

Each worker runs the retention job every `RETENTION_INTERVAL` (default 1 h; `0` disables it).
It deletes events older than their project's `retention_days` (default 30), together with
their deliveries and attempts, in batches of 500.

- An event with a pending or in-flight delivery is never deleted, however old. It is purged
  on a later run once the delivery finishes.
- Several workers can run the job at once. They skip each other's rows (`SKIP LOCKED`).
- The audit log is not purged.

## Tuning

| Setting | Default | Effect |
|---|---|---|
| `WORKER_CONCURRENCY` | 10 | Deliveries in flight per worker. Raise it for slow receivers; each slot costs a goroutine and some database connections. |
| `WORKER_POLL_INTERVAL` | 1s | How long an idle worker waits before checking again. Sets the latency floor at low load (benchmarks: about 575 ms p50 at 1 s, 70 ms at 100 ms). Shorter means more idle queries. |
| `WORKER_LEASE_DURATION` | 60s | How long a claimed delivery is reserved. Also how long a crashed worker's deliveries wait before recovery. Minimum 45 s (longer than the 30 s maximum request timeout). |
| `WORKER_REAPER_INTERVAL` | 15s | How often expired leases are checked. |
| `DB_MAX_CONNS` | 20 | Pool size per process. Keep the total across all processes below Postgres's `max_connections`. |
| `RATE_LIMIT_RPS` | 50 | Per-project API rate limit, per API instance. `0` disables it (load tests). |

## Shutting down

Both processes handle SIGTERM:

- The **API** stops accepting connections and finishes in-flight requests within
  `SHUTDOWN_TIMEOUT`.
- The **worker** stops claiming, lets in-flight deliveries finish within `SHUTDOWN_TIMEOUT`,
  then exits. Anything still unfinished is not recorded and is retried once its lease expires.
  Give the container a stop grace period longer than `SHUTDOWN_TIMEOUT` (compose uses 40 s).
