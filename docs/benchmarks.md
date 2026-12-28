# Benchmarks

Measured with `cmd/loadtest` against real API and worker processes. The tool starts its own
receiver, provisions a fresh account and endpoint through the public API, and sends events
concurrently. For every event it records the time from the moment the `POST` starts until
the first delivery reaches the receiver.

## Environment

Sections 1–3 come from one small machine: **2 vCPUs**, Linux, Go 1.27, PostgreSQL 16.
The API, one worker, PostgreSQL, Prometheus and the load generator all ran on it at once, so
they competed for the same two CPUs. Treat the numbers as a lower bound and as a comparison
between configurations, not as a capacity figure. Run the tool on your own machine for
numbers you can quote (see the end of this page).

Settings: `RATE_LIMIT_RPS=0` (no API rate limit), `DB_MAX_CONNS=30`, receiver answers
`204` immediately.

## 1. Burst: 2,000 events from 50 concurrent senders

All 2,000 events arrive within about 2–3 seconds, faster than one worker can deliver them, so
deliveries queue up. End-to-end latency here mostly measures time spent waiting in that queue.

| | Default worker (concurrency 10, poll 1 s) | Tuned worker (concurrency 50, poll 100 ms) |
|---|---|---|
| Accepted / delivered / missing / duplicates | 2000 / 2000 / 0 / 0 | 2000 / 2000 / 0 / 0 |
| Ingest throughput | 1,023 events/s | 800 events/s |
| API latency p50 / p95 / p99 | 42.8 / 86.4 / 152.1 ms | 58.8 / 105.2 / 134.6 ms |
| End-to-end throughput | 631 deliveries/s | 698 deliveries/s |
| End-to-end latency p50 / p95 / p99 | 1,472 / 1,600 / 1,609 ms | 602 / 788 / 812 ms |

With the tuned worker, ingest throughput drops slightly. That is expected on two CPUs: a
busier worker leaves less CPU for the API. On separate machines the two would not compete.

## 2. Light load: 300 events, one sender

No backlog, so this measures the system's own overhead.

| | Default worker (poll 1 s) | Tuned worker (poll 100 ms) |
|---|---|---|
| API latency p50 / p95 / p99 | 1.7 / 2.6 / 3.0 ms | 1.4 / 6.1 / 10.4 ms |
| End-to-end latency p50 / p95 / p99 | 575 / 688 / 695 ms | 70 / 174 / 193 ms |

At light load, latency is dominated by the poll interval: an idle worker sleeps up to
`WORKER_POLL_INTERVAL` (±20% jitter) before checking for new work. With a 1 s interval the
median is about half a second. Postgres `LISTEN/NOTIFY` would wake workers the moment an event
is committed and remove this floor. It is the first optimisation listed in
`docs/architecture.md`.

## 3. Crash test: `kill -9` a worker during the burst

Tuned worker, `WORKER_LEASE_DURATION=45s`, `WORKER_REAPER_INTERVAL=5s`. After 1.5 seconds of a
2,000-event burst, the worker was killed with `SIGKILL` (no chance to clean up), and a fresh
worker was started straight away.

| Moment | What the database showed |
|---|---|
| At the kill | 637 succeeded, 508 pending, **42 in flight** (leased to the dead worker) |
| Immediately after | The new worker took over the 508 pending deliveries and the rest of the burst |
| 45 s later | The reaper found the 42 expired leases: `requeued=42 dead_lettered=0` |
| End | **2,000 of 2,000 succeeded, 0 missing** |

| Result | Value |
|---|---|
| Delivered / missing | 2000 / 0 |
| Duplicates | 20 |
| End-to-end latency p50 / p95 / p99 | 847 ms / 1,174 ms / 45,839 ms |

What this shows:

- **Nothing was lost.** Every delivery the dead worker held was recovered once its lease ran
  out (ADR-0004).
- **The 20 duplicates are at-least-once delivery working as designed** (ADR-0003). Those
  deliveries had reached the receiver, but the worker died before saving the result, so they
  were sent again with the same `webhook-id`. A receiver that deduplicates on `webhook-id`
  processes each event exactly once.
- **The p99 tail of about 45.8 s is the lease duration.** A shorter lease would recover
  faster, but it must stay longer than the longest allowed request (30 s) so that slow but
  healthy requests are not sent twice.

## 4. Production: the live deployment, observed in Grafana

Sections 1–3 measure capacity. This section shows how the deployed system behaves under its
production settings, and how that behaviour shows up in monitoring.

**Environment.** AWS Lightsail in Mumbai (`ap-south-1`): 2 GB RAM, 2 vCPUs, Ubuntu 24.04. The
whole stack from `deploy/compose.prod.yml` shares the instance: Caddy (HTTPS), the API, one
worker, PostgreSQL, the dashboard, the demo receiver, Prometheus and Grafana. Production
settings: `RATE_LIMIT_RPS=50` per project, default worker. The load generator ran on a laptop
in India and reached the API over the public internet through HTTPS. Deliveries went to the
public demo receiver (`https://<site>/receiver/...`), so every webhook also travelled through
the URL safety checks, DNS and Caddy, like a real customer endpoint would.

