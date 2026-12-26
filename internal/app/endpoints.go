package app

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Munna-Git/firewebhook/internal/domain"
	"github.com/Munna-Git/firewebhook/internal/security"
)

// Rotation grace period limits, in seconds. The default keeps the old secret
// valid for a day so receivers can deploy the new one without downtime.
const (
	defaultGraceSeconds = 24 * 60 * 60
	maxGraceSeconds     = 7 * 24 * 60 * 60
)

// Endpoints manages a project's webhook endpoints and their signing secrets.
// Methods take the project ID (already authenticated by the caller) and an
// actor string for the audit log.
type Endpoints struct {
	repo  EndpointRepo
	audit AuditRepo
	box   SecretSealer
	urls  URLValidator
}

// NewEndpoints creates the endpoint service.
func NewEndpoints(repo EndpointRepo, audit AuditRepo, box SecretSealer, urls URLValidator) *Endpoints {
	return &Endpoints{repo: repo, audit: audit, box: box, urls: urls}
}

// EndpointInput is the data for a new endpoint.
type EndpointInput struct {
	URL         string
	Description string
	EventTypes  []string
}

// EndpointPatch changes an endpoint. Nil fields are left as they are.
type EndpointPatch struct {
	URL         *string
	Description *string
	EventTypes  *[]string
	Status      *domain.EndpointStatus
}

// Secret is a signing secret in the clear, for returning to the owner.
type Secret struct {
	Value     string
	CreatedAt time.Time
	ExpiresAt *time.Time
}

// Create registers an endpoint and generates its first signing secret.
func (s *Endpoints) Create(ctx context.Context, projectID, actor string, in EndpointInput) (*domain.Endpoint, *Secret, error) {
	e := &domain.Endpoint{
		ID:          domain.NewID(domain.PrefixEndpoint),
		ProjectID:   projectID,
		URL:         strings.TrimSpace(in.URL),
		Description: strings.TrimSpace(in.Description),
		EventTypes:  dedupe(in.EventTypes),
		Status:      domain.EndpointActive,
	}
	if err := s.validate(ctx, e, true); err != nil {
		return nil, nil, err
	}

	value := security.NewSigningSecret()
	sec, err := s.newSecret(e.ID, value)
	if err != nil {
		return nil, nil, err
	}
	if err := s.repo.Create(ctx, e, sec); err != nil {
		return nil, nil, err
	}
	if err := s.record(ctx, projectID, actor, "endpoint.created", e.ID); err != nil {
		return nil, nil, err
	}
	return e, &Secret{Value: value, CreatedAt: sec.CreatedAt}, nil
}

// Get returns one endpoint.
func (s *Endpoints) Get(ctx context.Context, projectID, id string) (*domain.Endpoint, error) {
	return s.repo.Get(ctx, projectID, id)
}

// List returns a page of endpoints, newest first. status filters when set.
func (s *Endpoints) List(ctx context.Context, projectID string, status domain.EndpointStatus, afterID string, limit int) ([]domain.Endpoint, error) {
	if status != "" && status != domain.EndpointActive && status != domain.EndpointDisabled {
		return nil, domain.NewValidationError("status", "must be active or disabled")
	}
	return s.repo.List(ctx, projectID, status, afterID, limit)
}

// Update applies a partial change. Re-enabling an endpoint clears its failure
// count; disabling one by hand records why.
func (s *Endpoints) Update(ctx context.Context, projectID, actor, id string, p EndpointPatch) (*domain.Endpoint, error) {
	if p.URL == nil && p.Description == nil && p.EventTypes == nil && p.Status == nil {
		return nil, domain.NewValidationError("body", "at least one field is required")
	}
	e, err := s.repo.Get(ctx, projectID, id)
	if err != nil {
		return nil, err
	}

	urlChanged := false
	if p.URL != nil {
		next := strings.TrimSpace(*p.URL)
		urlChanged = next != e.URL
		e.URL = next
	}
	if p.Description != nil {
		e.Description = strings.TrimSpace(*p.Description)
	}
	if p.EventTypes != nil {
		e.EventTypes = dedupe(*p.EventTypes)
	}
	if p.Status != nil {
		if *p.Status != domain.EndpointActive && *p.Status != domain.EndpointDisabled {
			return nil, domain.NewValidationError("status", "must be active or disabled")
		}
		switch {
		case *p.Status == domain.EndpointActive && e.Status == domain.EndpointDisabled:
			e.ConsecutiveFailures = 0
			e.DisabledReason = nil
		case *p.Status == domain.EndpointDisabled && e.Status == domain.EndpointActive:
			reason := "disabled manually"
			e.DisabledReason = &reason
		}
		e.Status = *p.Status
	}

	if err := s.validate(ctx, e, urlChanged); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, e); err != nil {
		return nil, err
	}
	if err := s.record(ctx, projectID, actor, "endpoint.updated", e.ID); err != nil {
		return nil, err
	}
	return e, nil
}

