# ADR-0002: Deliveries are sent by a separate worker process

Status: Accepted

## Context

The API could POST to customer endpoints while handling the ingestion request, or in a
goroutine after answering. Customer endpoints are slow, flaky and sometimes hostile. One
endpoint that takes 10 seconds to answer would hold an API request, a connection and a
goroutine for that long, and a crash would lose everything in memory.

## Decision

The API only stores work: it answers `202 Accepted` as soon as the event and its deliveries are
committed. A separate binary, `cmd/worker`, claims deliveries from the database and sends them.
Both binaries are built from the same module and share the domain and store packages.

## Consequences

- API latency does not depend on customer endpoints. Light-load ingestion p50 is about 1.5 ms.
- Workers scale independently of the API and can be restarted without losing work, because
  in-flight state lives in the database.
- Retries, backoff and dead letters are possible at all, because they need durable state.
- Two processes to deploy and monitor instead of one.
- Delivery is asynchronous: a 202 means "will be delivered", not "was delivered". Clients use
  the deliveries API to see the outcome.

## Alternatives considered

- **Deliver inside the request**: simplest, but couples API availability to every customer
  endpoint and has no retries.
- **Goroutine in the API process**: no durability across restarts, and delivery competes with
  the API for CPU and connections.
