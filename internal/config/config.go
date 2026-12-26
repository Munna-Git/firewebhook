// Package config loads and validates runtime configuration from environment
// variables. Both binaries call Load, then the Validate method for the
// settings that binary actually needs, so a missing JWT secret never stops
// the worker from starting.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds every setting used by cmd/api and cmd/worker.
type Config struct {
	Env             string // "dev" or "prod"
	LogLevel        string // debug, info, warn, error
	LogFormat       string // text or json
	DatabaseURL     string
	HTTPAddr        string
	ShutdownTimeout time.Duration

	JWTSecret  string        // signs dashboard session tokens (API only)
	SessionTTL time.Duration // how long a dashboard session token lasts
	SecretsKey []byte        // 32-byte AES-256 key for endpoint secrets

	// APIMetricsAddr and WorkerMetricsAddr are where each process serves
	// /metrics. They are separate from the public API port so metrics are not
	// exposed to the internet by default. Empty disables the metrics server.
	APIMetricsAddr    string
	WorkerMetricsAddr string
	// RetentionInterval is how often a worker deletes data older than each
	// project's retention_days. Zero disables the retention job.
	RetentionInterval time.Duration

	// DBMaxConns caps the connection pool.
	DBMaxConns int
	// RateLimitPerSecond limits each project's API traffic; zero disables it.
	RateLimitPerSecond float64
	// TrustedProxies lists proxies whose X-Forwarded-For header is believed
	// (for client IPs). Empty means none. Set it when running behind a reverse proxy.
	TrustedProxies []string

	// AllowLocalDestinations lets endpoints use http and private addresses
	// (localhost, 10.x ...). Development only: it disables SSRF protection.
	AllowLocalDestinations bool

	WorkerConcurrency  int
	WorkerPollInterval time.Duration
	LeaseDuration      time.Duration
	ReaperInterval     time.Duration
}

// MinLeaseDuration must exceed the longest per-request timeout a project may
// configure (30s) plus margin. If a lease expired while a request was still
// running, the reaper would hand the same delivery to a second worker.
const MinLeaseDuration = 45 * time.Second

// IsProd reports whether the process runs in production mode.
func (c Config) IsProd() bool { return c.Env == "prod" }

// Load reads the environment. It returns every malformed value at once
// rather than stopping at the first.
func Load() (Config, error) {
	var l loader

	env := l.str("APP_ENV", "dev")
	defaultFormat := "text"
	if env == "prod" {
		defaultFormat = "json"
	}

	c := Config{
		Env:                    env,
		LogLevel:               strings.ToLower(l.str("LOG_LEVEL", "info")),
		LogFormat:              strings.ToLower(l.str("LOG_FORMAT", defaultFormat)),
		DatabaseURL:            l.str("DATABASE_URL", ""),
		HTTPAddr:               l.str("HTTP_ADDR", ":8080"),
		ShutdownTimeout:        l.duration("SHUTDOWN_TIMEOUT", 30*time.Second),
		JWTSecret:              l.str("JWT_SECRET", ""),
		SessionTTL:             l.duration("SESSION_TTL", 24*time.Hour),
		AllowLocalDestinations: l.boolean("ALLOW_LOCAL_DESTINATIONS", false),
		DBMaxConns:             l.integer("DB_MAX_CONNS", 20),
		APIMetricsAddr:         l.optional("API_METRICS_ADDR", ":9101"),
		WorkerMetricsAddr:      l.optional("WORKER_METRICS_ADDR", ":9102"),
		RetentionInterval:      l.duration("RETENTION_INTERVAL", time.Hour),
		RateLimitPerSecond:     l.float("RATE_LIMIT_RPS", 50),
		TrustedProxies:         l.list("TRUSTED_PROXIES"),
		WorkerConcurrency:      l.integer("WORKER_CONCURRENCY", 10),
		WorkerPollInterval:     l.duration("WORKER_POLL_INTERVAL", time.Second),
		LeaseDuration:          l.duration("WORKER_LEASE_DURATION", 60*time.Second),
		ReaperInterval:         l.duration("WORKER_REAPER_INTERVAL", 15*time.Second),
	}

	if raw := l.str("SECRETS_ENCRYPTION_KEY", ""); raw != "" {
		key, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			l.errs = append(l.errs, errors.New("SECRETS_ENCRYPTION_KEY: not valid base64"))
		} else {
			c.SecretsKey = key
		}
	}

	if c.Env != "dev" && c.Env != "prod" {
		l.errs = append(l.errs, fmt.Errorf("APP_ENV: must be dev or prod, got %q", c.Env))
	}
	if c.LogFormat != "text" && c.LogFormat != "json" {
		l.errs = append(l.errs, fmt.Errorf("LOG_FORMAT: must be text or json, got %q", c.LogFormat))
	}

	return c, errors.Join(l.errs...)
}

