CREATE TABLE users (
    id            text PRIMARY KEY,
    email         text        NOT NULL,
    password_hash text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_email_unique UNIQUE (email),
    -- The application lowercases emails; this makes the database enforce it.
    CONSTRAINT users_email_lowercase CHECK (email = lower(email))
);
