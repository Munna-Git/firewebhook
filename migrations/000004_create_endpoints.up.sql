CREATE TABLE endpoints (
    id                   text PRIMARY KEY,
    project_id           text        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    url                  text        NOT NULL CHECK (char_length(url) <= 2048),
    description          text        NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
    -- Event types this endpoint receives; '*' means all.
    event_types          text[]      NOT NULL CHECK (cardinality(event_types) BETWEEN 1 AND 50),
    status               text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    consecutive_failures integer     NOT NULL DEFAULT 0 CHECK (consecutive_failures >= 0),
    disabled_reason      text,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    -- Soft delete: keeps delivery history readable after an endpoint is removed.
    deleted_at           timestamptz
);

CREATE INDEX endpoints_project_idx ON endpoints (project_id, id DESC) WHERE deleted_at IS NULL;
