package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// DBTX is what the stores need from a database handle. Both *pgxpool.Pool and
// pgx.Tx satisfy it, so the same store code runs inside or outside a
// transaction.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// PostgreSQL SQLSTATE codes we translate.
const (
	uniqueViolation     = "23505" // a UNIQUE constraint failed
	foreignKeyViolation = "23503" // a referenced row does not exist (or was just deleted)
)

// mapErr converts driver errors into domain errors.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case uniqueViolation:
			return domain.ErrConflict
		case foreignKeyViolation:
			// For example, replaying an event at the moment retention deletes it.
			return domain.ErrNotFound
		}
	}
	return err
}
