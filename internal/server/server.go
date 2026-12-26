// Package server wires stores, services and the HTTP router together. Both
// cmd/api and the integration tests build the application through here, so
// tests exercise exactly what production runs.
package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Munna-Git/firewebhook/internal/app"
	"github.com/Munna-Git/firewebhook/internal/httpapi"
	"github.com/Munna-Git/firewebhook/internal/security"
	"github.com/Munna-Git/firewebhook/internal/store/postgres"
)

// Options configures the API handler.
type Options struct {
	Logger     *slog.Logger
	Pool       *pgxpool.Pool
	JWTSecret  string
	SessionTTL time.Duration

	// SecretsKey is the 32-byte key that encrypts endpoint signing secrets.
	SecretsKey []byte
	// AllowLocalDestinations (development only) lets endpoints use http and
	// private addresses such as localhost.
	AllowLocalDestinations bool
	// Resolver overrides DNS lookups when validating endpoint URLs (tests).
	Resolver security.Resolver
}

// NewHandler builds the complete API. It fails only on invalid configuration,
// such as a secrets key of the wrong length.
func NewHandler(o Options) (http.Handler, error) {
	box, err := security.NewSecretBox(o.SecretsKey)
	if err != nil {
		return nil, fmt.Errorf("secrets key: %w", err)
	}

	users := postgres.NewUserStore(o.Pool)
	projects := postgres.NewProjectStore(o.Pool)
	apiKeys := postgres.NewAPIKeyStore(o.Pool)
	endpoints := postgres.NewEndpointStore(o.Pool)
	audit := postgres.NewAuditStore(o.Pool)
	urls := security.NewURLValidator(o.AllowLocalDestinations, o.Resolver)

	sessions := security.NewSessionTokens(o.JWTSecret, o.SessionTTL)

	return httpapi.NewRouter(httpapi.Deps{
		Logger:   o.Logger,
		Ready:    o.Pool.Ping,
		Sessions: sessions,
		Auth:     app.NewAuth(users, sessions),
		Projects: app.NewProjects(projects),
		APIKeys:  app.NewAPIKeys(apiKeys, projects),

		Endpoints: app.NewEndpoints(endpoints, audit, box, urls),
	}), nil
}
