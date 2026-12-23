package httpapi

import "github.com/gin-gonic/gin"

const requestIDKey = "request_id"

// errorBody matches the Error schema in docs/openapi.yaml.
type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string        `json:"code"`
	Message   string        `json:"message"`
	RequestID string        `json:"request_id"`
	Details   []fieldDetail `json:"details,omitempty"`
}

type fieldDetail struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// writeError sends a JSON error in the documented shape and stops the
// handler chain. Use it for every error response so clients can rely on
// the schema.
func writeError(c *gin.Context, status int, code, message string, details ...fieldDetail) {
	c.AbortWithStatusJSON(status, errorBody{Error: errorDetail{
		Code:      code,
		Message:   message,
		RequestID: c.GetString(requestIDKey),
		Details:   details,
	}})
}
