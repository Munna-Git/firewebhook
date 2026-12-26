package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

// clearEnv blanks every variable Load reads so tests do not depend on the
// developer's shell.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"APP_ENV", "LOG_LEVEL", "LOG_FORMAT", "DATABASE_URL", "HTTP_ADDR",
		"SHUTDOWN_TIMEOUT", "JWT_SECRET", "SESSION_TTL", "SECRETS_ENCRYPTION_KEY", "ALLOW_LOCAL_DESTINATIONS",
		"DB_MAX_CONNS", "RATE_LIMIT_RPS", "TRUSTED_PROXIES",
		"API_METRICS_ADDR", "WORKER_METRICS_ADDR", "RETENTION_INTERVAL",
		"WORKER_CONCURRENCY", "WORKER_POLL_INTERVAL",
		"WORKER_LEASE_DURATION", "WORKER_REAPER_INTERVAL",
	} {
		t.Setenv(k, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)
	c, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if c.Env != "dev" || c.LogFormat != "text" || c.HTTPAddr != ":8080" {
		t.Errorf("unexpected defaults: %+v", c)
	}
	if c.WorkerConcurrency != 10 || c.LeaseDuration != 60*time.Second {
		t.Errorf("unexpected worker defaults: %+v", c)
	}
}

func TestLoadProdDefaultsToJSONLogs(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "prod")
	c, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if c.LogFormat != "json" || !c.IsProd() {
		t.Errorf("want json logs in prod, got %+v", c)
	}
}

func TestLoadReportsAllMalformedValues(t *testing.T) {
	clearEnv(t)
	t.Setenv("WORKER_CONCURRENCY", "ten")
	t.Setenv("SHUTDOWN_TIMEOUT", "soon")
	t.Setenv("SECRETS_ENCRYPTION_KEY", "!!!not-base64!!!")
	t.Setenv("APP_ENV", "staging")

	_, err := Load()
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"WORKER_CONCURRENCY", "SHUTDOWN_TIMEOUT", "SECRETS_ENCRYPTION_KEY", "APP_ENV"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestValidateAPI(t *testing.T) {
	good := Config{
		DatabaseURL:     "postgres://x",
		SecretsKey:      make([]byte, 32),
		JWTSecret:       strings.Repeat("s", 32),
		SessionTTL:      time.Hour,
		HTTPAddr:        ":8080",
		ShutdownTimeout: time.Second,
		DBMaxConns:      20,
	}
	if err := good.ValidateAPI(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"no database", func(c *Config) { c.DatabaseURL = "" }, "DATABASE_URL"},
		{"short jwt secret", func(c *Config) { c.JWTSecret = "short" }, "JWT_SECRET"},
		{"local destinations in prod", func(c *Config) { c.Env = "prod"; c.AllowLocalDestinations = true }, "ALLOW_LOCAL_DESTINATIONS"},
		{"zero session ttl", func(c *Config) { c.SessionTTL = 0 }, "SESSION_TTL"},
		{"short encryption key", func(c *Config) { c.SecretsKey = make([]byte, 16) }, "SECRETS_ENCRYPTION_KEY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := good
			tt.mutate(&c)
			err := c.ValidateAPI()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("want error mentioning %s, got %v", tt.want, err)
			}
		})
	}
}

func TestValidateWorker(t *testing.T) {
	good := Config{
		DatabaseURL:        "postgres://x",
		SecretsKey:         make([]byte, 32),
		ShutdownTimeout:    time.Second,
		WorkerConcurrency:  4,
		WorkerPollInterval: time.Second,
		LeaseDuration:      60 * time.Second,
		ReaperInterval:     15 * time.Second,
		DBMaxConns:         20,
	}
	if err := good.ValidateWorker(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"zero concurrency", func(c *Config) { c.WorkerConcurrency = 0 }, "WORKER_CONCURRENCY"},
		{"lease shorter than max request timeout", func(c *Config) { c.LeaseDuration = 20 * time.Second }, "WORKER_LEASE_DURATION"},
		{"reaper slower than lease", func(c *Config) { c.ReaperInterval = 2 * time.Minute }, "WORKER_REAPER_INTERVAL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := good
			tt.mutate(&c)
			err := c.ValidateWorker()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("want error mentioning %s, got %v", tt.want, err)
			}
		})
	}
}

func TestWorkerDoesNotNeedJWTSecret(t *testing.T) {
	c := Config{
		DatabaseURL:        "postgres://x",
		SecretsKey:         make([]byte, 32),
		ShutdownTimeout:    time.Second,
		WorkerConcurrency:  1,
		WorkerPollInterval: time.Second,
		LeaseDuration:      MinLeaseDuration,
		ReaperInterval:     time.Second,
		DBMaxConns:         5,
	}
	if err := c.ValidateWorker(); err != nil {
		t.Fatalf("worker should not require JWT_SECRET: %v", err)
	}
}

func TestLoadParsesBool(t *testing.T) {
	clearEnv(t)
	t.Setenv("ALLOW_LOCAL_DESTINATIONS", "true")
	c, err := Load()
	if err != nil || !c.AllowLocalDestinations {
		t.Fatalf("want AllowLocalDestinations=true, got %+v, %v", c, err)
	}

	t.Setenv("ALLOW_LOCAL_DESTINATIONS", "maybe")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "ALLOW_LOCAL_DESTINATIONS") {
		t.Errorf("want a parse error, got %v", err)
	}
}

func TestLoadNewSettings(t *testing.T) {
	clearEnv(t)
	t.Setenv("RATE_LIMIT_RPS", "12.5")
	t.Setenv("TRUSTED_PROXIES", " 10.0.0.0/8, ,172.16.0.1 ")
	t.Setenv("DB_MAX_CONNS", "7")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.RateLimitPerSecond != 12.5 || c.DBMaxConns != 7 || len(c.TrustedProxies) != 2 || c.TrustedProxies[0] != "10.0.0.0/8" || c.TrustedProxies[1] != "172.16.0.1" {
		t.Errorf("unexpected config: %+v", c)
	}

	t.Setenv("RATE_LIMIT_RPS", "-1")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "RATE_LIMIT_RPS") {
		t.Errorf("negative rate accepted: %v", err)
	}
}

func TestLoadDefaultsForNewSettings(t *testing.T) {
	clearEnv(t)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.RateLimitPerSecond != 50 || c.DBMaxConns != 20 || len(c.TrustedProxies) != 0 {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestMetricsAndRetentionSettings(t *testing.T) {
	clearEnv(t) // sets every variable to "" ...
	for _, k := range []string{"API_METRICS_ADDR", "WORKER_METRICS_ADDR"} {
		_ = os.Unsetenv(k) // ... but for these, empty means "off", so unset them for the defaults
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.APIMetricsAddr != ":9101" || c.WorkerMetricsAddr != ":9102" || c.RetentionInterval != time.Hour {
		t.Errorf("defaults: %+v", c)
	}

	t.Setenv("API_METRICS_ADDR", "")
	t.Setenv("WORKER_METRICS_ADDR", "127.0.0.1:9999")
	t.Setenv("RETENTION_INTERVAL", "0")
	c, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.APIMetricsAddr != "" || c.WorkerMetricsAddr != "127.0.0.1:9999" || c.RetentionInterval != 0 {
		t.Errorf("explicit values: %+v", c)
	}

	t.Setenv("RETENTION_INTERVAL", "-1h")
	c, _ = Load()
	if err := c.ValidateWorker(); err == nil || !strings.Contains(err.Error(), "RETENTION_INTERVAL") {
		t.Errorf("negative retention interval accepted: %v", err)
	}
}
