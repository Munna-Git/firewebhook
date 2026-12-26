package integration

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestEndpointLifecycle(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")

	r := s.do("POST", "/v1/endpoints", map[string]any{
		"url":         "https://hooks.example.com/a",
		"description": "  Orders  ",
		"event_types": []string{"order.completed", "order.completed", "order.refunded"},
	}, p.Key)
	if r.Status != http.StatusCreated {
		t.Fatalf("create: %d %v", r.Status, r.Body)
	}
	id := r.Body["id"].(string)
	secret := r.Body["secret"].(map[string]any)["secret"].(string)
	if !strings.HasPrefix(id, "ep_") || !strings.HasPrefix(secret, "whsec_") {
		t.Errorf("unexpected ids: %s %s", id, secret)
	}
	if r.Body["description"] != "Orders" || r.Body["status"] != "active" ||
		r.Body["consecutive_failures"] != float64(0) || r.Body["disabled_reason"] != nil {
		t.Errorf("unexpected endpoint: %v", r.Body)
	}
	if types := r.Body["event_types"].([]any); len(types) != 2 {
		t.Errorf("event_types not deduplicated: %v", types)
	}

	// GET never includes the secret.
	r = s.do("GET", "/v1/endpoints/"+id, nil, p.Key)
	if r.Status != http.StatusOK {
		t.Fatalf("get: %d %v", r.Status, r.Body)
	}
	if _, leaked := r.Body["secret"]; leaked {
		t.Error("GET /endpoints/{id} leaked the secret")
	}

	r = s.do("GET", "/v1/endpoints", nil, p.Key)
	if data := r.Body["data"].([]any); len(data) != 1 || r.Body["next_cursor"] != nil {
		t.Fatalf("list: %v", r.Body)
	}

	// PATCH changes only what is sent.
	r = s.do("PATCH", "/v1/endpoints/"+id, map[string]any{
		"url": "https://v6.example.com/b", "event_types": []string{"*"}, "description": "All events",
	}, p.Key)
	if r.Status != http.StatusOK || r.Body["url"] != "https://v6.example.com/b" || r.Body["description"] != "All events" {
		t.Fatalf("patch: %d %v", r.Status, r.Body)
	}

	// Disable by hand, then simulate failures and re-enable: counters reset.
	r = s.do("PATCH", "/v1/endpoints/"+id, map[string]any{"status": "disabled"}, p.Key)
	if r.Body["status"] != "disabled" || r.Body["disabled_reason"] != "disabled manually" {
		t.Fatalf("disable: %v", r.Body)
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE endpoints SET consecutive_failures = 5 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	r = s.do("GET", "/v1/endpoints?status=disabled", nil, p.Key)
	if len(r.Body["data"].([]any)) != 1 {
		t.Errorf("status filter: %v", r.Body)
	}
	if r := s.do("GET", "/v1/endpoints?status=bogus", nil, p.Key); r.Status != http.StatusBadRequest {
		t.Errorf("bad status filter: want 400, got %d", r.Status)
	}
	r = s.do("PATCH", "/v1/endpoints/"+id, map[string]any{"status": "active"}, p.Key)
	if r.Body["status"] != "active" || r.Body["consecutive_failures"] != float64(0) || r.Body["disabled_reason"] != nil {
		t.Errorf("re-enable did not reset: %v", r.Body)
	}

	// Delete is soft, immediate and final from the API's point of view.
	if r := s.do("DELETE", "/v1/endpoints/"+id, nil, p.Key); r.Status != http.StatusNoContent {
		t.Fatalf("delete: %d", r.Status)
	}
	if r := s.do("GET", "/v1/endpoints/"+id, nil, p.Key); r.Status != http.StatusNotFound {
		t.Errorf("get after delete: want 404, got %d", r.Status)
	}
	if r := s.do("DELETE", "/v1/endpoints/"+id, nil, p.Key); r.Status != http.StatusNotFound {
		t.Errorf("second delete: want 404, got %d", r.Status)
	}
	if r := s.do("GET", "/v1/endpoints", nil, p.Key); len(r.Body["data"].([]any)) != 0 {
		t.Errorf("deleted endpoint still listed: %v", r.Body)
	}
}

func TestEndpointPagination(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	var ids []string
	for i := 0; i < 3; i++ {
		r := s.do("POST", "/v1/endpoints", map[string]any{"url": "https://hooks.example.com/x", "event_types": []string{"*"}}, p.Key)
		ids = append(ids, r.Body["id"].(string))
	}

	r := s.do("GET", "/v1/endpoints?limit=2", nil, p.Key)
	data := r.Body["data"].([]any)
	if len(data) != 2 || r.Body["next_cursor"] == nil || data[0].(map[string]any)["id"] != ids[2] {
		t.Fatalf("page 1: %v", r.Body)
	}
	r = s.do("GET", "/v1/endpoints?limit=2&cursor="+r.Body["next_cursor"].(string), nil, p.Key)
	data = r.Body["data"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["id"] != ids[0] || r.Body["next_cursor"] != nil {
		t.Fatalf("page 2: %v", r.Body)
	}
}

func TestProjectAuthModes(t *testing.T) {
	s := newServer(t)
	a := s.newProject("a@example.com")
	b := s.newProject("b@example.com")

	// An API key identifies its project; a stray X-Project-ID is ignored.
	if r := s.do("GET", "/v1/endpoints", nil, a.Key); r.Status != http.StatusOK {
		t.Errorf("api key: %d %v", r.Status, r.Body)
	}
	if r := s.doWith("GET", "/v1/endpoints", nil, a.Key, map[string]string{"X-Project-ID": b.ID}); r.Status != http.StatusOK {
		t.Errorf("api key with foreign header: %d", r.Status)
	}
	// ...and the header really is ignored: the key still only sees its own project.
	s.do("POST", "/v1/endpoints", map[string]any{"url": "https://hooks.example.com/x", "event_types": []string{"*"}}, a.Key)
	r := s.doWith("GET", "/v1/endpoints", nil, b.Key, map[string]string{"X-Project-ID": a.ID})
	if len(r.Body["data"].([]any)) != 0 {
		t.Errorf("api key escaped its project via X-Project-ID: %v", r.Body)
	}

	// A session token needs the header, and the project must be the user's.
	if r := s.doWith("GET", "/v1/endpoints", nil, a.Session, map[string]string{"X-Project-ID": a.ID}); r.Status != http.StatusOK {
		t.Errorf("session + header: %d %v", r.Status, r.Body)
	}
	if r := s.do("GET", "/v1/endpoints", nil, a.Session); r.Status != http.StatusBadRequest || errorCode(r) != "project_required" {
		t.Errorf("session without header: want 400 project_required, got %d %v", r.Status, r.Body)
	}
	if r := s.doWith("GET", "/v1/endpoints", nil, a.Session, map[string]string{"X-Project-ID": b.ID}); r.Status != http.StatusNotFound {
		t.Errorf("session with someone else's project: want 404, got %d", r.Status)
	}
	if r := s.doWith("GET", "/v1/endpoints", nil, a.Session, map[string]string{"X-Project-ID": "prj_00000000000000000000000000"}); r.Status != http.StatusNotFound {
		t.Errorf("session with unknown project: want 404, got %d", r.Status)
	}

	// Account-level routes refuse API keys.
	for _, path := range []string{"/v1/projects", "/v1/auth/me"} {
		if r := s.do("GET", path, nil, a.Key); r.Status != http.StatusUnauthorized {
			t.Errorf("api key on %s: want 401, got %d", path, r.Status)
		}
	}

	// Bad credentials.
	for name, token := range map[string]string{"none": "", "junk key": "fwk_" + strings.Repeat("x", 43), "junk token": "nope"} {
		if r := s.do("GET", "/v1/endpoints", nil, token); r.Status != http.StatusUnauthorized {
			t.Errorf("%s: want 401, got %d", name, r.Status)
		}
	}

	// Usage is recorded; revocation is immediate.
	keys := s.do("GET", "/v1/projects/"+a.ID+"/api-keys", nil, a.Session).Body["data"].([]any)
	key := keys[0].(map[string]any)
	if key["last_used_at"] == nil {
		t.Error("last_used_at was not recorded")
	}
	if r := s.do("DELETE", "/v1/projects/"+a.ID+"/api-keys/"+key["id"].(string), nil, a.Session); r.Status != http.StatusNoContent {
		t.Fatalf("revoke: %d", r.Status)
	}
	if r := s.do("GET", "/v1/endpoints", nil, a.Key); r.Status != http.StatusUnauthorized {
		t.Errorf("revoked key still works: %d", r.Status)
	}
}

func TestEndpointValidation(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")

	badURLs := []string{
		"", "not a url", "ftp://hooks.example.com/x", "http://hooks.example.com/x",
		"https://localhost/x", "https://127.0.0.1/x", "https://[::1]/x", "https://169.254.169.254/x",
		"https://internal.example.com/x", // DNS -> 10.0.0.5
		"https://meta.example.com/x",     // DNS -> cloud metadata address
		"https://rebind.example.com/x",   // DNS -> public AND loopback
		"https://unknown.example.org/x",  // does not resolve
		"https://user:pw@hooks.example.com/x",
	}
	for _, u := range badURLs {
		r := s.do("POST", "/v1/endpoints", map[string]any{"url": u, "event_types": []string{"*"}}, p.Key)
		if r.Status != http.StatusUnprocessableEntity || errorCode(r) != "validation_failed" {
			t.Errorf("url %q: want 422, got %d %v", u, r.Status, r.Body)
			continue
		}
		details := r.Body["error"].(map[string]any)["details"].([]any)
		if details[0].(map[string]any)["field"] != "url" {
			t.Errorf("url %q: first detail should be about url: %v", u, details)
		}
	}

	// Every problem is reported at once.
	r := s.do("POST", "/v1/endpoints", map[string]any{
		"url":         "http://hooks.example.com/x",
		"description": strings.Repeat("d", 501),
		"event_types": []string{"Bad Type"},
	}, p.Key)
	if got := len(r.Body["error"].(map[string]any)["details"].([]any)); r.Status != http.StatusUnprocessableEntity || got != 3 {
		t.Errorf("want 3 details, got %d (%d %v)", got, r.Status, r.Body)
	}

	if r := s.do("POST", "/v1/endpoints", map[string]any{"url": "https://hooks.example.com/x"}, p.Key); r.Status != http.StatusUnprocessableEntity {
		t.Errorf("missing event_types: want 422, got %d", r.Status)
	}
	if r := s.do("POST", "/v1/endpoints", map[string]any{"url": "https://hooks.example.com/x", "event_types": []string{}}, p.Key); r.Status != http.StatusUnprocessableEntity {
		t.Errorf("empty event_types: want 422, got %d", r.Status)
	}
	if r := s.do("POST", "/v1/endpoints", `{"url":"https://hooks.example.com/x","event_types":["*"],"secret":"mine"}`, p.Key); r.Status != http.StatusBadRequest {
		t.Errorf("client-supplied secret must be rejected as unknown field, got %d", r.Status)
	}
	if r := s.do("POST", "/v1/endpoints", nil, p.Key); r.Status != http.StatusBadRequest {
		t.Errorf("no body: want 400, got %d", r.Status)
	}

	// PATCH re-validates the URL, and an empty patch is refused.
	id := s.do("POST", "/v1/endpoints", map[string]any{"url": "https://hooks.example.com/x", "event_types": []string{"*"}}, p.Key).Body["id"].(string)
	if r := s.do("PATCH", "/v1/endpoints/"+id, map[string]any{"url": "https://meta.example.com/x"}, p.Key); r.Status != http.StatusUnprocessableEntity {
		t.Errorf("patch to metadata address: want 422, got %d", r.Status)
	}
	if r := s.do("PATCH", "/v1/endpoints/"+id, map[string]any{}, p.Key); r.Status != http.StatusUnprocessableEntity {
		t.Errorf("empty patch: want 422, got %d", r.Status)
	}
}

func TestLocalDestinationsAllowedOnlyWhenEnabled(t *testing.T) {
	body := map[string]any{"url": "http://localhost:9000/hook", "event_types": []string{"*"}}

	strict := newServer(t)
	p := strict.newProject("a@example.com")
	if r := strict.do("POST", "/v1/endpoints", body, p.Key); r.Status != http.StatusUnprocessableEntity {
		t.Errorf("strict mode accepted localhost: %d", r.Status)
	}

	dev := newServer(t, withLocalDestinations())
	p = dev.newProject("a@example.com")
	if r := dev.do("POST", "/v1/endpoints", body, p.Key); r.Status != http.StatusCreated {
		t.Errorf("dev mode rejected localhost: %d %v", r.Status, r.Body)
	}
}

func TestEndpointTenantIsolation(t *testing.T) {
	s := newServer(t)
	a := s.newProject("a@example.com")
	b := s.newProject("b@example.com")

	id := s.do("POST", "/v1/endpoints", map[string]any{"url": "https://hooks.example.com/x", "event_types": []string{"*"}}, a.Key).Body["id"].(string)

	attacks := []struct {
		name, method, path string
		body               any
	}{
		{"get", "GET", "/v1/endpoints/" + id, nil},
		{"patch", "PATCH", "/v1/endpoints/" + id, map[string]any{"description": "pwned"}},
		{"delete", "DELETE", "/v1/endpoints/" + id, nil},
		{"read secret", "GET", "/v1/endpoints/" + id + "/secret", nil},
		{"rotate secret", "POST", "/v1/endpoints/" + id + "/rotate-secret", nil},
	}
	for _, at := range attacks {
		for who, token := range map[string]string{"b's api key": b.Key} {
			if r := s.do(at.method, at.path, at.body, token); r.Status != http.StatusNotFound {
				t.Errorf("%s via %s: want 404, got %d %v", at.name, who, r.Status, r.Body)
			}
		}
		r := s.doWith(at.method, at.path, at.body, b.Session, map[string]string{"X-Project-ID": b.ID})
		if r.Status != http.StatusNotFound {
			t.Errorf("%s via b's session: want 404, got %d", at.name, r.Status)
		}
	}
	if r := s.do("GET", "/v1/endpoints", nil, b.Key); len(r.Body["data"].([]any)) != 0 {
		t.Errorf("b sees a's endpoints: %v", r.Body)
	}
	// Nothing happened to a's endpoint.
	r := s.do("GET", "/v1/endpoints/"+id, nil, a.Key)
	if r.Status != http.StatusOK || r.Body["description"] != "" {
		t.Errorf("a's endpoint changed: %d %v", r.Status, r.Body)
	}
}

func TestSecretRotation(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")

	created := s.do("POST", "/v1/endpoints", map[string]any{"url": "https://hooks.example.com/x", "event_types": []string{"*"}}, p.Key)
	id := created.Body["id"].(string)
	s1 := created.Body["secret"].(map[string]any)["secret"].(string)

	secrets := func() []map[string]any {
		r := s.do("GET", "/v1/endpoints/"+id+"/secret", nil, p.Key)
		if r.Status != http.StatusOK {
			t.Fatalf("get secrets: %d %v", r.Status, r.Body)
		}
		var out []map[string]any
		for _, v := range r.Body["secrets"].([]any) {
			out = append(out, v.(map[string]any))
		}
		return out
	}

	if got := secrets(); len(got) != 1 || got[0]["secret"] != s1 || got[0]["expires_at"] != nil {
		t.Fatalf("initial secrets: %v", got)
	}

	// Rotate with a one-hour grace period: both secrets are active, newest first.
	r := s.do("POST", "/v1/endpoints/"+id+"/rotate-secret", map[string]any{"grace_period_seconds": 3600}, p.Key)
	if r.Status != http.StatusOK || r.Body["previous_secret_expires_at"] == nil {
		t.Fatalf("rotate: %d %v", r.Status, r.Body)
	}
	s2 := r.Body["secret"].(map[string]any)["secret"].(string)
	if s2 == s1 {
		t.Fatal("rotation returned the same secret")
	}
	got := secrets()
	if len(got) != 2 || got[0]["secret"] != s2 || got[1]["secret"] != s1 || got[0]["expires_at"] != nil || got[1]["expires_at"] == nil {
		t.Fatalf("after first rotation: %v", got)
	}

	// Rotate again with no grace: the middle secret dies at once, the first
	// keeps its original grace period.
	r = s.do("POST", "/v1/endpoints/"+id+"/rotate-secret", map[string]any{"grace_period_seconds": 0}, p.Key)
	s3 := r.Body["secret"].(map[string]any)["secret"].(string)
	got = secrets()
	if len(got) != 2 || got[0]["secret"] != s3 || got[1]["secret"] != s1 {
		t.Fatalf("after second rotation want [s3 s1], got %v", got)
	}

	// No body: the 24-hour default.
	r = s.do("POST", "/v1/endpoints/"+id+"/rotate-secret", nil, p.Key)
	if r.Status != http.StatusOK {
		t.Fatalf("rotate without body: %d %v", r.Status, r.Body)
	}
	exp, err := time.Parse(time.RFC3339Nano, r.Body["previous_secret_expires_at"].(string))
	if err != nil || time.Until(exp) < 23*time.Hour || time.Until(exp) > 25*time.Hour {
		t.Errorf("default grace period is not ~24h: %v (%v)", exp, err)
	}

	for _, grace := range []int{-1, 604801} {
		if r := s.do("POST", "/v1/endpoints/"+id+"/rotate-secret", map[string]any{"grace_period_seconds": grace}, p.Key); r.Status != http.StatusUnprocessableEntity {
			t.Errorf("grace %d: want 422, got %d", grace, r.Status)
		}
	}
	if r := s.do("POST", "/v1/endpoints/ep_00000000000000000000000000/rotate-secret", nil, p.Key); r.Status != http.StatusNotFound {
		t.Errorf("unknown endpoint: want 404, got %d", r.Status)
	}
}

func TestSecretsAreEncryptedAndBoundToTheirEndpoint(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	create := func() (id, secret string) {
		r := s.do("POST", "/v1/endpoints", map[string]any{"url": "https://hooks.example.com/x", "event_types": []string{"*"}}, p.Key)
		return r.Body["id"].(string), r.Body["secret"].(map[string]any)["secret"].(string)
	}
	idA, secretA := create()
	idB, _ := create()

	var ct []byte
	err := s.pool.QueryRow(context.Background(), `SELECT secret_ciphertext FROM endpoint_secrets WHERE endpoint_id = $1`, idA).Scan(&ct)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte(secretA)) || bytes.Contains(ct, []byte("whsec_")) {
		t.Fatal("the secret is stored in plaintext")
	}

	// Copy B's ciphertext over A's: decryption must fail (the endpoint ID is
	// authenticated data), instead of silently returning B's secret.
	_, err = s.pool.Exec(context.Background(),
		`UPDATE endpoint_secrets SET secret_ciphertext = (SELECT secret_ciphertext FROM endpoint_secrets WHERE endpoint_id = $2)
		 WHERE endpoint_id = $1`, idA, idB)
	if err != nil {
		t.Fatal(err)
	}
	if r := s.do("GET", "/v1/endpoints/"+idA+"/secret", nil, p.Key); r.Status != http.StatusInternalServerError || errorCode(r) != "internal_error" {
		t.Errorf("swapped ciphertext: want 500, got %d %v", r.Status, r.Body)
	}
	if r := s.do("GET", "/v1/endpoints/"+idB+"/secret", nil, p.Key); r.Status != http.StatusOK {
		t.Errorf("untouched endpoint broke: %d", r.Status)
	}
}

func TestAuditLog(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")

	id := s.do("POST", "/v1/endpoints", map[string]any{"url": "https://hooks.example.com/x", "event_types": []string{"*"}}, p.Key).Body["id"].(string)
	s.doWith("GET", "/v1/endpoints/"+id+"/secret", nil, p.Session, map[string]string{"X-Project-ID": p.ID})
	s.do("POST", "/v1/endpoints/"+id+"/rotate-secret", nil, p.Key)
	s.do("PATCH", "/v1/endpoints/"+id, map[string]any{"description": "d"}, p.Key)
	s.do("DELETE", "/v1/endpoints/"+id, nil, p.Key)

	rows, err := s.pool.Query(context.Background(),
		`SELECT actor, action, target FROM audit_logs WHERE project_id = $1 ORDER BY id`, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	type entry struct{ actor, action, target string }
	var got []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.actor, &e.action, &e.target); err != nil {
			t.Fatal(err)
		}
		got = append(got, e)
	}
	wantActions := []string{"endpoint.created", "endpoint.secret_read", "endpoint.secret_rotated", "endpoint.updated", "endpoint.deleted"}
	if len(got) != len(wantActions) {
		t.Fatalf("want %d audit entries, got %v", len(wantActions), got)
	}
	for i, a := range wantActions {
		if got[i].action != a || got[i].target != id {
			t.Errorf("entry %d = %+v, want action %s on %s", i, got[i], a, id)
		}
	}
	if !strings.HasPrefix(got[0].actor, "api_key:key_") || got[1].actor != "user:"+p.UserID {
		t.Errorf("actors are wrong: %q (api key call) and %q (session call)", got[0].actor, got[1].actor)
	}
}