// Delete removes an endpoint and cancels its pending deliveries.
func (s *Endpoints) Delete(ctx context.Context, projectID, actor, id string) error {
	if err := s.repo.Delete(ctx, projectID, id); err != nil {
		return err
	}
	return s.record(ctx, projectID, actor, "endpoint.deleted", id)
}

// Secrets returns the endpoint's currently valid secrets, newest first. The
// read is written to the audit log BEFORE anything is decrypted: if auditing
// fails, no secret is revealed.
func (s *Endpoints) Secrets(ctx context.Context, projectID, actor, id string) ([]Secret, error) {
	e, err := s.repo.Get(ctx, projectID, id)
	if err != nil {
		return nil, err
	}
	if err := s.record(ctx, projectID, actor, "endpoint.secret_read", e.ID); err != nil {
		return nil, err
	}

	stored, err := s.repo.ActiveSecrets(ctx, e.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Secret, len(stored))
	for i, st := range stored {
		plain, err := s.box.Open(st.Ciphertext, []byte(e.ID))
		if err != nil {
			return nil, err
		}
		out[i] = Secret{Value: string(plain), CreatedAt: st.CreatedAt, ExpiresAt: st.ExpiresAt}
	}
	return out, nil
}

// Rotate creates a new current secret. The previous one keeps signing for
// graceSeconds (nil means the 24-hour default). It returns the new secret and
// when the previous one stops being valid.
func (s *Endpoints) Rotate(ctx context.Context, projectID, actor, id string, graceSeconds *int) (*Secret, *time.Time, error) {
	grace := defaultGraceSeconds
	if graceSeconds != nil {
		grace = *graceSeconds
	}
	if grace < 0 || grace > maxGraceSeconds {
		return nil, nil, domain.NewValidationError("grace_period_seconds", "must be between 0 and 604800")
	}

	e, err := s.repo.Get(ctx, projectID, id)
	if err != nil {
		return nil, nil, err
	}
	value := security.NewSigningSecret()
	sec, err := s.newSecret(e.ID, value)
	if err != nil {
		return nil, nil, err
	}
	previousExpiry, err := s.repo.RotateSecret(ctx, e.ID, sec, time.Duration(grace)*time.Second)
	if err != nil {
		return nil, nil, err
	}
	if err := s.record(ctx, projectID, actor, "endpoint.secret_rotated", e.ID); err != nil {
		return nil, nil, err
	}
	return &Secret{Value: value, CreatedAt: sec.CreatedAt}, previousExpiry, nil
}

func (s *Endpoints) newSecret(endpointID, value string) (*domain.EndpointSecret, error) {
	ct, err := s.box.Seal([]byte(value), []byte(endpointID))
	if err != nil {
		return nil, err
	}
	return &domain.EndpointSecret{
		ID:         domain.NewID(domain.PrefixSecret),
		EndpointID: endpointID,
		Ciphertext: ct,
	}, nil
}

func (s *Endpoints) record(ctx context.Context, projectID, actor, action, target string) error {
	return s.audit.Record(ctx, &domain.AuditEntry{
		ID: domain.NewID(domain.PrefixAudit), ProjectID: projectID, Actor: actor, Action: action, Target: target,
	})
}

// validate reports every problem at once. checkURL is false when the URL did
// not change, so an update does not repeat a DNS lookup.
func (s *Endpoints) validate(ctx context.Context, e *domain.Endpoint, checkURL bool) error {
	var problems []domain.FieldError

	if checkURL {
		if err := s.urls.Validate(ctx, e.URL); err != nil {
			var ue *security.URLError
			if !errors.As(err, &ue) {
				return err
			}
			problems = append(problems, domain.FieldError{Field: "url", Message: ue.Reason})
		}
	}
	if utf8.RuneCountInString(e.Description) > domain.MaxDescriptionLen {
		problems = append(problems, domain.FieldError{Field: "description", Message: "must be at most 500 characters"})
	}
	problems = append(problems, domain.ValidateEventTypes(e.EventTypes)...)

	if len(problems) > 0 {
		return &domain.ValidationError{Fields: problems}
	}
	return nil
}

// dedupe removes repeated entries, keeping the first occurrence's position.
func dedupe(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
