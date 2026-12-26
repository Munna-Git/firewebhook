package postgres

import (
	"context"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// AuditStore appends to the audit log.
type AuditStore struct{ db DBTX }

// NewAuditStore creates an AuditStore.
func NewAuditStore(db DBTX) *AuditStore { return &AuditStore{db: db} }

// Record appends an entry.
func (s *AuditStore) Record(ctx context.Context, e *domain.AuditEntry) error {
	err := s.db.QueryRow(ctx,
		`INSERT INTO audit_logs (id, project_id, actor, action, target)
		 VALUES ($1, $2, $3, $4, $5) RETURNING created_at`,
		e.ID, e.ProjectID, e.Actor, e.Action, e.Target).Scan(&e.CreatedAt)
	return mapErr(err)
}
