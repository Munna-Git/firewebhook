package integration

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Munna-Git/firewebhook/internal/domain"
	"github.com/Munna-Git/firewebhook/internal/security"
	"github.com/Munna-Git/firewebhook/internal/store/postgres"
)

func TestSignupLoginMe(t *testing.T) {
	s := newServer(t)

	token, userID := s.signup("Alice@Example.com")

	// Email is normalised to lowercase, and the same credentials log in.
	r := s.do("POST", "/v1/auth/login",
		map[string]string{"email": "alice@example.com", "password": "a-long-enough-password"}, "")
	if r.Status != http.StatusOK {
		t.Fatalf("login: %d %v", r.Status, r.Body)
	}
	if r.Body["user"].(map[string]any)["email"] != "alice@example.com" {
		t.Errorf("email not normalised: %v", r.Body["user"])
	}

	r = s.do("GET", "/v1/auth/me", nil, token)
	if r.Status != http.StatusOK || r.Body["id"] != userID {
		t.Fatalf("me: %d %v", r.Status, r.Body)
	}
	if _, leaked := r.Body["password_hash"]; leaked {
		t.Error("password hash leaked in /me")
	}
}

func TestSignupDuplicateEmail(t *testing.T) {
	s := newServer(t)
	s.signup("bob@example.com")

	r := s.do("POST", "/v1/auth/signup",
		map[string]string{"email": "BOB@example.com", "password": "another-long-password"}, "")
	if r.Status != http.StatusConflict || errorCode(r) != "email_taken" {
		t.Fatalf("want 409 email_taken, got %d %v", r.Status, r.Body)
	}
}

func TestSignupValidation(t *testing.T) {
	s := newServer(t)

	r := s.do("POST", "/v1/auth/signup", map[string]string{"email": "not-an-email", "password": "short"}, "")
	if r.Status != http.StatusUnprocessableEntity || errorCode(r) != "validation_failed" {
		t.Fatalf("want 422, got %d %v", r.Status, r.Body)
	}
	details := r.Body["error"].(map[string]any)["details"].([]any)
	if len(details) != 2 {
		t.Errorf("want both fields reported, got %v", details)
	}
	if r.Body["error"].(map[string]any)["request_id"] == "" {
		t.Error("error response has no request_id")
	}

	if r := s.do("POST", "/v1/auth/signup", "{not json", ""); r.Status != http.StatusBadRequest || errorCode(r) != "invalid_json" {
		t.Errorf("malformed JSON: want 400 invalid_json, got %d %v", r.Status, r.Body)
	}
	if r := s.do("POST", "/v1/auth/signup", `{"email":"a@b.co","password":"long-enough-pw","admin":true}`, ""); r.Status != http.StatusBadRequest {
		t.Errorf("unknown field: want 400, got %d", r.Status)
	}
	if r := s.do("POST", "/v1/auth/signup", `{"email":"a@b.co","password":"`+strings.Repeat("x", 300<<10)+`"}`, ""); r.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body: want 413, got %d", r.Status)
	}
}

func TestLoginFailuresLookIdentical(t *testing.T) {
	s := newServer(t)
	s.signup("carol@example.com")

	wrongPassword := s.do("POST", "/v1/auth/login", map[string]string{"email": "carol@example.com", "password": "not-the-password"}, "")
	unknownUser := s.do("POST", "/v1/auth/login", map[string]string{"email": "nobody@example.com", "password": "not-the-password"}, "")

	for name, r := range map[string]response{"wrong password": wrongPassword, "unknown user": unknownUser} {
		if r.Status != http.StatusUnauthorized || errorCode(r) != "invalid_credentials" {
			t.Errorf("%s: want 401 invalid_credentials, got %d %v", name, r.Status, r.Body)
		}
	}
	// Same message, so the response does not reveal which emails exist.
	if wrongPassword.Body["error"].(map[string]any)["message"] != unknownUser.Body["error"].(map[string]any)["message"] {
		t.Error("login failure messages differ between wrong password and unknown user")
	}
}

func TestSessionRequired(t *testing.T) {
	s := newServer(t)

	for _, token := range []string{"", "garbage", "fwk_notasessiontoken"} {
		r := s.do("GET", "/v1/projects", nil, token)
		if r.Status != http.StatusUnauthorized || errorCode(r) != "unauthorized" {
			t.Errorf("token %q: want 401, got %d %v", token, r.Status, r.Body)
		}
	}
}

