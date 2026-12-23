package httpapi

import (
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strconv"

	"github.com/gin-gonic/gin"
)

const (
	defaultLimit = 25
	maxLimit     = 100
)

// idPattern is the shape of every ID we generate: "<prefix>_<26 base32 chars>".
var idPattern = regexp.MustCompile(`^[a-z]{2,4}_[0-9A-HJKMNP-TV-Z]{26}$`)

// pageParams are the parsed limit and cursor of a list request.
type pageParams struct {
	Limit   int    // what the client asked for
	AfterID string // decoded cursor; "" for the first page
}

// parsePage reads ?limit= and ?cursor=. On failure it writes a 400 and
// returns false.
func parsePage(c *gin.Context) (pageParams, bool) {
	p := pageParams{Limit: defaultLimit}

	if raw := c.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxLimit {
			writeError(c, http.StatusBadRequest, "invalid_limit", "limit must be an integer between 1 and 100.")
			return p, false
		}
		p.Limit = n
	}
	if raw := c.Query("cursor"); raw != "" {
		id, err := decodeCursor(raw)
		if err != nil {
			writeError(c, http.StatusBadRequest, "invalid_cursor", "The cursor is not valid.")
			return p, false
		}
		p.AfterID = id
	}
	return p, true
}

// A cursor is just the last ID of the previous page, base64url-encoded so
// clients treat it as opaque. Results are ordered by ID descending, so
// "give me IDs below this one" is the next page.
func encodeCursor(id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(id))
}

func decodeCursor(s string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || !idPattern.Match(b) {
		return "", errors.New("invalid cursor")
	}
	return string(b), nil
}

// paginate trims the extra row fetched to detect a next page. Stores are asked
// for limit+1 rows; if they return more than limit, there is another page.
func paginate[T any](items []T, limit int, idOf func(T) string) ([]T, *string) {
	if len(items) <= limit {
		return items, nil
	}
	items = items[:limit]
	next := encodeCursor(idOf(items[limit-1]))
	return items, &next
}
