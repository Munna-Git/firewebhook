// Package app contains the use cases. Each service depends on small
// interfaces, defined here where they are used, and knows nothing about HTTP
// or SQL. The Postgres stores satisfy these interfaces implicitly.
package app

import (
	"context"
	"time"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// UserRepo is what the auth service needs from storage.
type UserRepo interface {
	Create(ctx context.Context, u *domain.User) error
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
	GetByID(ctx context.Context, id string) (*domain.User, error)
}

// ProjectRepo is what the project and API-key services need from storage.
type ProjectRepo interface {
	Create(ctx context.Context, p *domain.Project) error
	GetForOwner(ctx context.Context, id, ownerID string) (*domain.Project, error)
	ListForOwner(ctx context.Context, ownerID, afterID string, limit int) ([]domain.Project, error)
	Update(ctx context.Context, p *domain.Project) error
}

// APIKeyRepo is what the API-key service needs from storage.
type APIKeyRepo interface {
	Create(ctx context.Context, k *domain.APIKey) error
	ListByProject(ctx context.Context, projectID, afterID string, limit int) ([]domain.APIKey, error)
	Revoke(ctx context.Context, projectID, keyID string) error
	FindActiveByHash(ctx context.Context, hash []byte) (*domain.APIKey, error)
	TouchLastUsed(ctx context.Context, keyID string) error
}

// TokenIssuer creates session tokens.
type TokenIssuer interface {
	Issue(userID string) (token string, expiresAt time.Time, err error)
}

// EndpointRepo is what the endpoint service needs from storage.
type EndpointRepo interface {
	Create(ctx context.Context, e *domain.Endpoint, first *domain.EndpointSecret) error
	Get(ctx context.Context, projectID, id string) (*domain.Endpoint, error)
	List(ctx context.Context, projectID string, status domain.EndpointStatus, afterID string, limit int) ([]domain.Endpoint, error)
	Update(ctx context.Context, e *domain.Endpoint) error
	Delete(ctx context.Context, projectID, id string) error
	ActiveSecrets(ctx context.Context, endpointID string) ([]domain.EndpointSecret, error)
	RotateSecret(ctx context.Context, endpointID string, next *domain.EndpointSecret, grace time.Duration) (*time.Time, error)
}

// AuditRepo appends to the audit log.
type AuditRepo interface {
	Record(ctx context.Context, e *domain.AuditEntry) error
}

// SecretSealer encrypts and decrypts endpoint secrets. aad binds a ciphertext
// to its owner.
type SecretSealer interface {
	Seal(plaintext, aad []byte) ([]byte, error)
	Open(ciphertext, aad []byte) ([]byte, error)
}

// URLValidator decides whether a destination URL may be registered. It returns
// a *security.URLError for a URL it refuses.
type URLValidator interface {
	Validate(ctx context.Context, rawURL string) error
}

// ---- events and deliveries ----

// EventRepo is what the event service needs from storage.
type EventRepo interface {
	// Ingest stores ev and creates its deliveries in one transaction. When an
	// event with the same (project, idempotency key) already exists, nothing is
	// written and the existing event is returned. onlyEndpointID, if set,
	// restricts fan-out to that one endpoint (used by test events).
	Ingest(ctx context.Context, ev *domain.Event, onlyEndpointID string) (*domain.IngestOutcome, error)
	Get(ctx context.Context, projectID, id string) (*domain.Event, error)
	List(ctx context.Context, projectID string, f domain.EventFilter, afterID string, limit int) ([]domain.Event, error)
	// Replay creates new deliveries for every active endpoint that matches the
	// event today, and returns how many.
	Replay(ctx context.Context, projectID, eventID string) (int, error)
}

// DeliveryRepo is what the delivery service needs from storage.
type DeliveryRepo interface {
	List(ctx context.Context, projectID string, f domain.DeliveryFilter, afterID string, limit int) ([]domain.Delivery, error)
	Get(ctx context.Context, projectID, id string) (*domain.Delivery, error)
	Attempts(ctx context.Context, deliveryID string) ([]domain.Attempt, error)
	Replay(ctx context.Context, projectID, id string) (*domain.Delivery, error)
}

// ---- the worker side ----

// DeliveryQueue is the worker's view of the delivery table.
type DeliveryQueue interface {
	// Claim leases up to limit due deliveries to workerID for lease.
	Claim(ctx context.Context, workerID string, lease time.Duration, limit int) ([]domain.ClaimedDelivery, error)
	// Complete records the outcome. applied is false when the worker no longer
	// held the delivery (its lease expired and someone else took over); the
	// attempt is still recorded because it really happened.
	Complete(ctx context.Context, c domain.Completion) (applied bool, err error)
	// ReapExpired returns deliveries whose lease expired (the worker died) to
	// the queue, or to dead if they have used all their attempts.
	ReapExpired(ctx context.Context) (ReapResult, error)
}

// ReapResult counts what a reaper pass did.
type ReapResult struct {
	Requeued     int
	DeadLettered int
}

// SecretSource returns an endpoint's currently valid signing secrets.
type SecretSource interface {
	ActiveSecrets(ctx context.Context, endpointID string) ([]domain.EndpointSecret, error)
}

// SendRequest is one outgoing webhook request.
type SendRequest struct {
	URL     string
	Headers map[string]string
	Body    []byte
	Timeout time.Duration
}

// SendResult is what happened to a SendRequest. Exactly one of these holds:
// StatusCode > 0 (a response arrived), Error != "" (it did not), or Canceled.
type SendResult struct {
	StatusCode  int
	BodySnippet string // first 4 KB of the response body
	Duration    time.Duration
	Error       string        // transport-level problem, safe to show to the user
	RetryAfter  time.Duration // from a 429 or 503 response; zero if absent
	Canceled    bool          // the caller's context ended; no verdict about the receiver
}

// Sender performs the HTTP request.
type Sender interface {
	Send(ctx context.Context, req SendRequest) SendResult
}
