// Command api runs the FireWebhook HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Munna-Git/firewebhook/internal/config"
	"github.com/Munna-Git/firewebhook/internal/obs"
	"github.com/Munna-Git/firewebhook/internal/server"
	"github.com/Munna-Git/firewebhook/internal/store/postgres"
)

func main() {
	// "api healthcheck": used by the container health check (distroless has no curl).
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if !obs.Healthcheck(obs.LocalURL(os.Getenv("HTTP_ADDR"), ":8080", "/readyz"), 3*time.Second) {
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := cfg.ValidateAPI(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}

	logger, err := obs.NewLogger(os.Stdout, cfg.LogLevel, cfg.LogFormat, "api")
	if err != nil {
		return err
	}
	slog.SetDefault(logger)

	// ctx is cancelled on Ctrl+C or SIGTERM (what Docker and Kubernetes send).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL, int32(cfg.DBMaxConns)) //nolint:gosec // validated small positive int
	if err != nil {
		return err
	}
	defer pool.Close()

	reg := obs.NewRegistry()
	httpMetrics := obs.NewHTTPMetrics(reg)
	if cfg.APIMetricsAddr != "" {
		metricsSrv, err := obs.StartMetricsServer(cfg.APIMetricsAddr, reg, logger)
		if err != nil {
			return fmt.Errorf("metrics server on %s: %w", cfg.APIMetricsAddr, err)
		}
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = metricsSrv.Stop(ctx)
		}()
	}

	handler, err := server.NewHandler(server.Options{
		Logger:                 logger,
		Pool:                   pool,
		JWTSecret:              cfg.JWTSecret,
		SessionTTL:             cfg.SessionTTL,
		SecretsKey:             cfg.SecretsKey,
		AllowLocalDestinations: cfg.AllowLocalDestinations,
		RateLimitPerSecond:     cfg.RateLimitPerSecond,
		TrustedProxies:         cfg.TrustedProxies,
		Metrics:                httpMetrics,
	})
	if err != nil {
		return err
	}
	if cfg.AllowLocalDestinations {
		logger.Warn("ALLOW_LOCAL_DESTINATIONS is on: SSRF protection is disabled (development only)")
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("api listening", slog.String("addr", cfg.HTTPAddr), slog.String("env", cfg.Env))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutdown signal received, draining requests")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	logger.Info("api stopped cleanly")
	return nil
}
