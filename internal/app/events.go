package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// Events ingests and queries events. Methods take the project ID (already
// authenticated by the caller).
type Events struct {
	repo       EventRepo
	endpoints  EndpointRepo
	deliveries DeliveryRepo
	audit      AuditRepo
}

// NewEvents creates the event service.
func NewEvents(repo EventRepo, endpoints EndpointRepo, deliveries DeliveryRepo, audit AuditRepo) *Events {
	return &Events{repo: repo, endpoints: endpoints, deliveries: deliveries, audit: audit}
}

// IngestResult is the outcome of submitting an event.
type IngestResult struct {
	Event             domain.Event
	DeliveriesCreated int
	// Duplicate is true when the Idempotency-Key was seen before with the
	// same request; Event is then the original, and nothing new was created.
	Duplicate bool
}

// Ingest stores an event and schedules its deliveries.
func (s *Events) Ingest(ctx context.Context, projectID, idempotencyKey, eventType string, payload json.RawMessage) (*IngestResult, error) {
	var problems []domain.FieldError
	if msg := checkIdempotencyKey(idempotencyKey); msg != "" {
		problems = append(problems, domain.FieldError{Field: "Idempotency-Key", Message: msg})
	}
	if !domain.ValidEventType(eventType) {
		problems = append(problems, domain.FieldError{Field: "event_type", Message: "must be lowercase letters, digits, dots, dashes or underscores (max 128 characters)"})
	}
	canonical, msg := canonicalPayload(payload)
	if msg != "" {
		problems = append(problems, domain.FieldError{Field: "payload", Message: msg})
	}
	if len(problems) > 0 {
		return nil, &domain.ValidationError{Fields: problems}
	}

	ev := &domain.Event{
		ID:             domain.NewID(domain.PrefixEvent),
		ProjectID:      projectID,
		Type:           eventType,
		Payload:        canonical,
		IdempotencyKey: idempotencyKey,
		RequestHash:    requestHash(eventType, canonical),
	}
	out, err := s.repo.Ingest(ctx, ev, "")
	if err != nil {
		return nil, err
	}

	if !out.Created {
		// The key was used before. Same request: hand back the original.
		// Different request: refuse, so one key never means two events.
		if !bytes.Equal(out.Event.RequestHash, ev.RequestHash) {
			return nil, domain.ErrIdempotencyConflict
		}
		return &IngestResult{Event: out.Event, DeliveriesCreated: out.DeliveryCount, Duplicate: true}, nil
	}
	return &IngestResult{Event: out.Event, DeliveriesCreated: out.DeliveryCount}, nil
}

// Get returns one event.
func (s *Events) Get(ctx context.Context, projectID, id string) (*domain.Event, error) {
	return s.repo.Get(ctx, projectID, id)
}

// List returns a page of events, newest first.
func (s *Events) List(ctx context.Context, projectID string, f domain.EventFilter, afterID string, limit int) ([]domain.Event, error) {
	return s.repo.List(ctx, projectID, f, afterID, limit)
}

// Replay creates new deliveries for an event to every endpoint that matches it
// today. It returns how many were created.
func (s *Events) Replay(ctx context.Context, projectID, actor, eventID string) (int, error) {
	n, err := s.repo.Replay(ctx, projectID, eventID)
	if err != nil {
		return 0, err
	}
	return n, s.audit.Record(ctx, &domain.AuditEntry{
		ID: domain.NewID(domain.PrefixAudit), ProjectID: projectID, Actor: actor, Action: "event.replayed", Target: eventID,
	})
}

// SendTest delivers an "endpoint.test" event to one endpoint, whatever its
// event filter says, so the owner can check connectivity and signatures.
func (s *Events) SendTest(ctx context.Context, projectID, actor, endpointID string) (*domain.Delivery, error) {
	ep, err := s.endpoints.Get(ctx, projectID, endpointID)
	if err != nil {
		return nil, err
	}
	if ep.Status != domain.EndpointActive {
		return nil, domain.ErrEndpointDisabled
	}

	payload, _ := json.Marshal(map[string]string{
		"message":     "This is a test event from FireWebhook.",
		"endpoint_id": ep.ID,
	})
	canonical, _ := canonicalPayload(payload)
	ev := &domain.Event{
		ID:             domain.NewID(domain.PrefixEvent),
		ProjectID:      projectID,
		Type:           "endpoint.test",
		Payload:        canonical,
		IdempotencyKey: "endpoint-test-" + domain.NewID("t"),
		RequestHash:    requestHash("endpoint.test", canonical),
	}
	out, err := s.repo.Ingest(ctx, ev, ep.ID)
	if err != nil {
		return nil, err
	}
	if len(out.DeliveryIDs) == 0 { // the endpoint was disabled or deleted in the meantime
		return nil, domain.ErrEndpointDisabled
	}
	if err := s.audit.Record(ctx, &domain.AuditEntry{
		ID: domain.NewID(domain.PrefixAudit), ProjectID: projectID, Actor: actor, Action: "endpoint.test_sent", Target: ep.ID,
	}); err != nil {
		return nil, err
	}
	return s.deliveries.Get(ctx, projectID, out.DeliveryIDs[0])
}

// checkIdempotencyKey returns a problem description, or "" if the key is fine.
func checkIdempotencyKey(k string) string {
	switch {
	case k == "":
		return "is required: send a unique value per event, such as your own order or message ID"
	case len(k) > 255:
		return "must be at most 255 characters"
	case !utf8.ValidString(k) || strings.ContainsFunc(k, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return "must not contain control characters"
	}
	return ""
}

// canonicalPayload checks that raw is a JSON object and returns it in a
// canonical form (sorted keys, no extra whitespace, numbers kept exactly as
// written). Two requests that differ only in formatting or key order therefore
// get the same hash, while payloads that differ in any value do not.
func canonicalPayload(raw json.RawMessage) (json.RawMessage, string) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, "is required"
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // keep 12345678901234567890 exact instead of rounding to a float
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, "must be valid JSON"
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, "must be a JSON object"
	}
	out, err := json.Marshal(obj) // map keys are emitted in sorted order
	if err != nil {
		return nil, "could not be encoded"
	}
	return out, ""
}

func requestHash(eventType string, canonicalPayload []byte) []byte {
	h := sha256.New()
	h.Write([]byte(eventType)) // hash.Hash writes never fail
	h.Write([]byte{0})         // separator: "a"+"bc" must differ from "ab"+"c"
	h.Write(canonicalPayload)
	return h.Sum(nil)
}
