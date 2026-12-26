// Package sender performs the outgoing webhook HTTP requests.
//
// Its job beyond "POST some bytes" is safety: it never follows redirects,
// ignores proxy environment variables, bounds every request by a timeout, and
// refuses to connect to private or reserved addresses at the moment of
// connecting (which is what defeats DNS rebinding).
package sender

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/Munna-Git/firewebhook/internal/app"
	"github.com/Munna-Git/firewebhook/internal/security"
)

const (
	// maxSnippet is how much of a response body is kept for the delivery log.
	maxSnippet = 4096
	// maxDrain is how much more body is read (and thrown away) so the
	// connection can be reused, without letting a receiver stream forever.
	maxDrain = 64 << 10
	// maxErrorLen caps error text stored with an attempt.
	maxErrorLen = 500
)

var errBlockedAddress = errors.New("destination address is not allowed")

// Options configures a Sender.
type Options struct {
	// AllowLocal (development only) permits private and loopback addresses.
	AllowLocal bool
	UserAgent  string
}

// Sender implements app.Sender.
type Sender struct {
	client    *http.Client
	userAgent string
}

// New creates a Sender.
func New(o Options) *Sender {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if !o.AllowLocal {
		// Control runs after DNS resolution, with the exact IP about to be
		// connected to. Checking here, rather than only when the URL was
		// registered, is what stops a hostname that later resolves to an
		// internal address (DNS rebinding).
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return errBlockedAddress
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || security.IsBlockedAddr(ip) {
				return errBlockedAddress
			}
			return nil
		}
	}

	transport := &http.Transport{
		// Never honour HTTP_PROXY and friends: the dial check above would
		// then judge the proxy's address, not the destination's.
		Proxy:                  nil,
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           100,
		MaxIdleConnsPerHost:    2,
		IdleConnTimeout:        30 * time.Second,
		TLSHandshakeTimeout:    10 * time.Second,
		ExpectContinueTimeout:  time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}

	ua := o.UserAgent
	if ua == "" {
		ua = "FireWebhook/1.0"
	}
	return &Sender{
		userAgent: ua,
		client: &http.Client{
			Transport: transport,
			// A redirect is returned as the response, not followed.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Send POSTs req.Body to req.URL and reports what happened. It never returns
// an error: every outcome, including failures, is a SendResult.
func (s *Sender) Send(ctx context.Context, req app.SendRequest) app.SendResult {
	start := time.Now()

	reqCtx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, req.URL, bytes.NewReader(req.Body))
	if err != nil {
		return app.SendResult{Error: truncate("invalid request: " + err.Error()), Duration: time.Since(start)}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("User-Agent", s.userAgent)
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}

	resp, err := s.client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil { // the caller gave up (worker shutdown), not the receiver
			return app.SendResult{Canceled: true, Duration: time.Since(start)}
		}
		return app.SendResult{Error: describe(err, req.Timeout), Duration: time.Since(start)}
	}
	defer func() { _ = resp.Body.Close() }()

	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxSnippet))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrain))

	res := app.SendResult{
		StatusCode:  resp.StatusCode,
		BodySnippet: sanitize(string(snippet)),
		Duration:    time.Since(start),
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		if d, ok := ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now()); ok {
			res.RetryAfter = d
		}
	}
	return res
}

// describe turns a transport error into text safe to show the user.
func describe(err error, timeout time.Duration) string {
	switch {
	case errors.Is(err, errBlockedAddress):
		return "destination address is not allowed (private, loopback or reserved)"
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Sprintf("request timed out after %s", timeout)
	default:
		return truncate(sanitize(err.Error()))
	}
}

// sanitize makes s storable in a PostgreSQL text column: valid UTF-8, no NUL.
func sanitize(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	return strings.ReplaceAll(s, "\x00", "")
}

func truncate(s string) string {
	if len(s) <= maxErrorLen {
		return s
	}
	return strings.ToValidUTF8(s[:maxErrorLen], "") + "..."
}
