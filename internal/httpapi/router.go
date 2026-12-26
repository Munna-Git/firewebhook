// Package httpapi contains the Gin router, middleware and handlers.
package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Munna-Git/firewebhook/internal/app"
	"github.com/Munna-Git/firewebhook/internal/obs"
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
	Logger     *slog.Logger
	Ready      ReadinessFunc
	Sessions   SessionVerifier
	Auth       *app.Auth
	Projects   *app.Projects
	APIKeys    *app.APIKeys
	Endpoints  *app.Endpoints
	Events     *app.Events
	Deliveries *app.Deliveries

	// RateLimitPerSecond limits each project's API traffic (burst is twice
	// that). Zero disables the limit.
	RateLimitPerSecond float64
	// Metrics records request and ingestion metrics; nil records nothing.
	Metrics *obs.HTTPMetrics

	// TrustedProxies lists the proxies whose X-Forwarded-For header may be
	// believed when working out a client's IP. Empty means trust none: the
	// socket address is used, so the header cannot be used to dodge rate limits.
	TrustedProxies []string
}

// api groups the handlers and their dependencies.
type api struct {
	log        *slog.Logger
	auth       *app.Auth
	projects   *app.Projects
	apiKeys    *app.APIKeys
	endpoints  *app.Endpoints
	events     *app.Events
	deliveries *app.Deliveries
	metrics    *obs.HTTPMetrics
}

// authBurst and authPerMinute limit signup and login attempts per client IP:
// ten at once, then ten a minute. This is what makes password guessing slow.
const (
	authBurst     = 10
	authPerMinute = 10
)

// NewRouter builds the HTTP router.
func NewRouter(d Deps) (*gin.Engine, error) {
	// Release mode silences Gin's debug banner and route table. Our own
	// structured access log is what we use to see requests.
	gin.SetMode(gin.ReleaseMode)

	r := gin.New()
	if err := r.SetTrustedProxies(d.TrustedProxies); err != nil {
		return nil, fmt.Errorf("invalid trusted proxies: %w", err)
	}
	r.Use(requestID(), observe(d.Metrics), accessLog(d.Logger), recoverPanics(d.Logger))

	// Unknown paths get the documented JSON error, not Gin's plain-text page.
	r.NoRoute(func(c *gin.Context) {
		writeError(c, http.StatusNotFound, "not_found", "No such endpoint. See docs/openapi.yaml for the API.")
	})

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

	a := &api{
		log: d.Logger, auth: d.Auth, projects: d.Projects, apiKeys: d.APIKeys,
		endpoints: d.Endpoints, events: d.Events, deliveries: d.Deliveries,
		metrics: d.Metrics,
	}

	var projectLimiter *rateLimiter
	if d.RateLimitPerSecond > 0 {
		burst := int(2 * d.RateLimitPerSecond)
		if burst < 1 {
			burst = 1
		}
		projectLimiter = newRateLimiter(d.RateLimitPerSecond, burst)
	}
	authLimit := rateLimit(newRateLimiter(authPerMinute/60.0, authBurst), clientIPKey)
	projectLimit := rateLimit(projectLimiter, projectKey)

	v1 := r.Group("/v1")
	v1.POST("/auth/signup", authLimit, a.signup)
	v1.POST("/auth/login", authLimit, a.login)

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

	// Event ingestion: API key only.
	ingest := v1.Group("", requireAPIKey(d.APIKeys), projectLimit)
	ingest.POST("/events", a.createEvent)

	// Project routes: an API key, or a session token plus X-Project-ID.
	project := v1.Group("", requireProject(d.Sessions, d.APIKeys, d.Projects), projectLimit)
	project.GET("/endpoints", a.listEndpoints)
	project.POST("/endpoints", a.createEndpoint)
	project.GET("/endpoints/:endpoint_id", a.getEndpoint)
	project.PATCH("/endpoints/:endpoint_id", a.updateEndpoint)
	project.DELETE("/endpoints/:endpoint_id", a.deleteEndpoint)
	project.GET("/endpoints/:endpoint_id/secret", a.getEndpointSecrets)
	project.POST("/endpoints/:endpoint_id/rotate-secret", a.rotateEndpointSecret)
	project.POST("/endpoints/:endpoint_id/test", a.sendTestEvent)

	project.GET("/events", a.listEvents)
	project.GET("/events/:event_id", a.getEvent)
	project.POST("/events/:event_id/replay", a.replayEvent)

	project.GET("/deliveries", a.listDeliveries)
	project.GET("/deliveries/:delivery_id", a.getDelivery)
	project.POST("/deliveries/:delivery_id/replay", a.replayDelivery)

	return r, nil
}
