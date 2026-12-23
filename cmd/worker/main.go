// Command worker claims due deliveries from PostgreSQL and sends them.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Munna-Git/firewebhook/internal/config"
	"github.com/Munna-Git/firewebhook/internal/obs"
	"github.com/Munna-Git/firewebhook/internal/store/postgres"
)

func main() {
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	logger.Info("worker started",
		slog.Int("concurrency", cfg.WorkerConcurrency),
		slog.Duration("poll_interval", cfg.WorkerPollInterval),
		slog.Duration("lease", cfg.LeaseDuration),
	)

	// Week 5 replaces this wait with the claim -> send -> record loop, and
	// week 6 adds the reaper. The shape stays the same: run until ctx is
	// cancelled, then stop claiming and let in-flight work finish.
	<-ctx.Done()

	logger.Info("shutdown signal received")
	return nil
}