**How the numbers were collected.** The load test ran with `-no-wait`, so it measured only the
API from the client side. Everything else comes from the server's Prometheus: counts are exact
counter differences over each run, and server-side percentiles are estimated from histogram
buckets (`histogram_quantile`).

### 4a. Steady load at the rate limit: 3,000 events, 20 senders

The senders try to go faster than 50 requests per second, so the API throttles them. The load
test then waits for `Retry-After` and retries with the **same** `Idempotency-Key`, as a
well-behaved client should.

| Metric | Value |
|---|---|
| Events accepted / created / duplicates | 3,000 / 3,000 / **0** |
| Requests throttled (`429`), then retried | 848 |
| Ingest throughput | **51 events/s**, at the 50/s limit for the whole 58.6 s |
| Deliveries succeeded / retried / dead | **3,000** / 0 / 0 |
| Delivery attempt latency p50 / p95 / p99 (server) | 6.4 / 22.0 / 24.8 ms |
| API latency `POST /v1/events` p50 / p95 / p99 (server) | 4.2 / 22.2 / 37.3 ms |
| API latency p50 / p95 / p99 (client, over the internet) | 82.2 / 2,204.8 / 2,340.8 ms |
| Queue peak: due / in flight | 50 / 9 |
| Oldest due delivery, worst moment | 0.97 s |
| Last delivery after the last event was sent | within about 5 s (one scrape interval) |

What this shows:

- **The rate limit, not the server, set the pace.** Ingest held at 51 events/s, and one
  worker kept up: no delivery ever waited more than about a second past its due time, and the
  queue was empty seconds after the last event.
- **Throttled retries are safe.** 848 requests were retried after a `429`, and the
  `duplicate` counter stayed at 0: the idempotency key makes a retry harmless.
- **Client latency is network plus throttling.** The API answers in about 4 ms (p50) on the
  server, while the client sees about 82 ms: the round trip and TLS from the laptop. The
  client's p95 of 2.2 s is the `Retry-After` wait of the throttled requests (848 `429`s
  across 3,000 events).
  The server-side numbers are the API's own speed.

![Grafana during the steady load test (overview)](images/prod-steady-1.png)
![Grafana during the steady load test (queue and API status codes)](images/prod-steady-2.png)

### 4b. Retries: 300 events to a receiver that fails twice

The endpoint was `/receiver/flaky/2`: the receiver answers `500` to the first two attempts of
every webhook and `200` to the third.

| Metric | Value |
|---|---|
| Events accepted / created / duplicates | 300 / 300 / 0 |
| Requests throttled (`429`), then retried | 27 |
| Delivery attempts: failed / succeeded | **600 / 300** (exactly 2 failures and 1 success per event) |
| Deliveries dead-lettered or lost | **0** |
| Per-attempt success rate in Grafana | 33.3% (1 success in 3 attempts) |
| Queue peak: pending (waiting for a retry) / due / in flight | 300 / 48 / 8 |
| Delivery attempt latency p50 / p95 / p99 (server) | 6.6 / 22.5 / 66.1 ms |
| First event sent to last delivery | 49 s |

What this shows:

- **At-least-once delivery with backoff.** Every event failed twice and was then delivered.
  The 49 s matches the default retry schedule: 5 s, then 30 s, each ±20% jitter, plus the
  4.7 s it took to send the events.
- **The success-rate panel counts attempts, not events.** 33.3% here is correct and expected;
  dead letters (0) and the backlog draining to 0 are what show nothing was lost.
- **Retries wait off the hot path.** All 300 deliveries sat in `pending` until their retry
  time, without holding a worker. At most 8 were in flight at once.

![Grafana during the retry test (delivery outcomes and success rate)](images/prod-retries-1.png)
![Grafana during the retry test (queue and worker activity)](images/prod-retries-2.png)

### Repeat it

With Prometheus and Grafana open through the SSH tunnel (`docs/deployment.md`, "Monitoring"):

```bash
go run ./cmd/loadtest -api https://<site> -receiver-url https://<site>/receiver/ok -no-wait -events 3000 -concurrency 20
go run ./cmd/loadtest -api https://<site> -receiver-url https://<site>/receiver/flaky/2 -no-wait -events 300
```

Each run creates a throwaway `loadtest-…@example.com` account and project in production.

## Reproduce on your machine

```bash
# .env: ALLOW_LOCAL_DESTINATIONS=true and RATE_LIMIT_RPS=0 (no rate limit while measuring)
make db-up && make migrate-up
make run-api                                     # terminal 1
make run-worker                                  # terminal 2
make loadtest ARGS="-events 2000 -concurrency 50 -markdown"   # terminal 3
```

For the tuned configuration, run `make run-worker WORKER_CONCURRENCY=50 WORKER_POLL_INTERVAL=100ms`.
The settings go after `make`: values set that way override `.env`, while variables set
before `make` on the command line do not. To repeat the crash test, start the load test, kill the worker process
mid-run, start a new worker, and watch the load test finish with 0 missing.
