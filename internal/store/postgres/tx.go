package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// DB is a DBTX that can also open a transaction. *pgxpool.Pool satisfies it.
// Stores that must change several tables atomically take a DB and use inTx.
type DB interface {
	DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// inTx runs fn in a transaction: commit if it returns nil, roll back if it
// returns an error or panics.
func inTx(ctx context.Context, db DB, fn func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, db, fn)
}
