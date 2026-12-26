// Package integration tests the API end to end against a real PostgreSQL,
// through the same wiring production uses.
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Munna-Git/firewebhook/internal/server"
	"github.com/Munna-Git/firewebhook/internal/testutil"
)

type testServer struct {
	t       *testing.T
	handler http.Handler
	pool    *pgxpool.Pool
}

// fakeResolver stands in for DNS so tests never touch the network. Names not
// listed here do not resolve.
type fakeResolver map[string][]string

func (f fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	ips, ok := f[host]
	if !ok {
		return nil, errors.New("no such host")
	}
	out := make([]netip.Addr, len(ips))
	for i, s := range ips {
		out[i] = netip.MustParseAddr(s)
	}
	return out, nil
}

var testDNS = fakeResolver{
	"hooks.example.com":    {"93.184.216.34"},
	"v6.example.com":       {"2606:4700:4700::1111"},
	"internal.example.com": {"10.0.0.5"},
	"meta.example.com":     {"169.254.169.254"},
	"rebind.example.com":   {"93.184.216.34", "127.0.0.1"},
}

type serverOption func(*server.Options)

// withLocalDestinations turns on the development-only SSRF bypass.
func withLocalDestinations() serverOption {
	return func(o *server.Options) { o.AllowLocalDestinations = true }
}

// withRateLimit sets the per-project limit (requests per second).
func withRateLimit(rps float64) serverOption {
	return func(o *server.Options) { o.RateLimitPerSecond = rps }
}

func newServer(t *testing.T, opts ...serverOption) *testServer {
	t.Helper()
	pool := testutil.NewDB(t)
	o := server.Options{
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Pool:       pool,
		JWTSecret:  "integration-test-secret-0123456789",
		SessionTTL: time.Hour,
		SecretsKey: []byte("0123456789abcdef0123456789abcdef"),
		Resolver:   testDNS,
	}
	for _, opt := range opts {
		opt(&o)
	}
	h, err := server.NewHandler(o)
	if err != nil {
		t.Fatalf("build handler: %v", err)
	}
	return &testServer{t: t, handler: h, pool: pool}
}

// response is a decoded API response.
type response struct {
	Status int
	Body   map[string]any
	Raw    []byte // the body exactly as sent
	Header http.Header
}

// do sends a request. body may be nil, a string (sent as-is) or a value to
// marshal. token, if set, is sent as a bearer token.
func (s *testServer) do(method, path string, body any, token string) response {
	s.t.Helper()
	return s.doWith(method, path, body, token, nil)
}

// doWith is do plus extra request headers.
func (s *testServer) doWith(method, path string, body any, token string, headers map[string]string) response {
	s.t.Helper()

	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = bytes.NewBufferString(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			s.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}

	req := httptest.NewRequestWithContext(context.Background(), method, path, reader)
	if reader != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, req)

	resp := response{Status: w.Code, Header: w.Header(), Raw: w.Body.Bytes()}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &resp.Body); err != nil {
			s.t.Fatalf("%s %s: response is not a JSON object: %v\n%s", method, path, err, w.Body.String())
		}
	}
	return resp
}

// signup creates an account and returns its session token and user ID.
func (s *testServer) signup(email string) (token, userID string) {
	s.t.Helper()
	r := s.do("POST", "/v1/auth/signup", map[string]string{"email": email, "password": "a-long-enough-password"}, "")
	if r.Status != http.StatusCreated {
		s.t.Fatalf("signup %s: status %d body %v", email, r.Status, r.Body)
	}
	return r.Body["token"].(string), r.Body["user"].(map[string]any)["id"].(string)
}

// createProject creates a project and returns its ID.
func (s *testServer) createProject(token, name string) string {
	s.t.Helper()
	r := s.do("POST", "/v1/projects", map[string]any{"name": name}, token)
	if r.Status != http.StatusCreated {
		s.t.Fatalf("create project: status %d body %v", r.Status, r.Body)
	}
	return r.Body["id"].(string)
}

// newAPIKey creates an API key for a project and returns the raw key.
func (s *testServer) newAPIKey(sessionToken, projectID string) string {
	s.t.Helper()
	r := s.do("POST", "/v1/projects/"+projectID+"/api-keys", map[string]any{"name": "test"}, sessionToken)
	if r.Status != http.StatusCreated {
		s.t.Fatalf("create api key: %d %v", r.Status, r.Body)
	}
	return r.Body["key"].(string)
}

// project signs a user up, creates a project, and returns everything a test
// needs to act as that project.
type project struct {
	Session string // dashboard session token
	UserID  string
	ID      string // project ID
	Key     string // API key
}

func (s *testServer) newProject(email string) project {
	s.t.Helper()
	token, userID := s.signup(email)
	id := s.createProject(token, "project of "+email)
	return project{Session: token, UserID: userID, ID: id, Key: s.newAPIKey(token, id)}
}

// createEndpoint registers an endpoint and returns its ID and signing secret.
func (s *testServer) createEndpoint(key, url string, eventTypes ...string) (id, secret string) {
	s.t.Helper()
	r := s.do("POST", "/v1/endpoints", map[string]any{"url": url, "event_types": eventTypes}, key)
	if r.Status != http.StatusCreated {
		s.t.Fatalf("create endpoint %s: %d %v", url, r.Status, r.Body)
	}
	return r.Body["id"].(string), r.Body["secret"].(map[string]any)["secret"].(string)
}

// sendEvent submits an event and returns the response.
func (s *testServer) sendEvent(key, idempotencyKey, eventType string, payload any) response {
	s.t.Helper()
	return s.doWith("POST", "/v1/events", map[string]any{"event_type": eventType, "payload": payload}, key,
		map[string]string{"Idempotency-Key": idempotencyKey})
}

// setSettings changes a project's delivery settings.
func (s *testServer) setSettings(p project, settings map[string]any) {
	s.t.Helper()
	r := s.do("PATCH", "/v1/projects/"+p.ID, map[string]any{"settings": settings}, p.Session)
	if r.Status != http.StatusOK {
		s.t.Fatalf("update settings: %d %v", r.Status, r.Body)
	}
}

// deliveriesOf lists an event's deliveries.
func (s *testServer) deliveriesOf(key, eventID string) []map[string]any {
	s.t.Helper()
	r := s.do("GET", "/v1/deliveries?event_id="+eventID, nil, key)
	if r.Status != http.StatusOK {
		s.t.Fatalf("list deliveries: %d %v", r.Status, r.Body)
	}
	var out []map[string]any
	for _, d := range r.Body["data"].([]any) {
		out = append(out, d.(map[string]any))
	}
	return out
}

// waitFor polls cond until it is true, failing the test after timeout.
func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for %s", timeout, what)
}

func errorCode(r response) string {
	if e, ok := r.Body["error"].(map[string]any); ok {
		if c, ok := e["code"].(string); ok {
			return c
		}
	}
	return ""
}
