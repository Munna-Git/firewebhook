package domain

import (
	"encoding/json"
	"time"
)

// DeliveryStatus is where a delivery is in its life.
type DeliveryStatus string

// Delivery statuses.
const (
	DeliveryPending   DeliveryStatus = "pending"   // waiting for its first or next attempt
	DeliveryInFlight  DeliveryStatus = "in_flight" // a worker holds a lease and is sending it
	DeliverySucceeded DeliveryStatus = "succeeded" // the endpoint answered 2xx
	DeliveryDead      DeliveryStatus = "dead"      // retries exhausted; replay it by hand
)

// Valid reports whether s is one of the four statuses.
func (s DeliveryStatus) Valid() bool {
	switch s {
	case DeliveryPending, DeliveryInFlight, DeliverySucceeded, DeliveryDead:
		return true
	}
	return false
}

// Delivery is one event going to one endpoint.
type Delivery struct {
	ID            string
	EventID       string
	EndpointID    string
	ProjectID     string
	Status        DeliveryStatus
	AttemptCount  int
	NextAttemptAt *time.Time
	LastError     *string
	CreatedAt     time.Time
}

// Attempt is one HTTP request made for a delivery.
type Attempt struct {
	ID                  string
	DeliveryID          string
	Number              int // position in the current retry chain, starting at 1
	StartedAt           time.Time
	DurationMS          int
	ResponseStatus      *int    // nil when no response arrived (timeout, DNS, blocked address)
	ResponseBodySnippet *string // first 4 KB of the response body
	Error               *string // transport-level error
}

// DeliveryFilter narrows a delivery listing.
type DeliveryFilter struct {
	Status        DeliveryStatus
	EndpointID    string
	EventID       string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
}

// ClaimedDelivery is everything a worker needs to send one delivery, fetched
// in the same statement that claimed it.
type ClaimedDelivery struct {
	DeliveryID string
	EventID    string
	EndpointID string
	ProjectID  string
	// AttemptCount already includes the attempt that is about to be made.
	AttemptCount int

	EventType      string
	Payload        json.RawMessage
	EventCreatedAt time.Time

	EndpointURL     string
	EndpointStatus  EndpointStatus
	EndpointDeleted bool

	Settings ProjectSettings
}

// Completion is what a worker reports after handling a claimed delivery.
type Completion struct {
	DeliveryID string
	EndpointID string
	// WorkerID and AttemptCount identify the claim. The delivery is only
	// updated if this worker still holds it (see DeliveryStore.Complete).
	WorkerID     string
	AttemptCount int

	// Attempt is the HTTP attempt to record; nil when none was made (for
	// example the endpoint was deleted before sending).
	Attempt *Attempt

	Status     DeliveryStatus // succeeded, pending (retry) or dead
	RetryDelay time.Duration  // used when Status is pending
	LastError  *string
}
