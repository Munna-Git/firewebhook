CREATE TABLE events (
    id              text PRIMARY KEY,
    project_id      text        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    event_type      text        NOT NULL CHECK (char_length(event_type) BETWEEN 1 AND 128),
    payload         jsonb       NOT NULL,
    idempotency_key text        NOT NULL CHECK (char_length(idempotency_key) BETWEEN 1 AND 255),
    -- SHA-256 of the canonical request (type + payload). Lets a retry with the
    -- same key be told apart from a different request reusing the key.
    request_hash    bytea       NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    -- The idempotency guarantee. Concurrent duplicates cannot both insert.
    CONSTRAINT events_idempotency_unique UNIQUE (project_id, idempotency_key)
);

CREATE INDEX events_project_idx ON events (project_id, id DESC);
CREATE INDEX events_project_type_idx ON events (project_id, event_type, id DESC);
