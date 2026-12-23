CREATE TABLE endpoint_secrets (
    id                text PRIMARY KEY,
    endpoint_id       text        NOT NULL REFERENCES endpoints (id) ON DELETE CASCADE,
    -- AES-256-GCM: nonce || ciphertext. Key comes from SECRETS_ENCRYPTION_KEY.
    secret_ciphertext bytea       NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    -- NULL for the current secret; set on a secret that was rotated out.
    expires_at        timestamptz
);

CREATE INDEX endpoint_secrets_endpoint_idx ON endpoint_secrets (endpoint_id, created_at DESC);
