# ADR-0003: At-least-once delivery with a stable webhook-id

Status: Accepted

## Context

Between a receiver processing a request and the worker saving the result, there is always a
window. If the worker dies there (crash, OOM kill, network partition to the database), the
system cannot know whether the receiver got the request. It can either risk sending it again,
or risk never sending it. Exactly-once delivery to an arbitrary HTTP endpoint is impossible
without the receiver's cooperation.

## Decision

FireWebhook guarantees at-least-once delivery and documents it. Every request carries a
`webhook-id` header equal to the event ID. It is the same across retries, replays and
redelivery after a crash, so receivers can deduplicate. No ordering is guaranteed.

## Consequences

- No accepted event is ever silently dropped.
- Receivers must be idempotent, which is standard practice for webhooks (Stripe, GitHub and
  Svix all make the same trade-off).
- Duplicates are rare but real. In the crash benchmark, killing a worker that held 42 in-flight
  deliveries produced 20 duplicates, all with the same `webhook-id` as the first copy. Every
  event was still delivered.

## Alternatives considered

- **At-most-once** (mark as sent before sending): simpler, but loses deliveries on every crash.
  Unacceptable for payment and order events.
- **Claiming exactly-once**: would be false advertising. An honest guarantee plus a dedupe key is
  more useful.
