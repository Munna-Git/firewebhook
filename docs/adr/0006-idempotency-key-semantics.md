# ADR-0006: Idempotency keys: 200 for a repeat, 409 for a conflicting reuse

Status: Accepted (settles the open question in the design document)

## Context

Clients retry `POST /v1/events` after timeouts and network errors. Without idempotency, each
retry would create another event and another round of deliveries. The design left open whether
reusing a key with a different body should return 409 or 422.

## Decision

- `Idempotency-Key` is **required**. A missing key is a `422`.
- Keys are scoped to the project, enforced by `UNIQUE (project_id, idempotency_key)`.
- The request is reduced to a canonical form (event type plus the payload with sorted keys and
  numbers kept exactly), and its SHA-256 is stored with the event.
- **Same key, same request**: `200 OK` with the original event. Nothing new is created.
- **Same key, different request**: `409 Conflict`, code `idempotency_key_conflict`.
- Concurrency relies on `INSERT ... ON CONFLICT DO NOTHING`, not on a read-then-write check.

## Why 409 and not 422

422 means "this request is invalid", but the reused request is valid on its own. What is wrong
is a conflict with existing state on the server, which is exactly what 409 means. It also lets
clients tell "fix your payload" (422) apart from "you reused a key" (409).

## Consequences

- Retrying is always safe for clients, including concurrent retries: 50 simultaneous identical
  requests create exactly one event (`TestIngestConcurrentDuplicates`).
- Formatting and key order do not count as a different request, but any value change does.
- Keys live as long as the event (until retention deletes it). After that, a reused key creates
  a new event. That is acceptable, because retries happen within seconds or minutes.
