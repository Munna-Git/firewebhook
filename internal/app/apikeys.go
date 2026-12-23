package app

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/Munna-Git/firewebhook/internal/domain"
	"github.com/Munna-Git/firewebhook/internal/security"
)

// APIKeys manages a project's API keys and authenticates incoming keys.
type APIKeys struct {
	keys     APIKeyRepo
	projects ProjectRepo
}

// NewAPIKeys creates the API-key service.
func NewAPIKeys(keys APIKeyRepo, projects ProjectRepo) *APIKeys {
	return &APIKeys{keys: keys, projects: projects}
}

// Create makes a key for a project the user owns. The raw key is returned
// once and is not recoverable afterwards.
func (s *APIKeys) Create(ctx context.Context, ownerID, projectID, name string) (*domain.APIKey, string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
		return nil, "", domain.NewValidationError("name", "must be between 1 and 100 characters")
	}
	if _, err := s.projects.GetForOwner(ctx, projectID, ownerID); err != nil {
		return nil, "", err
	}

	raw, prefix, hash := security.GenerateAPIKey()
	k := &domain.APIKey{
		ID:        domain.NewID(domain.PrefixAPIKey),
		ProjectID: projectID,
		Name:      name,
		Prefix:    prefix,
		Hash:      hash,
	}
	if err := s.keys.Create(ctx, k); err != nil {
		return nil, "", err
	}
	return k, raw, nil
}

// List returns a page of a project's keys (metadata only).
func (s *APIKeys) List(ctx context.Context, ownerID, projectID, afterID string, limit int) ([]domain.APIKey, error) {
	if _, err := s.projects.GetForOwner(ctx, projectID, ownerID); err != nil {
		return nil, err
	}
	return s.keys.ListByProject(ctx, projectID, afterID, limit)
}

// Revoke disables a key immediately. Revoking twice is fine.
func (s *APIKeys) Revoke(ctx context.Context, ownerID, projectID, keyID string) error {
	if _, err := s.projects.GetForOwner(ctx, projectID, ownerID); err != nil {
		return err
	}
	return s.keys.Revoke(ctx, projectID, keyID)
}

// Authenticate resolves a raw API key to its project ID. It returns
// domain.ErrNotFound for unknown or revoked keys. The HTTP middleware that
// calls this arrives with the endpoints batch.
func (s *APIKeys) Authenticate(ctx context.Context, raw string) (string, error) {
	k, err := s.keys.FindActiveByHash(ctx, security.HashAPIKey(raw))
	if err != nil {
		return "", err
	}
	// Best effort: a failed usage stamp must not fail the request.
	_ = s.keys.TouchLastUsed(ctx, k.ID)
	return k.ProjectID, nil
}
