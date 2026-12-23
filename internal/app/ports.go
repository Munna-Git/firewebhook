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