func TestProjectLifecycle(t *testing.T) {
	s := newServer(t)
	token, _ := s.signup("dave@example.com")

	// Defaults are applied; partial settings keep the other defaults.
	r := s.do("POST", "/v1/projects", map[string]any{"name": "  Shop  ", "settings": map[string]any{"max_attempts": 5}}, token)
	if r.Status != http.StatusCreated {
		t.Fatalf("create: %d %v", r.Status, r.Body)
	}
	id := r.Body["id"].(string)
	settings := r.Body["settings"].(map[string]any)
	if r.Body["name"] != "Shop" || settings["max_attempts"] != float64(5) || settings["timeout_seconds"] != float64(10) || settings["retention_days"] != float64(30) {
		t.Errorf("unexpected project: %v", r.Body)
	}

	// PATCH changes only what is sent.
	r = s.do("PATCH", "/v1/projects/"+id, map[string]any{"settings": map[string]any{"timeout_seconds": 20}}, token)
	if r.Status != http.StatusOK {
		t.Fatalf("patch: %d %v", r.Status, r.Body)
	}
	settings = r.Body["settings"].(map[string]any)
	if r.Body["name"] != "Shop" || settings["timeout_seconds"] != float64(20) || settings["max_attempts"] != float64(5) {
		t.Errorf("patch did not merge: %v", r.Body)
	}

	// Validation.
	r = s.do("PATCH", "/v1/projects/"+id, map[string]any{"settings": map[string]any{"max_attempts": 99, "timeout_seconds": 0}}, token)
	if r.Status != http.StatusUnprocessableEntity || len(r.Body["error"].(map[string]any)["details"].([]any)) != 2 {
		t.Errorf("want 422 with 2 details, got %d %v", r.Status, r.Body)
	}
	if r := s.do("PATCH", "/v1/projects/"+id, map[string]any{}, token); r.Status != http.StatusUnprocessableEntity {
		t.Errorf("empty patch: want 422, got %d", r.Status)
	}
	if r := s.do("POST", "/v1/projects", map[string]any{"name": ""}, token); r.Status != http.StatusUnprocessableEntity {
		t.Errorf("empty name: want 422, got %d", r.Status)
	}

	// The change persisted.
	r = s.do("GET", "/v1/projects/"+id, nil, token)
	if r.Status != http.StatusOK || r.Body["settings"].(map[string]any)["timeout_seconds"] != float64(20) {
		t.Errorf("get after patch: %d %v", r.Status, r.Body)
	}
}