func TestDeleteCancelsPendingDeliveries(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	id := s.do("POST", "/v1/endpoints", map[string]any{"url": "https://hooks.example.com/x", "event_types": []string{"*"}}, p.Key).Body["id"].(string)

	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO events (id, project_id, event_type, payload, idempotency_key, request_hash)
	      VALUES ('evt_1', $1, 'order.completed', '{}', 'k1', '\x00')`, p.ID)
	exec(`INSERT INTO deliveries (id, event_id, endpoint_id, project_id, status, next_attempt_at)
	      VALUES ('dlv_pending', 'evt_1', $1, $2, 'pending', now())`, id, p.ID)
	exec(`INSERT INTO deliveries (id, event_id, endpoint_id, project_id, status)
	      VALUES ('dlv_done', 'evt_1', $1, $2, 'succeeded')`, id, p.ID)

	if r := s.do("DELETE", "/v1/endpoints/"+id, nil, p.Key); r.Status != http.StatusNoContent {
		t.Fatalf("delete: %d", r.Status)
	}

	var status, lastError string
	var next *time.Time
	err := s.pool.QueryRow(ctx, `SELECT status, COALESCE(last_error, ''), next_attempt_at FROM deliveries WHERE id = 'dlv_pending'`).Scan(&status, &lastError, &next)
	if err != nil || status != "dead" || lastError != "endpoint deleted" || next != nil {
		t.Errorf("pending delivery: status=%q error=%q next=%v err=%v", status, lastError, next, err)
	}
	err = s.pool.QueryRow(ctx, `SELECT status FROM deliveries WHERE id = 'dlv_done'`).Scan(&status)
	if err != nil || status != "succeeded" {
		t.Errorf("finished delivery was touched: %q %v", status, err)
	}
}
