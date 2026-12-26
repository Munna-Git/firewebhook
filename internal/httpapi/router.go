// Package httpapi contains the Gin router, middleware and handlers.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Munna-Git/firewebhook/internal/app"
)

// ReadinessFunc reports whether the service's dependencies are usable.
// *pgxpool.Pool.Ping satisfies it.
type ReadinessFunc func(ctx context.Context) error

// SessionVerifier turns a session token into a user ID.
type SessionVerifier interface {
	Verify(token string) (userID string, err error)
}

// Deps is everything the router needs. Build it in internal/server.
type Deps struct {
	Logger    *slog.Logger
	Ready     ReadinessFunc
	Prod      bool
	Sessions  SessionVerifier
	Auth      *app.Auth
	Projects  *app.Projects
	APIKeys   *app.APIKeys
	Endpoints *app.Endpoints
}

// api groups the handlers and their dependencies.
type api struct {
	log       *slog.Logger
	auth      *app.Auth
	projects  *app.Projects
	apiKeys   *app.APIKeys
	endpoints *app.Endpoints
}

// NewRouter builds the HTTP router.
func NewRouter(d Deps) *gin.Engine {
	// Release mode silences Gin's debug banner and route table. Our own
	// structured access log is what we use to see requests.
	gin.SetMode(gin.ReleaseMode)

	r := gin.New()
	r.Use(requestID(), accessLog(d.Logger), recoverPanics(d.Logger))

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	r.GET("/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := d.Ready(ctx); err != nil {
			d.Logger.Warn("readiness check failed",
				slog.String("request_id", c.GetString(requestIDKey)),
				slog.Any("error", err),
			)
			writeError(c, http.StatusServiceUnavailable, "not_ready", "A dependency is unavailable.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})

	a := &api{log: d.Logger, auth: d.Auth, projects: d.Projects, apiKeys: d.APIKeys, endpoints: d.Endpoints}

	v1 := r.Group("/v1")
	v1.POST("/auth/signup", a.signup)
	v1.POST("/auth/login", a.login)

	// Dashboard routes: a session token is required.
	session := v1.Group("", requireSession(d.Sessions))
	session.GET("/auth/me", a.me)

	session.GET("/projects", a.listProjects)
	session.POST("/projects", a.createProject)
	session.GET("/projects/:project_id", a.getProject)
	session.PATCH("/projects/:project_id", a.updateProject)

	session.GET("/projects/:project_id/api-keys", a.listAPIKeys)
	session.POST("/projects/:project_id/api-keys", a.createAPIKey)
	session.DELETE("/projects/:project_id/api-keys/:api_key_id", a.revokeAPIKey)

	// Project routes: an API key, or a session token plus X-Project-ID.
	project := v1.Group("", requireProject(d.Sessions, d.APIKeys, d.Projects))
	project.GET("/endpoints", a.listEndpoints)
	project.POST("/endpoints", a.createEndpoint)
	project.GET("/endpoints/:endpoint_id", a.getEndpoint)
	project.PATCH("/endpoints/:endpoint_id", a.updateEndpoint)
	project.DELETE("/endpoints/:endpoint_id", a.deleteEndpoint)
	project.GET("/endpoints/:endpoint_id/secret", a.getEndpointSecrets)
	project.POST("/endpoints/:endpoint_id/rotate-secret", a.rotateEndpointSecret)

	return r
}