func TestProjectPagination(t *testing.T) {
	s := newServer(t)
	token, _ := s.signup("erin@example.com")

	var created []string
	for _, n := range []string{"one", "two", "three"} {
		created = append(created, s.createProject(token, n))
	}

	// Newest first, two per page.
	r := s.do("GET", "/v1/projects?limit=2", nil, token)
	data := r.Body["data"].([]any)
	if r.Status != http.StatusOK || len(data) != 2 || r.Body["next_cursor"] == nil {
		t.Fatalf("page 1: %d %v", r.Status, r.Body)
	}
	if data[0].(map[string]any)["id"] != created[2] || data[1].(map[string]any)["id"] != created[1] {
		t.Errorf("page 1 not newest first: %v", data)
	}

	cursor := r.Body["next_cursor"].(string)
	r = s.do("GET", "/v1/projects?limit=2&cursor="+cursor, nil, token)
	data = r.Body["data"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["id"] != created[0] || r.Body["next_cursor"] != nil {
		t.Fatalf("page 2: %v", r.Body)
	}

	for _, q := range []string{"limit=0", "limit=101", "limit=abc", "cursor=%21%21"} {
		if r := s.do("GET", "/v1/projects?"+q, nil, token); r.Status != http.StatusBadRequest {
			t.Errorf("?%s: want 400, got %d", q, r.Status)
		}
	}
}

// TestTenantIsolation is the most important test in this file: one user must
// never be able to see, change or even detect another user's resources.
func TestTenantIsolation(t *testing.T) {
	s := newServer(t)
	alice, _ := s.signup("alice@example.com")
	mallory, _ := s.signup("mallory@example.com")

	projectID := s.createProject(alice, "alice's project")
	r := s.do("POST", "/v1/projects/"+projectID+"/api-keys", map[string]any{"name": "ci"}, alice)
	if r.Status != http.StatusCreated {
		t.Fatalf("create key: %d %v", r.Status, r.Body)
	}
	keyID := r.Body["id"].(string)

	base := "/v1/projects/" + projectID
	attacks := []struct {
		name, method, path string
		body               any
	}{
		{"get project", "GET", base, nil},
		{"patch project", "PATCH", base, map[string]any{"name": "pwned"}},
		{"list keys", "GET", base + "/api-keys", nil},
		{"create key", "POST", base + "/api-keys", map[string]any{"name": "backdoor"}},
		{"revoke key", "DELETE", base + "/api-keys/" + keyID, nil},
	}
	for _, a := range attacks {
		r := s.do(a.method, a.path, a.body, mallory)
		if r.Status != http.StatusNotFound || errorCode(r) != "not_found" {
			t.Errorf("%s: want 404 not_found, got %d %v", a.name, r.Status, r.Body)
		}
	}

	// Mallory's own listing is empty, and Alice's data is untouched.
	r = s.do("GET", "/v1/projects", nil, mallory)
	if len(r.Body["data"].([]any)) != 0 {
		t.Errorf("mallory sees projects: %v", r.Body["data"])
	}
	r = s.do("GET", base, nil, alice)
	if r.Status != http.StatusOK || r.Body["name"] != "alice's project" {
		t.Errorf("alice's project changed: %d %v", r.Status, r.Body)
	}
	r = s.do("GET", base+"/api-keys", nil, alice)
	keys := r.Body["data"].([]any)
	if len(keys) != 1 || keys[0].(map[string]any)["revoked_at"] != nil {
		t.Errorf("alice's keys changed: %v", keys)
	}
}

func TestAPIKeyLifecycle(t *testing.T) {
	s := newServer(t)
	token, _ := s.signup("frank@example.com")
	projectID := s.createProject(token, "p")
	base := "/v1/projects/" + projectID + "/api-keys"

	r := s.do("POST", base, map[string]any{"name": "production"}, token)
	if r.Status != http.StatusCreated {
		t.Fatalf("create: %d %v", r.Status, r.Body)
	}
	key := r.Body["key"].(string)
	keyID := r.Body["id"].(string)
	if !strings.HasPrefix(key, "fwk_") || r.Body["prefix"] != key[:12] {
		t.Errorf("unexpected key/prefix: %v", r.Body)
	}

	// The list never contains the secret part of a key.
	r = s.do("GET", base, nil, token)
	item := r.Body["data"].([]any)[0].(map[string]any)
	if _, leaked := item["key"]; leaked || item["last_used_at"] != nil || item["revoked_at"] != nil {
		t.Errorf("unexpected list item: %v", item)
	}

	// The raw key authenticates until revoked. (The HTTP middleware for API
	// keys arrives with the endpoints batch; here we check the store directly.)
	keys := postgres.NewAPIKeyStore(s.pool)
	found, err := keys.FindActiveByHash(context.Background(), security.HashAPIKey(key))
	if err != nil || found.ID != keyID || found.ProjectID != projectID {
		t.Fatalf("FindActiveByHash before revoke: %+v, %v", found, err)
	}

	if r := s.do("DELETE", base+"/"+keyID, nil, token); r.Status != http.StatusNoContent {
		t.Fatalf("revoke: %d", r.Status)
	}
	if r := s.do("DELETE", base+"/"+keyID, nil, token); r.Status != http.StatusNoContent {
		t.Errorf("revoking twice should succeed, got %d", r.Status)
	}
	if r := s.do("DELETE", base+"/key_00000000000000000000000000", nil, token); r.Status != http.StatusNotFound {
		t.Errorf("unknown key: want 404, got %d", r.Status)
	}

	if _, err := keys.FindActiveByHash(context.Background(), security.HashAPIKey(key)); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("revoked key still authenticates: %v", err)
	}
	r = s.do("GET", base, nil, token)
	if r.Body["data"].([]any)[0].(map[string]any)["revoked_at"] == nil {
		t.Error("revoked_at not set in the list")
	}

	if r := s.do("POST", base, map[string]any{"name": ""}, token); r.Status != http.StatusUnprocessableEntity {
		t.Errorf("empty name: want 422, got %d", r.Status)
	}
}
