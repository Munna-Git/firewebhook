package domain

import (
	"encoding/json"
	"time"
)

// Event is something that happened in the customer's system, submitted to
// FireWebhook for delivery.
type Event struct {
	ID             string
	ProjectID      string
	Type           string
	Payload        json.RawMessage // always a JSON object
	IdempotencyKey string
	// RequestHash is SHA-256 of the canonical request. Only the ingestion path
	// needs it: it tells a retry apart from a different request that reuses a key.
	RequestHash []byte
	CreatedAt   time.Time
}

// IngestOutcome is the result of storing an event.
type IngestOutcome struct {
	// Event is the new event, or the existing one when the request repeated an
	// Idempotency-Key.
	Event Event
	// Created is false when Event already existed.
	Created bool
	// DeliveryIDs lists the deliveries created by this call (empty for a repeat).
	DeliveryIDs []string
	// DeliveryCount is how many deliveries the event has in total.
	DeliveryCount int
}

// EventFilter narrows an event listing.
type EventFilter struct {
	EventType     string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
}
