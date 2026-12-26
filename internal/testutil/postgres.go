// Package testutil holds helpers shared by tests.
package testutil

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//nolint:gosec // G101: the local docker compose test database, not a real credential
const defaultTestURL = "postgres://firewebhook:firewebhook@localhost:5432/firewebhook?sslmode=disable"

// NewDB creates a brand-new, empty-but-migrated database for one test and
// returns a pool connected to it. The database is dropped when the test ends,
// so tests never see each other's data and can run in parallel across
// packages.
//
// It connects with TEST_DATABASE_URL, then DATABASE_URL, then the docker
// compose defaults. The role needs CREATEDB (the compose user has it). Start
// Postgres with `make db-up`.
func NewDB(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()

	base := firstNonEmpty(os.Getenv("TEST_DATABASE_URL"), os.Getenv("DATABASE_URL"), defaultTestURL)
	cfg, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatalf("testutil: cannot parse database URL: %v", err)
	}

	admin, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
	if err != nil {
		t.Fatalf("testutil: cannot reach Postgres at %s:%d: %v\nStart it with `make db-up`.",
			cfg.ConnConfig.Host, cfg.ConnConfig.Port, err)
	}

	name := "fw_test_" + randomHex(6)
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("testutil: cannot create test database (does the role have CREATEDB?): %v", err)
	}

	poolCfg, _ := pgxpool.ParseConfig(base)
	poolCfg.ConnConfig.Database = name
	poolCfg.MaxConns = 16
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("testutil: cannot connect to test database: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		dropCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(dropCtx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)")
		_ = admin.Close(dropCtx)
	})

	migrate(t, pool)
	return pool
}

// migrate applies every migrations/*.up.sql file in order.
func migrate(t testing.TB, pool *pgxpool.Pool) {
	t.Helper()

	_, thisFile, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(thisFile), "..", "..", "migrations")
	files, err := filepath.Glob(filepath.Join(dir, "*.up.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("testutil: no migrations found in %s (err=%v)", dir, err)
	}
	sort.Strings(files)

	for _, f := range files {
		sql, err := os.ReadFile(f) //nolint:gosec // test helper reads the repo's own migrations
		if err != nil {
			t.Fatalf("testutil: read %s: %v", f, err)
		}
		// Simple protocol allows several statements in one Exec.
		if _, err := pool.Exec(context.Background(), string(sql), pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("testutil: apply %s: %v", filepath.Base(f), err)
		}
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
