package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Munna-Git/firewebhook/internal/app"
	"github.com/Munna-Git/firewebhook/internal/security"
)

// Keys under which the auth middleware stores who is calling.
const (
	userIDKey    = "user_id"    // set by requireSession and by requireProject for sessions
	projectIDKey = "project_id" // set by requireProject
	actorKey     = "actor"      // "user:<id>" or "api_key:<id>", for the audit log
)

// bearerToken extracts the token from "Authorization: Bearer <token>".
func bearerToken(c *gin.Context) (string, bool) {
	scheme, token, found := strings.Cut(c.GetHeader("Authorization"), " ")
	token = strings.TrimSpace(token)
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}

func unauthorized(c *gin.Context, message string) {
	c.Header("WWW-Authenticate", "Bearer")
	writeError(c, http.StatusUnauthorized, "unauthorized", message)
}

// requireSession accepts only a dashboard session token. API keys are
// refused: managing projects and keys is an account-level action.
func requireSession(v SessionVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := bearerToken(c)
		if ok && !security.LooksLikeAPIKey(token) {
			if userID, err := v.Verify(token); err == nil {
				c.Set(userIDKey, userID)
				c.Set(actorKey, "user:"+userID)
				c.Next()
				return
			}
		}
		unauthorized(c, "Missing, invalid or expired session token.")
	}
}

// requireAPIKey accepts only an API key. Event ingestion uses it: sending
// events is something a backend does, not a dashboard user.
func requireAPIKey(keys *app.APIKeys) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := bearerToken(c)
		if !ok || !security.LooksLikeAPIKey(token) {
			unauthorized(c, "An API key is required (Authorization: Bearer fwk_...).")
			return
		}
		if !authenticateKey(c, keys, token) {
			return
		}
		c.Next()
	}
}

// authenticateKey resolves an API key and stores the project and actor. On
// failure it writes the 401 and returns false.
func authenticateKey(c *gin.Context, keys *app.APIKeys, token string) bool {
	key, err := keys.Authenticate(c.Request.Context(), token)
	if err != nil {
		unauthorized(c, "Invalid or revoked API key.")
		return false
	}
	c.Set(projectIDKey, key.ProjectID)
	c.Set(actorKey, "api_key:"+key.ID)
	return true
}

// requireProject accepts either credential and resolves the project the
// request acts on:
//
//   - an API key (fwk_...) belongs to exactly one project, so the project is
//     implied and any X-Project-ID header is ignored;
//   - a session token can reach several projects, so the X-Project-ID header is
//     required and the project must belong to the user. Someone else's project
//     is reported as 404, the same as one that does not exist.
func requireProject(v SessionVerifier, keys *app.APIKeys, projects *app.Projects) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := bearerToken(c)
		if !ok {
			unauthorized(c, "Missing or malformed Authorization header.")
			return
		}

		if security.LooksLikeAPIKey(token) {
			if authenticateKey(c, keys, token) {
				c.Next()
			}
			return
		}

		userID, err := v.Verify(token)
		if err != nil {
			unauthorized(c, "Invalid or expired session token.")
			return
		}
		projectID := c.GetHeader("X-Project-ID")
		if projectID == "" {
			writeError(c, http.StatusBadRequest, "project_required", "Send the X-Project-ID header when authenticating with a session token.")
			return
		}
		p, err := projects.Get(c.Request.Context(), userID, projectID)
		if err != nil {
			writeError(c, http.StatusNotFound, "not_found", "The resource does not exist.")
			return
		}
		c.Set(userIDKey, userID)
		c.Set(projectIDKey, p.ID)
		c.Set(actorKey, "user:"+userID)
		c.Next()
	}
}
