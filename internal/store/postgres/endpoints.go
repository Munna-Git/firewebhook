package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// EndpointStore persists endpoints and their signing secrets. Every query is
// scoped by project_id, so a project can never reach another project's rows.
type EndpointStore struct{ db DB }

// NewEndpointStore creates an EndpointStore.
func NewEndpointStore(db DB) *EndpointStore { return &EndpointStore{db: db} }

const endpointColumns = `id, project_id, url, description, event_types, status,
	consecutive_failures, disabled_reason, created_at, updated_at`

func scanEndpoint(row pgx.Row) (*domain.Endpoint, error) {
	var e domain.Endpoint
	err := row.Scan(&e.ID, &e.ProjectID, &e.URL, &e.Description, &e.EventTypes, &e.Status,
		&e.ConsecutiveFailures, &e.DisabledReason, &e.CreatedAt, &e.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// Create inserts the endpoint and its first secret atomically.
func (s *EndpointStore) Create(ctx context.Context, e *domain.Endpoint, sec *domain.EndpointSecret) error {
	return inTx(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx,
			`INSERT INTO endpoints (id, project_id, url, description, event_types, status)
			 VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at, updated_at`,
			e.ID, e.ProjectID, e.URL, e.Description, e.EventTypes, e.Status).
			Scan(&e.CreatedAt, &e.UpdatedAt)
		if err != nil {
			return mapErr(err)
		}
		return insertSecret(ctx, tx, sec)
	})
}

func insertSecret(ctx context.Context, db DBTX, sec *domain.EndpointSecret) error {
	err := db.QueryRow(ctx,
		`INSERT INTO endpoint_secrets (id, endpoint_id, secret_ciphertext)
		 VALUES ($1, $2, $3) RETURNING created_at`,
		sec.ID, sec.EndpointID, sec.Ciphertext).Scan(&sec.CreatedAt)
	return mapErr(err)
}

// Get returns a live (not deleted) endpoint of the project.
func (s *EndpointStore) Get(ctx context.Context, projectID, id string) (*domain.Endpoint, error) {
	e, err := scanEndpoint(s.db.QueryRow(ctx,
		`SELECT `+endpointColumns+` FROM endpoints
		 WHERE id = $1 AND project_id = $2 AND deleted_at IS NULL`, id, projectID))
	if err != nil {
		return nil, mapErr(err)
	}
	return e, nil
}

// List returns up to limit live endpoints, newest first, with IDs below
// afterID. status filters when non-empty.
func (s *EndpointStore) List(ctx context.Context, projectID string, status domain.EndpointStatus, afterID string, limit int) ([]domain.Endpoint, error) {
	rows, err := s.db.Query(ctx,
		`SELECT `+endpointColumns+` FROM endpoints
		 WHERE project_id = $1 AND deleted_at IS NULL
		   AND ($2 = '' OR status = $2) AND ($3 = '' OR id < $3)
		 ORDER BY id DESC LIMIT $4`, projectID, string(status), afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list endpoints: %w", err)
	}
	defer rows.Close()

	out := []domain.Endpoint{}
	for rows.Next() {
		e, err := scanEndpoint(rows)
		if err != nil {
			return nil, fmt.Errorf("scan endpoint: %w", err)
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// Update writes the mutable fields and refreshes UpdatedAt.
func (s *EndpointStore) Update(ctx context.Context, e *domain.Endpoint) error {
	err := s.db.QueryRow(ctx,
		`UPDATE endpoints
		 SET url = $3, description = $4, event_types = $5, status = $6,
		     consecutive_failures = $7, disabled_reason = $8, updated_at = now()
		 WHERE id = $1 AND project_id = $2 AND deleted_at IS NULL
		 RETURNING updated_at`,
		e.ID, e.ProjectID, e.URL, e.Description, e.EventTypes, e.Status,
		e.ConsecutiveFailures, e.DisabledReason).Scan(&e.UpdatedAt)
	return mapErr(err)
}

// Delete soft-deletes the endpoint (history stays readable) and moves its
// still-pending deliveries to dead, so nothing is sent to it again. A delivery
// already in flight is allowed to finish.
func (s *EndpointStore) Delete(ctx context.Context, projectID, id string) error {
	return inTx(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE endpoints SET deleted_at = now(), updated_at = now()
			 WHERE id = $1 AND project_id = $2 AND deleted_at IS NULL`, id, projectID)
		if err != nil {
			return mapErr(err)
		}
		if tag.RowsAffected() == 0 {
			return domain.ErrNotFound
		}
		_, err = tx.Exec(ctx,
			`UPDATE deliveries
			 SET status = 'dead', next_attempt_at = NULL, last_error = 'endpoint deleted', updated_at = now()
			 WHERE endpoint_id = $1 AND status = 'pending'`, id)
		return mapErr(err)
	})
}

// ActiveSecrets returns the secrets that may currently sign deliveries (the
// current one plus any rotated-out secret still inside its grace period),
// newest first.
func (s *EndpointStore) ActiveSecrets(ctx context.Context, endpointID string) ([]domain.EndpointSecret, error) {
	rows, err := s.db.Query(ctx,
		`SELECT id, endpoint_id, secret_ciphertext, created_at, expires_at
		 FROM endpoint_secrets
		 WHERE endpoint_id = $1 AND (expires_at IS NULL OR expires_at > now())
		 ORDER BY created_at DESC, id DESC`, endpointID)
	if err != nil {
		return nil, fmt.Errorf("list secrets: %w", err)
	}
	defer rows.Close()

	out := []domain.EndpointSecret{}
	for rows.Next() {
		var sec domain.EndpointSecret
		if err := rows.Scan(&sec.ID, &sec.EndpointID, &sec.Ciphertext, &sec.CreatedAt, &sec.ExpiresAt); err != nil {
			return nil, fmt.Errorf("scan secret: %w", err)
		}
		out = append(out, sec)
	}
	return out, rows.Err()
}

// RotateSecret adds next as the current secret and lets the previous current
// secret keep working for grace. It returns when that previous secret stops
// working (nil if there was none).
func (s *EndpointStore) RotateSecret(ctx context.Context, endpointID string, next *domain.EndpointSecret, grace time.Duration) (*time.Time, error) {
	var previousExpiry *time.Time
	err := inTx(ctx, s.db, func(tx pgx.Tx) error {
		// Lock the endpoint row so two concurrent rotations cannot both
		// believe they are replacing the current secret.
		var locked int
		err := tx.QueryRow(ctx,
			`SELECT 1 FROM endpoints WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, endpointID).Scan(&locked)
		if err != nil {
			return mapErr(err)
		}

		err = tx.QueryRow(ctx,
			`UPDATE endpoint_secrets SET expires_at = now() + make_interval(secs => $2)
			 WHERE endpoint_id = $1 AND expires_at IS NULL RETURNING expires_at`,
			endpointID, grace.Seconds()).Scan(&previousExpiry)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return mapErr(err)
		}
		return insertSecret(ctx, tx, next)
	})
	if err != nil {
		return nil, err
	}
	return previousExpiry, nil
}
