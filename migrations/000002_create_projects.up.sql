CREATE TABLE projects (
    id            text PRIMARY KEY,
    owner_user_id text        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name          text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    settings      jsonb       NOT NULL
        DEFAULT '{"max_attempts": 8, "timeout_seconds": 10, "retention_days": 30}',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- "My projects", newest first, keyset-paginated by id.
CREATE INDEX projects_owner_idx ON projects (owner_user_id, id DESC);
