# ADR-0004: Lease-based claiming, a reaper and fenced completion

Status: Accepted

## Context

Workers can die at any moment. A plain "mark as in progress" flag would leave a dead worker's
deliveries stuck forever. Holding a database row lock for the whole HTTP request would tie up a
connection per delivery, and the lock would vanish with the connection anyway.

## Decision

- **Lease.** Claiming sets `status = in_flight`, `locked_by = <worker id>` and
  `locked_until = now() + lease`, and increments `attempt_count`, in one statement
  (`FOR UPDATE SKIP LOCKED`). No lock is held during the HTTP request.
- **Reaper.** Every worker periodically moves rows whose lease has expired back to `pending`,
  or to `dead` if they have used all their attempts. Counting the attempt at claim time means a
  delivery that crashes workers ("poison") still runs out of attempts.
- **Fencing.** Completion updates the row only
  `WHERE status = 'in_flight' AND locked_by = $worker AND attempt_count = $attempt`. A worker
  that lost its lease cannot overwrite the new owner's result. Its attempt is still recorded,
  because it really happened.
- **Lease length.** The lease must be longer than the longest request timeout (30 s). The
  configuration rejects anything under 45 s, so a slow but healthy request never loses its lease.

## Consequences

- No delivery is stranded by a crash. In the crash benchmark, 42 leased deliveries were
  recovered when their lease expired.
- Recovery waits for the lease (45-60 s by default). That shows up as the p99 tail in the crash
  benchmark. Shorter leases recover faster but risk double sends if requests are slow.
- Several reapers can run at once safely, because they also use `SKIP LOCKED`.

## Alternatives considered

- **Session-level advisory locks**: released automatically when a connection dies, but they need
  a dedicated connection per in-flight delivery and are hard to observe.
- **Heartbeats extending the lease**: they allow short leases with long requests, at the cost of
  more writes and complexity. Not needed while requests are capped at 30 s.
