// Package obs holds observability setup: structured logging now, Prometheus
// metrics later.
package obs

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
)

// NewLogger builds the process-wide structured logger. format is "json" or
// "text"; level is debug, info, warn or error. Every record carries the
// service name so API and worker logs can be told apart once aggregated.
//
// Conventions for the rest of the codebase: pass the logger in explicitly,
// log with key/value pairs (request_id, project_id, delivery_id, attempt),
// and never log secrets, API keys or full payloads.
func NewLogger(w io.Writer, level, format, service string) (*slog.Logger, error) {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(strings.ToUpper(level))); err != nil {
		return nil, fmt.Errorf("invalid log level %q: %w", level, err)
	}

	opts := &slog.HandlerOptions{Level: lvl}
	var h slog.Handler
	switch strings.ToLower(format) {
	case "json":
		h = slog.NewJSONHandler(w, opts)
	case "text":
		h = slog.NewTextHandler(w, opts)
	default:
		return nil, fmt.Errorf("invalid log format %q (want json or text)", format)
	}

	return slog.New(h).With("service", service), nil
}
