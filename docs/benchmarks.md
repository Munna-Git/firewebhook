# Benchmarks

Measured with `cmd/loadtest` against real API and worker processes. The tool starts its own
receiver, provisions a fresh account and endpoint through the public API, and sends events
concurrently. For every event it records the time from the moment the `POST` starts until
the first delivery reaches the receiver.

## Environment

All numbers below come from one small machine: **2 vCPUs**, Linux, Go 1.27, PostgreSQL 16.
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
