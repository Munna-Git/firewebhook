package postgres

import (
	"context"
	"fmt"
)

// RetentionStore deletes data older than each project's retention period.
type RetentionStore struct{ db DB }

// NewRetentionStore creates a RetentionStore.
func NewRetentionStore(db DB) *RetentionStore { return &RetentionStore{db: db} }

// PurgeBatch deletes up to limit events older than their project's
// retention_days, and returns how many it deleted. Their deliveries and
// attempts go with them (ON DELETE CASCADE).
//
// An event that still has a pending or in-flight delivery is never deleted,
// however old: deleting it would silently cancel a delivery the customer is
// still waiting for. It is purged on a later run, once its deliveries finish.
//
// Rows are locked with SKIP LOCKED, so several workers can purge at once
// without blocking each other, and a concurrent replay (which creates
// deliveries referencing the event) either waits for us or makes us skip the
// event. Deleting in batches keeps each transaction short.
func (s *RetentionStore) PurgeBatch(ctx context.Context, limit int) (int, error) {
	tag, err := s.db.Exec(ctx,
		`WITH doomed AS (
		     SELECT e.id
		     FROM events e
		     JOIN projects p ON p.id = e.project_id
		     WHERE e.created_at < now() - make_interval(days => (p.settings->>'retention_days')::int)
		       AND NOT EXISTS (
		           SELECT 1 FROM deliveries d
		           WHERE d.event_id = e.id AND d.status IN ('pending', 'in_flight'))
		     ORDER BY e.created_at
		     LIMIT $1
		     FOR UPDATE OF e SKIP LOCKED
		 )
		 DELETE FROM events e USING doomed WHERE e.id = doomed.id`, limit)
	if err != nil {
		return 0, fmt.Errorf("purge old events: %w", err)
	}
	return int(tag.RowsAffected()), nil
}