// ValidateAPI checks the settings cmd/api cannot run without.
func (c Config) ValidateAPI() error {
	var errs []error
	errs = append(errs, c.validateShared()...)
	if len(c.JWTSecret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET: required, at least 32 characters"))
	}
	if c.SessionTTL <= 0 {
		errs = append(errs, errors.New("SESSION_TTL: must be positive"))
	}
	if c.HTTPAddr == "" {
		errs = append(errs, errors.New("HTTP_ADDR: must not be empty"))
	}
	return errors.Join(errs...)
}

// ValidateWorker checks the settings cmd/worker cannot run without.
func (c Config) ValidateWorker() error {
	var errs []error
	errs = append(errs, c.validateShared()...)
	if c.WorkerConcurrency < 1 {
		errs = append(errs, errors.New("WORKER_CONCURRENCY: must be at least 1"))
	}
	if c.WorkerPollInterval <= 0 {
		errs = append(errs, errors.New("WORKER_POLL_INTERVAL: must be positive"))
	}
	if c.LeaseDuration < MinLeaseDuration {
		errs = append(errs, fmt.Errorf("WORKER_LEASE_DURATION: must be at least %s", MinLeaseDuration))
	}
	if c.RetentionInterval < 0 {
		errs = append(errs, errors.New("RETENTION_INTERVAL: must not be negative (0 disables the retention job)"))
	}
	if c.ReaperInterval <= 0 || c.ReaperInterval >= c.LeaseDuration {
		errs = append(errs, errors.New("WORKER_REAPER_INTERVAL: must be positive and shorter than the lease"))
	}
	return errors.Join(errs...)
}

func (c Config) validateShared() []error {
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL: required"))
	}
	if len(c.SecretsKey) != 32 {
		errs = append(errs, errors.New("SECRETS_ENCRYPTION_KEY: required, base64 of exactly 32 bytes (openssl rand -base64 32)"))
	}
	if c.ShutdownTimeout <= 0 {
		errs = append(errs, errors.New("SHUTDOWN_TIMEOUT: must be positive"))
	}
	if c.DBMaxConns < 1 {
		errs = append(errs, errors.New("DB_MAX_CONNS: must be at least 1"))
	}
	if c.AllowLocalDestinations && c.IsProd() {
		errs = append(errs, errors.New("ALLOW_LOCAL_DESTINATIONS: must be false when APP_ENV=prod (it disables SSRF protection)"))
	}
	return errs
}

// loader collects parse errors while reading variables.
type loader struct{ errs []error }

// str returns the variable, or def when it is unset or empty.
func (l *loader) str(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func (l *loader) integer(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %q is not an integer", key, v))
		return def
	}
	return n
}

func (l *loader) float(key string, def float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 {
		l.errs = append(l.errs, fmt.Errorf("%s: %q is not a non-negative number", key, v))
		return def
	}
	return f
}

// optional is str for settings where an explicitly empty value means "off":
// unset gives def, set-but-empty gives "".
func (l *loader) optional(key, def string) string {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	return strings.TrimSpace(v)
}

// list reads a comma-separated variable, trimming blanks and empty items.
func (l *loader) list(key string) []string {
	var out []string
	for _, part := range strings.Split(os.Getenv(key), ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (l *loader) boolean(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %q is not true or false", key, v))
		return def
	}
	return b
}

func (l *loader) duration(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s: %q is not a duration like 5s or 2m", key, v))
		return def
	}
	return d
}
