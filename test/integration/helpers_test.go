// Package integration tests the API end to end against a real PostgreSQL,
// through the same wiring production uses.
package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

func newServer(t *testing.T) *testServer {
	t.Helper()
	pool := testutil.NewDB(t)
	h := server.NewHandler(server.Options{
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Pool:       pool,
		JWTSecret:  "integration-test-secret-0123456789",
		SessionTTL: time.Hour,
	})
	return &testServer{t: t, handler: h, pool: pool}
}

// response is a decoded API response.
type response struct {
	Status int
	Body   map[string]any
	Header http.Header
}

// do sends a request. body may be nil, a string (sent as-is) or a value to
// marshal. token, if set, is sent as a bearer token.
func (s *testServer) do(method, path string, body any, token string) response {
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

	req := httptest.NewRequest(method, path, reader)
	if reader != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, req)

	resp := response{Status: w.Code, Header: w.Header()}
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

func errorCode(r response) string {
	if e, ok := r.Body["error"].(map[string]any); ok {
		if c, ok := e["code"].(string); ok {
			return c
		}
	}
	return ""
}
