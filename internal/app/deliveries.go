package app

import (
	"context"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// Deliveries exposes delivery history and replay.
type Deliveries struct {
	repo  DeliveryRepo
	audit AuditRepo
}

// NewDeliveries creates the delivery service.
func NewDeliveries(repo DeliveryRepo, audit AuditRepo) *Deliveries {
	return &Deliveries{repo: repo, audit: audit}
}

// DeliveryDetail is a delivery with its attempt history.
type DeliveryDetail struct {
	Delivery domain.Delivery
	Attempts []domain.Attempt
}

// Get returns a delivery and every attempt made for it.
func (s *Deliveries) Get(ctx context.Context, projectID, id string) (*DeliveryDetail, error) {
	d, err := s.repo.Get(ctx, projectID, id)
	if err != nil {
		return nil, err
	}
	attempts, err := s.repo.Attempts(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	return &DeliveryDetail{Delivery: *d, Attempts: attempts}, nil
}

// List returns a page of deliveries, newest first.
func (s *Deliveries) List(ctx context.Context, projectID string, f domain.DeliveryFilter, afterID string, limit int) ([]domain.Delivery, error) {
	if f.Status != "" && !f.Status.Valid() {
		return nil, domain.NewValidationError("status", "must be pending, in_flight, succeeded or dead")
	}
	return s.repo.List(ctx, projectID, f, afterID, limit)
}

// Replay re-queues a succeeded or dead delivery for an immediate attempt.
func (s *Deliveries) Replay(ctx context.Context, projectID, actor, id string) (*domain.Delivery, error) {
	d, err := s.repo.Replay(ctx, projectID, id)
	if err != nil {
		return nil, err
	}
	err = s.audit.Record(ctx, &domain.AuditEntry{
		ID: domain.NewID(domain.PrefixAudit), ProjectID: projectID, Actor: actor, Action: "delivery.replayed", Target: d.ID,
	})
	if err != nil {
		return nil, err
	}
	return d, nil
}
