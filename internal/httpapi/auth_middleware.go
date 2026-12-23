package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const userIDKey = "user_id"

// bearerToken extracts the token from "Authorization: Bearer <token>".
func bearerToken(c *gin.Context) (string, bool) {
	scheme, token, found := strings.Cut(c.GetHeader("Authorization"), " ")
	token = strings.TrimSpace(token)
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}

// requireSession rejects requests without a valid session token and stores
// the user ID for the handlers.
func requireSession(v SessionVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := bearerToken(c)
		if ok {
			if userID, err := v.Verify(token); err == nil {
				c.Set(userIDKey, userID)
				c.Next()
				return
			}
		}
		c.Header("WWW-Authenticate", "Bearer")
		writeError(c, http.StatusUnauthorized, "unauthorized", "Missing, invalid or expired session token.")
	}
}
