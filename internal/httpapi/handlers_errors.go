package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// fail maps a service error to the documented HTTP error response. Anything
// unexpected is logged with the request ID and returned as a generic 500, so
// internals never reach the client.
func (a *api) fail(c *gin.Context, err error) {
	var ve *domain.ValidationError
	switch {
	case errors.As(err, &ve):
		details := make([]fieldDetail, len(ve.Fields))
		for i, f := range ve.Fields {
			details[i] = fieldDetail{Field: f.Field, Message: f.Message}
		}
		writeError(c, http.StatusUnprocessableEntity, "validation_failed", "One or more fields are invalid.", details...)
	case errors.Is(err, domain.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "The resource does not exist.")
	case errors.Is(err, domain.ErrEmailTaken):
		writeError(c, http.StatusConflict, "email_taken", "An account with this email already exists.")
	case errors.Is(err, domain.ErrIdempotencyConflict):
		writeError(c, http.StatusConflict, "idempotency_key_conflict", "This Idempotency-Key was already used with a different request body.")
	case errors.Is(err, domain.ErrNotReplayable):
		writeError(c, http.StatusConflict, "delivery_not_replayable", "Only succeeded or dead deliveries can be replayed; this one is still pending or in flight.")
	case errors.Is(err, domain.ErrEndpointDisabled):
		writeError(c, http.StatusConflict, "endpoint_disabled", "The endpoint is disabled or deleted.")
	case errors.Is(err, domain.ErrInvalidCredentials):
		writeError(c, http.StatusUnauthorized, "invalid_credentials", "Invalid email or password.")
	default:
		a.log.Error("request failed",
			slog.String("request_id", c.GetString(requestIDKey)),
			slog.String("route", c.FullPath()),
			slog.Any("error", err),
		)
		writeError(c, http.StatusInternalServerError, "internal_error", "Internal server error.")
	}
}
