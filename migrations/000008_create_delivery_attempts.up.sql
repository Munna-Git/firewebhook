CREATE TABLE delivery_attempts (
    id                    text PRIMARY KEY,
    delivery_id           text        NOT NULL REFERENCES deliveries (id) ON DELETE CASCADE,
    -- Position within the current retry chain (restarts at 1 after a replay).
    attempt_number        integer     NOT NULL CHECK (attempt_number >= 1),
    started_at            timestamptz NOT NULL,
    duration_ms           integer     NOT NULL CHECK (duration_ms >= 0),
    response_status       integer,
    response_body_snippet text,
    error                 text
);

CREATE INDEX delivery_attempts_delivery_idx ON delivery_attempts (delivery_id, started_at);
