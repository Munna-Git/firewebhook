// Command worker claims due deliveries from PostgreSQL and sends them.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Munna-Git/firewebhook/internal/config"
	"github.com/Munna-Git/firewebhook/internal/obs"
	"github.com/Munna-Git/firewebhook/internal/store/postgres"
	"github.com/Munna-Git/firewebhook/internal/worker"
)

func main() {
	// "worker healthcheck": asks the worker's metrics server (WORKER_METRICS_ADDR)
	// whether the process is up. Used by the container health check.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		addr, set := os.LookupEnv("WORKER_METRICS_ADDR")
		if !set {
			addr = ":9102"
		}
		if addr == "" || !obs.Healthcheck(obs.LocalURL(addr, ":9102", "/healthz"), 3*time.Second) {
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := cfg.ValidateWorker(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}

	logger, err := obs.NewLogger(os.Stdout, cfg.LogLevel, cfg.LogFormat, "worker")
	if err != nil {
		return err
	}
	slog.SetDefault(logger)

	// ctx is cancelled on Ctrl+C or SIGTERM. The worker then stops claiming,
	// finishes what is in flight (up to SHUTDOWN_TIMEOUT) and returns.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL, int32(cfg.DBMaxConns)) //nolint:gosec // validated small positive int
	if err != nil {
		return err
	}
	defer pool.Close()

	if cfg.AllowLocalDestinations {
		logger.Warn("ALLOW_LOCAL_DESTINATIONS is on: SSRF protection is disabled (development only)")
	}

	reg := obs.NewRegistry()
	workerMetrics := obs.NewWorkerMetrics(reg)
	reg.MustRegister(obs.NewQueueCollector(postgres.NewDeliveryStore(pool).QueueStats))
	if cfg.WorkerMetricsAddr != "" {
		metricsSrv, err := obs.StartMetricsServer(cfg.WorkerMetricsAddr, reg, logger)
		if err != nil {
			return fmt.Errorf("metrics server on %s: %w", cfg.WorkerMetricsAddr, err)
		}
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = metricsSrv.Stop(ctx)
		}()
	}

	w, err := worker.New(worker.Options{
		Logger:                 logger,
		Pool:                   pool,
		SecretsKey:             cfg.SecretsKey,
		AllowLocalDestinations: cfg.AllowLocalDestinations,
		Concurrency:            cfg.WorkerConcurrency,
		PollInterval:           cfg.WorkerPollInterval,
		Lease:                  cfg.LeaseDuration,
		ReaperInterval:         cfg.ReaperInterval,
		ShutdownTimeout:        cfg.ShutdownTimeout,
		RetentionInterval:      cfg.RetentionInterval,
		Metrics:                workerMetrics,
	})
	if err != nil {
		return err
	}
	return w.Run(ctx)
}
