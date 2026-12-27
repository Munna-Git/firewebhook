package obs

import (
	"context"
	"net"
	"net/http"
	"time"
)

// LocalURL turns a listen address such as ":8080" or "0.0.0.0:9102" into a
// URL for reaching that server from inside the same container or host.
// An empty addr uses def.
func LocalURL(addr, def, path string) string {
	if addr == "" {
		addr = def
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = "127.0.0.1", addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + path
}

// Healthcheck GETs url and reports whether it answered 200 within the timeout.
// The binaries expose it as a "healthcheck" subcommand, because the
// distroless images have no shell, curl or wget for a container health check.
func Healthcheck(url string, timeout time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
