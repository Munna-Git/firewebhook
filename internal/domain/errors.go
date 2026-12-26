package domain

import (
	"errors"
	"strings"
)

// Sentinel errors. Handlers translate them to HTTP statuses; stores and
// services return them without knowing anything about HTTP.
var (
	ErrNotFound           = errors.New("not found")
	ErrConflict           = errors.New("conflict")
	ErrEmailTaken         = errors.New("email already registered")
	ErrInvalidCredentials = errors.New("invalid email or password")

	// ErrIdempotencyConflict: an Idempotency-Key was reused with a different request.
	ErrIdempotencyConflict = errors.New("idempotency key reused with a different request")
	// ErrNotReplayable: the delivery is still pending or in flight.
	ErrNotReplayable = errors.New("delivery cannot be replayed in its current state")
	// ErrEndpointDisabled: the endpoint is disabled or deleted, so nothing can be sent to it.
	ErrEndpointDisabled = errors.New("endpoint is disabled or deleted")
)

// FieldError describes one invalid input field.
type FieldError struct {
	Field   string
	Message string
}

// ValidationError carries every problem found in a request, so a client can
// fix them all in one round trip.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = f.Field + ": " + f.Message
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// NewValidationError builds an error for a single field.
func NewValidationError(field, message string) *ValidationError {
	return &ValidationError{Fields: []FieldError{{Field: field, Message: message}}}
}
