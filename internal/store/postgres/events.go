package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// EventStore persists events and creates their deliveries.
type EventStore struct{ db DB }

// NewEventStore creates an EventStore.
func NewEventStore(db DB) *EventStore { return &EventStore{db: db} }

const eventColumns = `id, project_id, event_type, payload, idempotency_key, request_hash, created_at`

func scanEvent(row pgx.Row) (*domain.Event, error) {
	var e domain.Event
	err := row.Scan(&e.ID, &e.ProjectID, &e.Type, &e.Payload, &e.IdempotencyKey, &e.RequestHash, &e.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// Ingest inserts the event and one pending delivery per matching endpoint in a
// single transaction, so an event can never exist without its deliveries.
//
// Idempotency rests on the UNIQUE (project_id, idempotency_key) constraint:
// INSERT ... ON CONFLICT DO NOTHING means two concurrent requests with the
// same key cannot both insert. The loser waits for the winner's transaction,
// then sees the existing row and returns it unchanged.
func (s *EventStore) Ingest(ctx context.Context, ev *domain.Event, onlyEndpointID string) (*domain.IngestOutcome, error) {
	out := &domain.IngestOutcome{}
	err := inTx(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx,
			`INSERT INTO events (id, project_id, event_type, payload, idempotency_key, request_hash)
			 VALUES ($1, $2, $3, $4, $5, $6)
			 ON CONFLICT (project_id, idempotency_key) DO NOTHING
			 RETURNING created_at`,
			ev.ID, ev.ProjectID, ev.Type, ev.Payload, ev.IdempotencyKey, ev.RequestHash).Scan(&ev.CreatedAt)

		if err == nil { // we inserted it: create the deliveries
			ids, err := fanOut(ctx, tx, ev, onlyEndpointID)
			if err != nil {
				return err
			}
			out.Event, out.Created, out.DeliveryIDs, out.DeliveryCount = *ev, true, ids, len(ids)
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return mapErr(err)
		}

		// Conflict: the key was used before. Return what is already stored.
		existing, err := scanEvent(tx.QueryRow(ctx,
			`SELECT `+eventColumns+` FROM events WHERE project_id = $1 AND idempotency_key = $2`,
			ev.ProjectID, ev.IdempotencyKey))
		if err != nil {
			return mapErr(err)
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM deliveries WHERE event_id = $1`, existing.ID).Scan(&n); err != nil {
			return mapErr(err)
		}
		out.Event, out.DeliveryCount = *existing, n
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// fanOut creates one pending delivery for each active endpoint that wants the
// event, and returns the new delivery IDs. With onlyEndpointID set it targets
// that single endpoint (if it is active) regardless of its event filter.
func fanOut(ctx context.Context, tx pgx.Tx, ev *domain.Event, onlyEndpointID string) ([]string, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if onlyEndpointID != "" {
		rows, err = tx.Query(ctx,
			`SELECT id FROM endpoints
			 WHERE id = $1 AND project_id = $2 AND status = 'active' AND deleted_at IS NULL`,
			onlyEndpointID, ev.ProjectID)
	} else {
		rows, err = tx.Query(ctx,
			`SELECT id FROM endpoints
			 WHERE project_id = $1 AND status = 'active' AND deleted_at IS NULL
			   AND ('*' = ANY(event_types) OR $2 = ANY(event_types))
			 ORDER BY id`, ev.ProjectID, ev.Type)
	}
	if err != nil {
		return nil, fmt.Errorf("find endpoints: %w", err)
	}
	// CollectRows closes rows, which must happen before the next statement
	// runs on this transaction's connection.
	endpointIDs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read endpoints: %w", err)
	}
	if len(endpointIDs) == 0 {
		return nil, nil
	}

	deliveryIDs := make([]string, len(endpointIDs))
	for i := range deliveryIDs {
		deliveryIDs[i] = domain.NewID(domain.PrefixDelivery)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO deliveries (id, event_id, endpoint_id, project_id, status, next_attempt_at)
		 SELECT t.id, $1, t.endpoint_id, $2, 'pending', now()
		 FROM unnest($3::text[], $4::text[]) AS t(id, endpoint_id)`,
		ev.ID, ev.ProjectID, deliveryIDs, endpointIDs)
	if err != nil {
		return nil, fmt.Errorf("create deliveries: %w", mapErr(err))
	}
	return deliveryIDs, nil
}

// Get returns an event of the project.
func (s *EventStore) Get(ctx context.Context, projectID, id string) (*domain.Event, error) {
	e, err := scanEvent(s.db.QueryRow(ctx,
		`SELECT `+eventColumns+` FROM events WHERE id = $1 AND project_id = $2`, id, projectID))
	if err != nil {
		return nil, mapErr(err)
	}
	return e, nil
}

// List returns up to limit events, newest first, with IDs below afterID.
func (s *EventStore) List(ctx context.Context, projectID string, f domain.EventFilter, afterID string, limit int) ([]domain.Event, error) {
	rows, err := s.db.Query(ctx,
		`SELECT `+eventColumns+` FROM events
		 WHERE project_id = $1
		   AND ($2 = '' OR event_type = $2)
		   AND ($3::timestamptz IS NULL OR created_at >= $3)
		   AND ($4::timestamptz IS NULL OR created_at <  $4)
		   AND ($5 = '' OR id < $5)
		 ORDER BY id DESC LIMIT $6`,
		projectID, f.EventType, f.CreatedAfter, f.CreatedBefore, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()

	out := []domain.Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// Replay creates new deliveries for every active endpoint that matches the
// event today, whatever happened to earlier deliveries.
func (s *EventStore) Replay(ctx context.Context, projectID, eventID string) (int, error) {
	var n int
	err := inTx(ctx, s.db, func(tx pgx.Tx) error {
		ev, err := scanEvent(tx.QueryRow(ctx,
			`SELECT `+eventColumns+` FROM events WHERE id = $1 AND project_id = $2`, eventID, projectID))
		if err != nil {
			return mapErr(err)
		}
		ids, err := fanOut(ctx, tx, ev, "")
		n = len(ids)
		return err
	})
	return n, err
}
