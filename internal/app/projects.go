package app

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// Projects manages projects. Every method takes the acting user's ID and the
// store enforces ownership, so another user's project is simply "not found".
type Projects struct{ repo ProjectRepo }

// NewProjects creates the project service.
func NewProjects(repo ProjectRepo) *Projects { return &Projects{repo: repo} }

// SettingsPatch changes some project settings. Nil fields are left as they are.
type SettingsPatch struct {
	MaxAttempts    *int
	TimeoutSeconds *int
	RetentionDays  *int
}

// ProjectPatch changes a project. Nil fields are left as they are.
type ProjectPatch struct {
	Name     *string
	Settings *SettingsPatch
}

// Create makes a project owned by ownerID. Omitted settings take the defaults.
func (s *Projects) Create(ctx context.Context, ownerID, name string, settings *SettingsPatch) (*domain.Project, error) {
	p := &domain.Project{
		ID:          domain.NewID(domain.PrefixProject),
		OwnerUserID: ownerID,
		Name:        strings.TrimSpace(name),
		Settings:    domain.DefaultProjectSettings(),
	}
	applySettings(&p.Settings, settings)
	if err := validateProject(p); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

// Get returns a project the user owns.
func (s *Projects) Get(ctx context.Context, ownerID, id string) (*domain.Project, error) {
	return s.repo.GetForOwner(ctx, id, ownerID)
}

// List returns up to limit of the user's projects, newest first.
func (s *Projects) List(ctx context.Context, ownerID, afterID string, limit int) ([]domain.Project, error) {
	return s.repo.ListForOwner(ctx, ownerID, afterID, limit)
}

// Update applies a partial change to a project the user owns.
func (s *Projects) Update(ctx context.Context, ownerID, id string, patch ProjectPatch) (*domain.Project, error) {
	if patch.Name == nil && patch.Settings == nil {
		return nil, domain.NewValidationError("body", "at least one field is required")
	}
	p, err := s.repo.GetForOwner(ctx, id, ownerID)
	if err != nil {
		return nil, err
	}
	if patch.Name != nil {
		p.Name = strings.TrimSpace(*patch.Name)
	}
	applySettings(&p.Settings, patch.Settings)
	if err := validateProject(p); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func applySettings(dst *domain.ProjectSettings, patch *SettingsPatch) {
	if patch == nil {
		return
	}
	if patch.MaxAttempts != nil {
		dst.MaxAttempts = *patch.MaxAttempts
	}
	if patch.TimeoutSeconds != nil {
		dst.TimeoutSeconds = *patch.TimeoutSeconds
	}
	if patch.RetentionDays != nil {
		dst.RetentionDays = *patch.RetentionDays
	}
}

func validateProject(p *domain.Project) error {
	var problems []domain.FieldError
	if n := utf8.RuneCountInString(p.Name); n < 1 || n > 100 {
		problems = append(problems, domain.FieldError{Field: "name", Message: "must be between 1 and 100 characters"})
	}
	problems = append(problems, p.Settings.Validate()...)
	if len(problems) > 0 {
		return &domain.ValidationError{Fields: problems}
	}
	return nil
}
