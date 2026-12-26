package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

// maxBodyBytes caps every request body. Event ingestion (a later batch) uses
// the same limit, which is the 256 KB documented in the API spec.
const maxBodyBytes = 256 << 10

// readBody reads the whole body, enforcing maxBodyBytes. On failure it writes
// the error response and returns false.
func readBody(c *gin.Context) ([]byte, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(c, http.StatusRequestEntityTooLarge, "payload_too_large", "Request body exceeds the 256 KB limit.")
		} else {
			writeError(c, http.StatusBadRequest, "invalid_body", "The request body could not be read.")
		}
		return nil, false
	}
	return body, true
}

// decodeJSON reads a required JSON body into dst, rejecting unknown fields
// and trailing data. On failure it writes the error response, returns false.
func decodeJSON(c *gin.Context, dst any) bool {
	body, ok := readBody(c)
	if !ok {
		return false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		writeError(c, http.StatusBadRequest, "invalid_json", "A JSON request body is required.")
		return false
	}
	return parseStrict(c, body, dst)
}

// decodeOptionalJSON is decodeJSON for endpoints where the body may be empty.
func decodeOptionalJSON(c *gin.Context, dst any) bool {
	body, ok := readBody(c)
	if !ok {
		return false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return true
	}
	return parseStrict(c, body, dst)
}

func parseStrict(c *gin.Context, body []byte, dst any) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()

	err := dec.Decode(dst)
	if err == nil {
		// A second JSON value (or garbage) after the first is a client bug.
		if _, more := dec.Token(); !errors.Is(more, io.EOF) {
			err = errors.New("unexpected data after the JSON body")
		}
	}
	if err != nil {
		writeError(c, http.StatusBadRequest, "invalid_json", "Invalid request body: "+err.Error()+".")
		return false
	}
	return true
}
