package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Munna-Git/firewebhook/internal/app"
	"github.com/Munna-Git/firewebhook/internal/domain"
)

// DeliveryStore persists deliveries and attempts. It serves two callers: the
// HTTP API (list, get, replay) and the worker (claim, complete, reap).
type DeliveryStore struct{ db DB }

// NewDeliveryStore creates a DeliveryStore.
func NewDeliveryStore(db DB) *DeliveryStore { return &DeliveryStore{db: db} }

const deliveryColumns = `id, event_id, endpoint_id, project_id, status, attempt_count,
	next_attempt_at, last_error, created_at`

func scanDelivery(row pgx.Row) (*domain.Delivery, error) {
	var d domain.Delivery
	err := row.Scan(&d.ID, &d.EventID, &d.EndpointID, &d.ProjectID, &d.Status, &d.AttemptCount,
		&d.NextAttemptAt, &d.LastError, &d.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// ---- API side ----

// List returns up to limit deliveries, newest first, with IDs below afterID.
func (s *DeliveryStore) List(ctx context.Context, projectID string, f domain.DeliveryFilter, afterID string, limit int) ([]domain.Delivery, error) {
	rows, err := s.db.Query(ctx,
		`SELECT `+deliveryColumns+` FROM deliveries
		 WHERE project_id = $1
		   AND ($2 = '' OR status = $2)
		   AND ($3 = '' OR endpoint_id = $3)
		   AND ($4 = '' OR event_id = $4)
		   AND ($5::timestamptz IS NULL OR created_at >= $5)
		   AND ($6::timestamptz IS NULL OR created_at <  $6)
		   AND ($7 = '' OR id < $7)
		 ORDER BY id DESC LIMIT $8`,
		projectID, string(f.Status), f.EndpointID, f.EventID, f.CreatedAfter, f.CreatedBefore, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list deliveries: %w", err)
	}
	defer rows.Close()

	out := []domain.Delivery{}
	for rows.Next() {
		d, err := scanDelivery(rows)
		if err != nil {
			return nil, fmt.Errorf("scan delivery: %w", err)
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// Get returns a delivery of the project.
func (s *DeliveryStore) Get(ctx context.Context, projectID, id string) (*domain.Delivery, error) {
	d, err := scanDelivery(s.db.QueryRow(ctx,
		`SELECT `+deliveryColumns+` FROM deliveries WHERE id = $1 AND project_id = $2`, id, projectID))
	if err != nil {
		return nil, mapErr(err)
	}
	return d, nil
}

// Attempts returns a delivery's attempts, oldest first.
func (s *DeliveryStore) Attempts(ctx context.Context, deliveryID string) ([]domain.Attempt, error) {
	rows, err := s.db.Query(ctx,
		`SELECT id, delivery_id, attempt_number, started_at, duration_ms,
		        response_status, response_body_snippet, error
		 FROM delivery_attempts WHERE delivery_id = $1 ORDER BY started_at, id`, deliveryID)
	if err != nil {
		return nil, fmt.Errorf("list attempts: %w", err)
	}
	defer rows.Close()

	out := []domain.Attempt{}
	for rows.Next() {
		var a domain.Attempt
		if err := rows.Scan(&a.ID, &a.DeliveryID, &a.Number, &a.StartedAt, &a.DurationMS,
			&a.ResponseStatus, &a.ResponseBodySnippet, &a.Error); err != nil {
			return nil, fmt.Errorf("scan attempt: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Replay puts a finished delivery back in the queue for an immediate attempt.
// Only succeeded and dead deliveries can be replayed, and only while the
// endpoint is still active. The attempt history is kept; the retry chain (and
// so the backoff) starts over.
func (s *DeliveryStore) Replay(ctx context.Context, projectID, id string) (*domain.Delivery, error) {
	var d *domain.Delivery
	err := inTx(ctx, s.db, func(tx pgx.Tx) error {
		var (
			status          domain.DeliveryStatus
			endpointStatus  domain.EndpointStatus
			endpointDeleted bool
		)
		// Lock the delivery so a worker cannot claim it while we decide.
		err := tx.QueryRow(ctx,
			`SELECT d.status, ep.status, ep.deleted_at IS NOT NULL
			 FROM deliveries d JOIN endpoints ep ON ep.id = d.endpoint_id
			 WHERE d.id = $1 AND d.project_id = $2
			 FOR UPDATE OF d`, id, projectID).Scan(&status, &endpointStatus, &endpointDeleted)
		if err != nil {
			return mapErr(err)
		}
		if status == domain.DeliveryPending || status == domain.DeliveryInFlight {
			return domain.ErrNotReplayable
		}
		if endpointDeleted || endpointStatus != domain.EndpointActive {
			return domain.ErrEndpointDisabled
		}

		d, err = scanDelivery(tx.QueryRow(ctx,
			`UPDATE deliveries
			 SET status = 'pending', next_attempt_at = now(), attempt_count = 0,
			     locked_until = NULL, locked_by = NULL, last_error = NULL, updated_at = now()
			 WHERE id = $1
			 RETURNING `+deliveryColumns, id))
		return mapErr(err)
	})
	if err != nil {
		return nil, err
	}
	return d, nil
}

// ---- worker side ----

// Claim leases up to limit due deliveries to workerID and returns everything
// needed to send them. The claim is one atomic statement:
//
//   - FOR UPDATE SKIP LOCKED lets many workers pull from the same table
//     without ever receiving the same row: a row locked by another worker's
//     claim is skipped rather than waited for.
//   - The row becomes in_flight with a lease (locked_until). If the worker dies
//     the lease runs out and ReapExpired returns the row to the queue.
//   - attempt_count is incremented here, so an attempt that crashes the worker
//     still counts, and a poison delivery cannot be retried forever.
func (s *DeliveryStore) Claim(ctx context.Context, workerID string, lease time.Duration, limit int) ([]domain.ClaimedDelivery, error) {
	rows, err := s.db.Query(ctx,
		`WITH due AS (
		     SELECT id FROM deliveries
		     WHERE status = 'pending' AND next_attempt_at <= now()
		     ORDER BY next_attempt_at
		     LIMIT $3
		     FOR UPDATE SKIP LOCKED
		 ), claimed AS (
		     UPDATE deliveries d
		     SET status = 'in_flight',
		         locked_by = $1,
		         locked_until = now() + make_interval(secs => $2),
		         attempt_count = d.attempt_count + 1,
		         next_attempt_at = NULL,
		         updated_at = now()
		     FROM due WHERE d.id = due.id
		     RETURNING d.id, d.event_id, d.endpoint_id, d.project_id, d.attempt_count
		 )
		 SELECT c.id, c.event_id, c.endpoint_id, c.project_id, c.attempt_count,
		        ev.event_type, ev.payload, ev.created_at,
		        ep.url, ep.status, ep.deleted_at IS NOT NULL,
		        p.settings
		 FROM claimed c
		 JOIN events    ev ON ev.id = c.event_id
		 JOIN endpoints ep ON ep.id = c.endpoint_id
		 JOIN projects  p  ON p.id  = c.project_id`,
		workerID, lease.Seconds(), limit)
	if err != nil {
		return nil, fmt.Errorf("claim deliveries: %w", err)
	}
	defer rows.Close()

	var out []domain.ClaimedDelivery
	for rows.Next() {
		var d domain.ClaimedDelivery
		if err := rows.Scan(&d.DeliveryID, &d.EventID, &d.EndpointID, &d.ProjectID, &d.AttemptCount,
			&d.EventType, &d.Payload, &d.EventCreatedAt,
			&d.EndpointURL, &d.EndpointStatus, &d.EndpointDeleted, &d.Settings); err != nil {
			return nil, fmt.Errorf("scan claimed delivery: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Complete records the outcome of a claimed delivery in one transaction.
//
// The attempt (if any) is always inserted, because the request really was
// made. The delivery itself is only updated if this worker still owns the
// claim: the WHERE clause matches on status, worker and attempt number, so if
// the lease expired and another worker took over, this late result changes
// nothing (applied is false).
func (s *DeliveryStore) Complete(ctx context.Context, c domain.Completion) (bool, error) {
	applied := false
	err := inTx(ctx, s.db, func(tx pgx.Tx) error {
		if a := c.Attempt; a != nil {
			_, err := tx.Exec(ctx,
				`INSERT INTO delivery_attempts
				   (id, delivery_id, attempt_number, started_at, duration_ms,
				    response_status, response_body_snippet, error)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
				a.ID, a.DeliveryID, a.Number, a.StartedAt, a.DurationMS,
				a.ResponseStatus, a.ResponseBodySnippet, a.Error)
			if err != nil {
				return fmt.Errorf("record attempt: %w", err)
			}
		}

		tag, err := tx.Exec(ctx,
			`UPDATE deliveries
			 SET status = $3::text,
			     next_attempt_at = CASE WHEN $3::text = 'pending'
			                            THEN now() + make_interval(secs => $4::double precision) END,
			     locked_until = NULL, locked_by = NULL,
			     last_error = $5, updated_at = now()
			 WHERE id = $1 AND status = 'in_flight' AND locked_by = $2 AND attempt_count = $6`,
			c.DeliveryID, c.WorkerID, string(c.Status), c.RetryDelay.Seconds(), c.LastError, c.AttemptCount)
		if err != nil {
			return fmt.Errorf("update delivery: %w", err)
		}
		applied = tag.RowsAffected() == 1

		// Track the endpoint's health, but only for results we own and only
		// when a request was actually made.
		if applied && c.Attempt != nil {
			if c.Status == domain.DeliverySucceeded {
				_, err = tx.Exec(ctx,
					`UPDATE endpoints SET consecutive_failures = 0
					 WHERE id = $1 AND consecutive_failures <> 0`, c.EndpointID)
			} else {
				_, err = tx.Exec(ctx,
					`UPDATE endpoints SET consecutive_failures = consecutive_failures + 1
					 WHERE id = $1`, c.EndpointID)
			}
			if err != nil {
				return fmt.Errorf("update endpoint health: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return applied, nil
}

// ReapExpired finds in-flight deliveries whose lease has run out (the worker
// that claimed them died or hung) and returns them to the queue for an
// immediate retry, or to dead if they have already used all their attempts.
func (s *DeliveryStore) ReapExpired(ctx context.Context) (app.ReapResult, error) {
	rows, err := s.db.Query(ctx,
		`WITH expired AS (
		     SELECT d.id, d.attempt_count >= (p.settings->>'max_attempts')::int AS exhausted
		     FROM deliveries d JOIN projects p ON p.id = d.project_id
		     WHERE d.status = 'in_flight' AND d.locked_until < now()
		     FOR UPDATE OF d SKIP LOCKED
		 )
		 UPDATE deliveries d
		 SET status = CASE WHEN e.exhausted THEN 'dead' ELSE 'pending' END,
		     next_attempt_at = CASE WHEN e.exhausted THEN NULL ELSE now() END,
		     locked_until = NULL, locked_by = NULL,
		     last_error = 'worker stopped before finishing this delivery (lease expired)',
		     updated_at = now()
		 FROM expired e WHERE d.id = e.id
		 RETURNING d.status`)
	if err != nil {
		return app.ReapResult{}, fmt.Errorf("reap expired deliveries: %w", err)
	}
	defer rows.Close()

	var res app.ReapResult
	for rows.Next() {
		var status string
		if err := rows.Scan(&status); err != nil {
			return res, err
		}
		if status == string(domain.DeliveryDead) {
			res.DeadLettered++
		} else {
			res.Requeued++
		}
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	return res, nil
}

// QueueStats reads the queue's current state for monitoring. Only pending and
// in-flight rows are touched, and both are covered by partial indexes, so this
// stays cheap however many finished deliveries the table holds.
func (s *DeliveryStore) QueueStats(ctx context.Context) (domain.QueueStats, error) {
	var (
		st         domain.QueueStats
		oldestSecs float64
	)
	err := s.db.QueryRow(ctx,
		`SELECT count(*) FILTER (WHERE status = 'pending'),
		        count(*) FILTER (WHERE status = 'pending' AND next_attempt_at <= now()),
		        count(*) FILTER (WHERE status = 'in_flight'),
		        COALESCE(EXTRACT(EPOCH FROM now() - min(next_attempt_at)
		                 FILTER (WHERE status = 'pending' AND next_attempt_at <= now())), 0)::float8
		 FROM deliveries
		 WHERE status IN ('pending', 'in_flight')`).Scan(&st.Pending, &st.Due, &st.InFlight, &oldestSecs)
	if err != nil {
		return st, fmt.Errorf("queue stats: %w", err)
	}
	st.OldestDueAge = time.Duration(oldestSecs * float64(time.Second))
	return st, nil
}
