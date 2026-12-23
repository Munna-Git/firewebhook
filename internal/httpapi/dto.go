package httpapi

import (
	"time"

	"github.com/Munna-Git/firewebhook/internal/app"
	"github.com/Munna-Git/firewebhook/internal/domain"
)

// These types are the JSON shapes in docs/openapi.yaml. Keeping them separate
// from the domain types means an API change never leaks into the core.

type userDTO struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

func toUserDTO(u domain.User) userDTO {
	return userDTO{ID: u.ID, Email: u.Email, CreatedAt: u.CreatedAt.UTC()}
}

type sessionDTO struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      userDTO   `json:"user"`
}

func toSessionDTO(s *app.Session) sessionDTO {
	return sessionDTO{Token: s.Token, ExpiresAt: s.ExpiresAt.UTC(), User: toUserDTO(s.User)}
}

type projectDTO struct {
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Settings  domain.ProjectSettings `json:"settings"`
	CreatedAt time.Time              `json:"created_at"`
}

func toProjectDTO(p domain.Project) projectDTO {
	return projectDTO{ID: p.ID, Name: p.Name, Settings: p.Settings, CreatedAt: p.CreatedAt.UTC()}
}

type apiKeyDTO struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

func toAPIKeyDTO(k domain.APIKey) apiKeyDTO {
	return apiKeyDTO{
		ID: k.ID, Name: k.Name, Prefix: k.Prefix,
		CreatedAt:  k.CreatedAt.UTC(),
		LastUsedAt: utc(k.LastUsedAt),
		RevokedAt:  utc(k.RevokedAt),
	}
}

type apiKeyCreatedDTO struct {
	apiKeyDTO
	Key string `json:"key"`
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// listDTO is the envelope for every list endpoint.
type listDTO[T any] struct {
	Data       []T     `json:"data"`
	NextCursor *string `json:"next_cursor"`
}

// settingsPatchDTO is the settings object in create and update requests.
type settingsPatchDTO struct {
	MaxAttempts    *int `json:"max_attempts"`
	TimeoutSeconds *int `json:"timeout_seconds"`
	RetentionDays  *int `json:"retention_days"`
}

func (s *settingsPatchDTO) toApp() *app.SettingsPatch {
	if s == nil {
		return nil
	}
	return &app.SettingsPatch{
		MaxAttempts:    s.MaxAttempts,
		TimeoutSeconds: s.TimeoutSeconds,
		RetentionDays:  s.RetentionDays,
	}
}
