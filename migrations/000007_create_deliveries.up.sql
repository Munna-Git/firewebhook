CREATE TABLE deliveries (
    id              text PRIMARY KEY,
    event_id        text        NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    endpoint_id     text        NOT NULL REFERENCES endpoints (id) ON DELETE CASCADE,
    project_id      text        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    status          text        NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'in_flight', 'succeeded', 'dead')),
    attempt_count   integer     NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    next_attempt_at timestamptz,
    -- Lease: set when a worker claims the row. If the worker dies, the reaper
    -- returns the row to pending once locked_until passes.
    locked_until    timestamptz,
    locked_by       text,
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT deliveries_pending_has_due_time CHECK (status <> 'pending' OR next_attempt_at IS NOT NULL),
    CONSTRAINT deliveries_in_flight_has_lease CHECK (status <> 'in_flight' OR locked_until IS NOT NULL)
);

-- The claim query: only pending rows are indexed, so the index stays small
-- no matter how many finished deliveries pile up.
CREATE INDEX deliveries_claim_idx ON deliveries (next_attempt_at) WHERE status = 'pending';
-- The reaper query.
CREATE INDEX deliveries_lease_idx ON deliveries (locked_until) WHERE status = 'in_flight';
-- Dashboard and API listings.
CREATE INDEX deliveries_project_idx ON deliveries (project_id, id DESC);
CREATE INDEX deliveries_project_status_idx ON deliveries (project_id, status, id DESC);
CREATE INDEX deliveries_event_idx ON deliveries (event_id);
CREATE INDEX deliveries_endpoint_idx ON deliveries (endpoint_id, id DESC);
