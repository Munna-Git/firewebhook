package httpapi

import (
	"encoding/json"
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

type endpointDTO struct {
	ID                  string    `json:"id"`
	URL                 string    `json:"url"`
	Description         string    `json:"description"`
	EventTypes          []string  `json:"event_types"`
	Status              string    `json:"status"`
	ConsecutiveFailures int       `json:"consecutive_failures"`
	DisabledReason      *string   `json:"disabled_reason"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

func toEndpointDTO(e domain.Endpoint) endpointDTO {
	return endpointDTO{
		ID: e.ID, URL: e.URL, Description: e.Description, EventTypes: e.EventTypes,
		Status: string(e.Status), ConsecutiveFailures: e.ConsecutiveFailures, DisabledReason: e.DisabledReason,
		CreatedAt: e.CreatedAt.UTC(), UpdatedAt: e.UpdatedAt.UTC(),
	}
}

type secretDTO struct {
	Secret    string     `json:"secret"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at"`
}

func toSecretDTO(s app.Secret) secretDTO {
	return secretDTO{Secret: s.Value, CreatedAt: s.CreatedAt.UTC(), ExpiresAt: utc(s.ExpiresAt)}
}

type endpointWithSecretDTO struct {
	endpointDTO
	Secret secretDTO `json:"secret"`
}

type eventDTO struct {
	ID             string          `json:"id"`
	EventType      string          `json:"event_type"`
	Payload        json.RawMessage `json:"payload"`
	IdempotencyKey string          `json:"idempotency_key"`
	CreatedAt      time.Time       `json:"created_at"`
}

func toEventDTO(e domain.Event) eventDTO {
	return eventDTO{ID: e.ID, EventType: e.Type, Payload: e.Payload, IdempotencyKey: e.IdempotencyKey, CreatedAt: e.CreatedAt.UTC()}
}

type eventAcceptedDTO struct {
	eventDTO
	DeliveriesCreated int `json:"deliveries_created"`
}

type deliveryDTO struct {
	ID            string     `json:"id"`
	EventID       string     `json:"event_id"`
	EndpointID    string     `json:"endpoint_id"`
	Status        string     `json:"status"`
	AttemptCount  int        `json:"attempt_count"`
	NextAttemptAt *time.Time `json:"next_attempt_at"`
	LastError     *string    `json:"last_error"`
	CreatedAt     time.Time  `json:"created_at"`
}

func toDeliveryDTO(d domain.Delivery) deliveryDTO {
	return deliveryDTO{
		ID: d.ID, EventID: d.EventID, EndpointID: d.EndpointID, Status: string(d.Status),
		AttemptCount: d.AttemptCount, NextAttemptAt: utc(d.NextAttemptAt), LastError: d.LastError,
		CreatedAt: d.CreatedAt.UTC(),
	}
}

type attemptDTO struct {
	ID                  string    `json:"id"`
	AttemptNumber       int       `json:"attempt_number"`
	StartedAt           time.Time `json:"started_at"`
	DurationMS          int       `json:"duration_ms"`
	ResponseStatus      *int      `json:"response_status"`
	ResponseBodySnippet *string   `json:"response_body_snippet"`
	Error               *string   `json:"error"`
}

func toAttemptDTO(a domain.Attempt) attemptDTO {
	return attemptDTO{
		ID: a.ID, AttemptNumber: a.Number, StartedAt: a.StartedAt.UTC(), DurationMS: a.DurationMS,
		ResponseStatus: a.ResponseStatus, ResponseBodySnippet: a.ResponseBodySnippet, Error: a.Error,
	}
}

type deliveryDetailDTO struct {
	deliveryDTO
	Attempts []attemptDTO `json:"attempts"`
}
