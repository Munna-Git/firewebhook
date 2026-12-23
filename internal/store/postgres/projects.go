package postgres

import (
	"context"
	"fmt"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// ProjectStore persists projects. Every read and write is scoped by owner, so
// a caller can never touch a project it does not own: a project owned by
// someone else is indistinguishable from one that does not exist.
type ProjectStore struct{ db DBTX }

// NewProjectStore creates a ProjectStore.
func NewProjectStore(db DBTX) *ProjectStore { return &ProjectStore{db: db} }

// Create inserts p and fills in CreatedAt and UpdatedAt.
func (s *ProjectStore) Create(ctx context.Context, p *domain.Project) error {
	err := s.db.QueryRow(ctx,
		`INSERT INTO projects (id, owner_user_id, name, settings)
		 VALUES ($1, $2, $3, $4) RETURNING created_at, updated_at`,
		p.ID, p.OwnerUserID, p.Name, p.Settings).Scan(&p.CreatedAt, &p.UpdatedAt)
	return mapErr(err)
}

// GetForOwner returns the project if ownerID owns it, else domain.ErrNotFound.
func (s *ProjectStore) GetForOwner(ctx context.Context, id, ownerID string) (*domain.Project, error) {
	var p domain.Project
	err := s.db.QueryRow(ctx,
		`SELECT id, owner_user_id, name, settings, created_at, updated_at
		 FROM projects WHERE id = $1 AND owner_user_id = $2`, id, ownerID).
		Scan(&p.ID, &p.OwnerUserID, &p.Name, &p.Settings, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &p, nil
}

// ListForOwner returns up to limit projects, newest first, with IDs below
// afterID (pass "" for the first page).
func (s *ProjectStore) ListForOwner(ctx context.Context, ownerID, afterID string, limit int) ([]domain.Project, error) {
	rows, err := s.db.Query(ctx,
		`SELECT id, owner_user_id, name, settings, created_at, updated_at
		 FROM projects
		 WHERE owner_user_id = $1 AND ($2 = '' OR id < $2)
		 ORDER BY id DESC LIMIT $3`, ownerID, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()

	out := []domain.Project{}
	for rows.Next() {
		var p domain.Project
		if err := rows.Scan(&p.ID, &p.OwnerUserID, &p.Name, &p.Settings, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan project: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Update writes p's name and settings and refreshes UpdatedAt. It returns
// domain.ErrNotFound if ownerID does not own the project.
func (s *ProjectStore) Update(ctx context.Context, p *domain.Project) error {
	err := s.db.QueryRow(ctx,
		`UPDATE projects SET name = $3, settings = $4, updated_at = now()
		 WHERE id = $1 AND owner_user_id = $2 RETURNING updated_at`,
		p.ID, p.OwnerUserID, p.Name, p.Settings).Scan(&p.UpdatedAt)
	return mapErr(err)
}
