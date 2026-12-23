package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

// maxBodyBytes caps every request body. Event ingestion (a later batch) uses
// the same limit, which is the 256 KB documented in the API spec.
const maxBodyBytes = 256 << 10

// decodeJSON reads the request body into dst, rejecting unknown fields and
// trailing data. On failure it writes the error response and returns false.
func decodeJSON(c *gin.Context, dst any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()

	err := dec.Decode(dst)
	if err == nil {
		// A second JSON value (or garbage) after the first is a client bug.
		if _, more := dec.Token(); !errors.Is(more, io.EOF) {
			err = errors.New("unexpected data after the JSON body")
		}
	}
	if err == nil {
		return true
	}

	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeError(c, http.StatusRequestEntityTooLarge, "payload_too_large", "Request body exceeds the 256 KB limit.")
	case errors.Is(err, io.EOF):
		writeError(c, http.StatusBadRequest, "invalid_json", "A JSON request body is required.")
	default:
		writeError(c, http.StatusBadRequest, "invalid_json", "Invalid request body: "+err.Error()+".")
	}
	return false
}
