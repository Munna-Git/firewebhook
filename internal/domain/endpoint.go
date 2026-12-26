package domain

import (
	"fmt"
	"regexp"
	"time"
)

// EndpointStatus says whether deliveries are sent to an endpoint.
type EndpointStatus string

// Endpoint statuses.
const (
	EndpointActive   EndpointStatus = "active"
	EndpointDisabled EndpointStatus = "disabled"
)

// Limits shared by validation and the API spec.
const (
	MaxEventTypes     = 50
	MaxURLLen         = 2048
	MaxDescriptionLen = 500
)

// AllEventTypes subscribes an endpoint to every event.
const AllEventTypes = "*"

// Endpoint is a destination URL plus the events it wants.
type Endpoint struct {
	ID                  string
	ProjectID           string
	URL                 string
	Description         string
	EventTypes          []string
	Status              EndpointStatus
	ConsecutiveFailures int
	DisabledReason      *string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Matches reports whether the endpoint subscribes to eventType.
func (e Endpoint) Matches(eventType string) bool {
	for _, t := range e.EventTypes {
		if t == AllEventTypes || t == eventType {
			return true
		}
	}
	return false
}

// EndpointSecret is one signing secret of an endpoint. Only the encrypted
// form is stored; ExpiresAt is set once the secret has been rotated out.
type EndpointSecret struct {
	ID         string
	EndpointID string
	Ciphertext []byte
	CreatedAt  time.Time
	ExpiresAt  *time.Time
}

// eventTypePattern: lowercase letters, digits, dot, dash, underscore.
var eventTypePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,127}$`)

// ValidEventType reports whether s is acceptable as an event's type.
func ValidEventType(s string) bool { return eventTypePattern.MatchString(s) }

// ValidateEventTypes checks an endpoint's subscription list.
func ValidateEventTypes(types []string) []FieldError {
	if len(types) == 0 {
		return []FieldError{{Field: "event_types", Message: `must contain at least one event type (use "*" for all events)`}}
	}
	if len(types) > MaxEventTypes {
		return []FieldError{{Field: "event_types", Message: fmt.Sprintf("must contain at most %d event types", MaxEventTypes)}}
	}
	var errs []FieldError
	for i, t := range types {
		if t != AllEventTypes && !ValidEventType(t) {
			errs = append(errs, FieldError{
				Field:   fmt.Sprintf("event_types[%d]", i),
				Message: "must be lowercase letters, digits, dots, dashes or underscores (max 128 characters), or *",
			})
		}
	}
	return errs
}
