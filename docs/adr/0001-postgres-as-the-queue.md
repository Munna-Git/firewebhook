# ADR-0001: PostgreSQL is the job queue

Status: Accepted

## Context

Every accepted event becomes one delivery per matching endpoint, and workers must pick those
deliveries up reliably. The usual options are a message broker (Kafka, RabbitMQ, SQS, NATS),
Redis, or the database we already need for events, endpoints and history.

The hardest requirement is that an accepted event is never lost and never exists without its
deliveries. With a separate broker, "store the event" and "enqueue the job" are writes to two
systems. A crash between them loses the job, unless we add an outbox table and a relay process,
which is a queue in Postgres anyway.

## Decision

Deliveries are rows in PostgreSQL. The event and its deliveries are inserted in one transaction.
Workers claim due rows with `SELECT ... FOR UPDATE SKIP LOCKED`, which lets any number of workers
take disjoint rows without blocking one another. Partial indexes keep the claim and reaper
queries proportional to the number of pending and in-flight rows, not the size of the table.

## Consequences

- One stateful system to run, back up and reason about. The delivery state, the attempt history
  and the queue can never disagree.
- Exactly the transactional guarantee we want, with no outbox relay.
- Throughput is bounded by Postgres write capacity. Measured locally at roughly 650-700
  deliveries per second on 2 CPUs, everything on one machine (`docs/benchmarks.md`). That is far
  beyond this project's needs.
- Idle workers poll, which adds latency at low load. `LISTEN/NOTIFY` can remove it later.
- The `deliveries` table grows quickly and needs retention and, later, partitioning.

## Alternatives considered

- **Kafka**: high throughput and replay, but per-message retry with backoff, per-delivery state
  and dead letters must be built on top. It also adds a cluster to operate. Not justified at this
  scale.
- **Redis (lists or streams)**: fast, but durability depends on persistence settings, and the
  event-plus-job atomicity problem remains.
- **SQS**: managed and durable, but it ties local development to AWS, and the dual-write problem
  remains.

Revisit when sustained load approaches the limits of a single Postgres primary. Postgres would
then stay the source of truth, with dispatch moving to a broker.
