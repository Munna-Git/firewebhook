// Package server wires stores, services and the HTTP router together. Both
// cmd/api and the integration tests build the application through here, so
// tests exercise exactly what production runs.
package server

import (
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
	Prod       bool
}

// NewHandler builds the complete API.
func NewHandler(o Options) http.Handler {
	users := postgres.NewUserStore(o.Pool)
	projects := postgres.NewProjectStore(o.Pool)
	apiKeys := postgres.NewAPIKeyStore(o.Pool)

	sessions := security.NewSessionTokens(o.JWTSecret, o.SessionTTL)

	return httpapi.NewRouter(httpapi.Deps{
		Logger:   o.Logger,
		Ready:    o.Pool.Ping,
		Prod:     o.Prod,
		Sessions: sessions,
		Auth:     app.NewAuth(users, sessions),
		Projects: app.NewProjects(projects),
		APIKeys:  app.NewAPIKeys(apiKeys, projects),
	})
}
