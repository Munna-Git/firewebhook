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
