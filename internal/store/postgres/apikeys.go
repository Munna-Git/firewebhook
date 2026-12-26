package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// APIKeyStore persists API keys (hashes only).
type APIKeyStore struct{ db DBTX }

// NewAPIKeyStore creates an APIKeyStore.
func NewAPIKeyStore(db DBTX) *APIKeyStore { return &APIKeyStore{db: db} }

//nolint:gosec // G101 false positive: a column list, not a credential
const apiKeyColumns = `id, project_id, name, prefix, key_hash, created_at, last_used_at, revoked_at`

func scanAPIKey(row pgx.Row) (*domain.APIKey, error) {
	var k domain.APIKey
	err := row.Scan(&k.ID, &k.ProjectID, &k.Name, &k.Prefix, &k.Hash, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt)
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// Create inserts k and fills in CreatedAt.
func (s *APIKeyStore) Create(ctx context.Context, k *domain.APIKey) error {
	err := s.db.QueryRow(ctx,
		`INSERT INTO api_keys (id, project_id, name, prefix, key_hash)
		 VALUES ($1, $2, $3, $4, $5) RETURNING created_at`,
		k.ID, k.ProjectID, k.Name, k.Prefix, k.Hash).Scan(&k.CreatedAt)
	return mapErr(err)
}

// ListByProject returns up to limit keys, newest first, with IDs below afterID.
func (s *APIKeyStore) ListByProject(ctx context.Context, projectID, afterID string, limit int) ([]domain.APIKey, error) {
	rows, err := s.db.Query(ctx,
		`SELECT `+apiKeyColumns+` FROM api_keys
		 WHERE project_id = $1 AND ($2 = '' OR id < $2)
		 ORDER BY id DESC LIMIT $3`, projectID, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list api keys: %w", err)
	}
	defer rows.Close()

	out := []domain.APIKey{}
	for rows.Next() {
		k, err := scanAPIKey(rows)
		if err != nil {
			return nil, fmt.Errorf("scan api key: %w", err)
		}
		out = append(out, *k)
	}
	return out, rows.Err()
}

// Revoke marks a key revoked. Revoking an already revoked key succeeds and
// keeps the original revocation time. A key from another project is not found.
func (s *APIKeyStore) Revoke(ctx context.Context, projectID, keyID string) error {
	tag, err := s.db.Exec(ctx,
		`UPDATE api_keys SET revoked_at = COALESCE(revoked_at, now())
		 WHERE id = $1 AND project_id = $2`, keyID, projectID)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// FindActiveByHash returns the non-revoked key with this hash.
func (s *APIKeyStore) FindActiveByHash(ctx context.Context, hash []byte) (*domain.APIKey, error) {
	k, err := scanAPIKey(s.db.QueryRow(ctx,
		`SELECT `+apiKeyColumns+` FROM api_keys WHERE key_hash = $1 AND revoked_at IS NULL`, hash))
	if err != nil {
		return nil, mapErr(err)
	}
	return k, nil
}

// TouchLastUsed records usage, at most once a minute per key, so authenticating
// does not turn every request into a write.
func (s *APIKeyStore) TouchLastUsed(ctx context.Context, keyID string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE api_keys SET last_used_at = now()
		 WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, keyID)
	return err
}
