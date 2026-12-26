package integration

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestIngestFansOutToMatchingActiveEndpoints(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")

	completed, _ := s.createEndpoint(p.Key, "https://hooks.example.com/a", "order.completed")
	all, _ := s.createEndpoint(p.Key, "https://hooks.example.com/b", "*")
	s.createEndpoint(p.Key, "https://hooks.example.com/c", "order.refunded")
	disabled, _ := s.createEndpoint(p.Key, "https://hooks.example.com/d", "*")
	deleted, _ := s.createEndpoint(p.Key, "https://hooks.example.com/e", "*")
	s.do("PATCH", "/v1/endpoints/"+disabled, map[string]any{"status": "disabled"}, p.Key)
	s.do("DELETE", "/v1/endpoints/"+deleted, nil, p.Key)

	r := s.sendEvent(p.Key, "order-1", "order.completed", map[string]any{"order_id": "ord_1", "total": 4999})
	if r.Status != http.StatusAccepted {
		t.Fatalf("ingest: %d %v", r.Status, r.Body)
	}
	eventID := r.Body["id"].(string)
	if !strings.HasPrefix(eventID, "evt_") || r.Body["deliveries_created"] != float64(2) ||
		r.Body["event_type"] != "order.completed" || r.Body["idempotency_key"] != "order-1" {
		t.Errorf("unexpected response: %v", r.Body)
	}

	got := map[string]bool{}
	for _, d := range s.deliveriesOf(p.Key, eventID) {
		got[d["endpoint_id"].(string)] = true
		if d["status"] != "pending" || d["attempt_count"] != float64(0) || d["next_attempt_at"] == nil {
			t.Errorf("new delivery should be pending and due: %v", d)
		}
	}
	if len(got) != 2 || !got[completed] || !got[all] {
		t.Errorf("deliveries went to %v, want exactly the order.completed and * endpoints", got)
	}

	// No matching endpoint is fine: stored, zero deliveries.
	r = s.sendEvent(p.Key, "user-1", "user.created", map[string]any{"id": 1})
	if r.Status != http.StatusAccepted || r.Body["deliveries_created"] != float64(1) { // only "*"
		t.Errorf("user.created: %d %v", r.Status, r.Body)
	}
}

func TestIngestIdempotency(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	s.createEndpoint(p.Key, "https://hooks.example.com/a", "*")

	first := s.sendEvent(p.Key, "k1", "order.completed", map[string]any{"a": 1, "b": map[string]any{"c": true}})
	if first.Status != http.StatusAccepted {
		t.Fatalf("first: %d %v", first.Status, first.Body)
	}

	// Same request, different key order and formatting: the original comes back.
	again := s.doWith("POST", "/v1/events",
		`{ "payload": {"b": {"c": true},   "a": 1}, "event_type": "order.completed" }`, p.Key,
		map[string]string{"Idempotency-Key": "k1"})
	if again.Status != http.StatusOK || again.Body["id"] != first.Body["id"] || again.Body["deliveries_created"] != float64(1) {
		t.Fatalf("repeat: want 200 with the original event, got %d %v", again.Status, again.Body)
	}

	// Same key, different request: refused.
	for name, body := range map[string]map[string]any{
		"different payload":          {"event_type": "order.completed", "payload": map[string]any{"a": 2, "b": map[string]any{"c": true}}},
		"different event type":       {"event_type": "order.refunded", "payload": map[string]any{"a": 1, "b": map[string]any{"c": true}}},
		"number written differently": {"event_type": "order.completed", "payload": map[string]any{"a": 1.5, "b": map[string]any{"c": true}}},
	} {
		r := s.doWith("POST", "/v1/events", body, p.Key, map[string]string{"Idempotency-Key": "k1"})
		if r.Status != http.StatusConflict || errorCode(r) != "idempotency_key_conflict" {
			t.Errorf("%s: want 409, got %d %v", name, r.Status, r.Body)
		}
	}

	// Keys are per project.
	other := s.newProject("b@example.com")
	if r := s.sendEvent(other.Key, "k1", "order.completed", map[string]any{"x": 1}); r.Status != http.StatusAccepted {
		t.Errorf("same key in another project: want 202, got %d", r.Status)
	}

	var events, deliveries int
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE project_id = $1`, p.ID).Scan(&events)
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM deliveries WHERE project_id = $1`, p.ID).Scan(&deliveries)
	if events != 1 || deliveries != 1 {
		t.Errorf("want 1 event and 1 delivery stored, got %d and %d", events, deliveries)
	}
}

// Fifty identical requests at the same instant must create exactly one event
// and one set of deliveries. This is the race the unique constraint exists for.
func TestIngestConcurrentDuplicates(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	s.createEndpoint(p.Key, "https://hooks.example.com/a", "*")
	s.createEndpoint(p.Key, "https://hooks.example.com/b", "*")

	const n = 50
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make([]response, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i] = s.sendEvent(p.Key, "same-key", "order.completed", map[string]any{"order_id": "ord_1"})
		}(i)
	}
	close(start)
	wg.Wait()

	created, repeated := 0, 0
	ids := map[any]bool{}
	for _, r := range results {
		switch r.Status {
		case http.StatusAccepted:
			created++
		case http.StatusOK:
			repeated++
		default:
			t.Fatalf("unexpected status %d %v", r.Status, r.Body)
		}
		ids[r.Body["id"]] = true
		if r.Body["deliveries_created"] != float64(2) {
			t.Errorf("every response should report the event's 2 deliveries: %v", r.Body)
		}
	}
	if created != 1 || repeated != n-1 || len(ids) != 1 {
		t.Fatalf("created=%d repeated=%d distinct ids=%d; want 1, %d, 1", created, repeated, len(ids), n-1)
	}

	var events, deliveries int
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM events`).Scan(&events)
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM deliveries`).Scan(&deliveries)
	if events != 1 || deliveries != 2 {
		t.Errorf("stored %d events and %d deliveries, want 1 and 2", events, deliveries)
	}
}

func TestIngestValidation(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	post := func(body any, key string) response {
		h := map[string]string{}
		if key != "" {
			h["Idempotency-Key"] = key
		}
		return s.doWith("POST", "/v1/events", body, p.Key, h)
	}

	cases := []struct {
		name  string
		body  any
		key   string
		field string
	}{
		{"missing idempotency key", map[string]any{"event_type": "a.b", "payload": map[string]any{}}, "", "Idempotency-Key"},
		{"control characters in key", map[string]any{"event_type": "a.b", "payload": map[string]any{}}, "a\tb", "Idempotency-Key"},
		{"key too long", map[string]any{"event_type": "a.b", "payload": map[string]any{}}, strings.Repeat("k", 256), "Idempotency-Key"},
		{"bad event type", map[string]any{"event_type": "Order Completed", "payload": map[string]any{}}, "k", "event_type"},
		{"missing payload", map[string]any{"event_type": "a.b"}, "k", "payload"},
		{"payload is an array", map[string]any{"event_type": "a.b", "payload": []int{1}}, "k", "payload"},
		{"payload is a string", map[string]any{"event_type": "a.b", "payload": "x"}, "k", "payload"},
		{"payload is null", `{"event_type":"a.b","payload":null}`, "k", "payload"},
	}
	for _, c := range cases {
		r := post(c.body, c.key)
		if r.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: want 422, got %d %v", c.name, r.Status, r.Body)
			continue
		}
		found := false
		for _, d := range r.Body["error"].(map[string]any)["details"].([]any) {
			if d.(map[string]any)["field"] == c.field {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no detail for field %s in %v", c.name, c.field, r.Body)
		}
	}

	if r := post(`{"event_type":"a.b","payload":{"x":"`+strings.Repeat("x", 300<<10)+`"}}`, "big"); r.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized: want 413, got %d", r.Status)
	}
	if r := post(`{"event_type":"a.b","payload":{},"extra":1}`, "k"); r.Status != http.StatusBadRequest {
		t.Errorf("unknown field: want 400, got %d", r.Status)
	}

	// Large integers keep their exact value.
	r := post(`{"event_type":"a.b","payload":{"n":12345678901234567890}}`, "bigint")
	if r.Status != http.StatusAccepted || !strings.Contains(string(r.Raw), `"n":12345678901234567890`) {
		t.Errorf("big integer was altered: %d %v", r.Status, r.Body["payload"])
	}
}

func TestIngestRequiresAnAPIKey(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	body := map[string]any{"event_type": "a.b", "payload": map[string]any{}}
	h := map[string]string{"Idempotency-Key": "k", "X-Project-ID": p.ID}

	if r := s.doWith("POST", "/v1/events", body, p.Session, h); r.Status != http.StatusUnauthorized {
		t.Errorf("session token: want 401, got %d", r.Status)
	}
	if r := s.doWith("POST", "/v1/events", body, "", h); r.Status != http.StatusUnauthorized {
		t.Errorf("no credentials: want 401, got %d", r.Status)
	}
	// Reading events is fine with a session.
	if r := s.doWith("GET", "/v1/events", nil, p.Session, h); r.Status != http.StatusOK {
		t.Errorf("listing with a session: want 200, got %d", r.Status)
	}
}

func TestEventListGetAndFilters(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	var ids []string
	for i, typ := range []string{"order.completed", "order.refunded", "order.completed"} {
		r := s.sendEvent(p.Key, "k"+string(rune('0'+i)), typ, map[string]any{"i": i})
		ids = append(ids, r.Body["id"].(string))
	}

	r := s.do("GET", "/v1/events?limit=2", nil, p.Key)
	data := r.Body["data"].([]any)
	if len(data) != 2 || data[0].(map[string]any)["id"] != ids[2] || r.Body["next_cursor"] == nil {
		t.Fatalf("page 1: %v", r.Body)
	}
	r = s.do("GET", "/v1/events?limit=2&cursor="+r.Body["next_cursor"].(string), nil, p.Key)
	if data := r.Body["data"].([]any); len(data) != 1 || data[0].(map[string]any)["id"] != ids[0] {
		t.Fatalf("page 2: %v", r.Body)
	}

	r = s.do("GET", "/v1/events?event_type=order.completed", nil, p.Key)
	if len(r.Body["data"].([]any)) != 2 {
		t.Errorf("type filter: %v", r.Body)
	}
	if r := s.do("GET", "/v1/events?created_after=2000-01-01T00:00:00Z&created_before=2999-01-01T00:00:00Z", nil, p.Key); len(r.Body["data"].([]any)) != 3 {
		t.Errorf("time window: %v", r.Body)
	}
	if r := s.do("GET", "/v1/events?created_after=2999-01-01T00:00:00Z", nil, p.Key); len(r.Body["data"].([]any)) != 0 {
		t.Errorf("future window should be empty: %v", r.Body)
	}
	if r := s.do("GET", "/v1/events?created_after=yesterday", nil, p.Key); r.Status != http.StatusBadRequest || errorCode(r) != "invalid_timestamp" {
		t.Errorf("bad timestamp: %d %v", r.Status, r.Body)
	}

	r = s.do("GET", "/v1/events/"+ids[1], nil, p.Key)
	if r.Status != http.StatusOK || r.Body["event_type"] != "order.refunded" || r.Body["payload"].(map[string]any)["i"] != float64(1) {
		t.Errorf("get: %d %v", r.Status, r.Body)
	}
	if r := s.do("GET", "/v1/events/evt_00000000000000000000000000", nil, p.Key); r.Status != http.StatusNotFound {
		t.Errorf("unknown event: want 404, got %d", r.Status)
	}
}

func TestEventReplayAndTestEvents(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	a, _ := s.createEndpoint(p.Key, "https://hooks.example.com/a", "order.completed")
	refunds, _ := s.createEndpoint(p.Key, "https://hooks.example.com/b", "order.refunded")

	ev := s.sendEvent(p.Key, "k", "order.completed", map[string]any{}).Body["id"].(string)

	// A second endpoint subscribes later; replay reaches it too.
	late, _ := s.createEndpoint(p.Key, "https://hooks.example.com/c", "*")
	r := s.do("POST", "/v1/events/"+ev+"/replay", nil, p.Key)
	if r.Status != http.StatusAccepted || r.Body["deliveries_created"] != float64(2) || r.Body["event_id"] != ev {
		t.Fatalf("replay: %d %v", r.Status, r.Body)
	}
	counts := map[string]int{}
	for _, d := range s.deliveriesOf(p.Key, ev) {
		counts[d["endpoint_id"].(string)]++
	}
	if counts[a] != 2 || counts[late] != 1 || counts[refunds] != 0 {
		t.Errorf("deliveries per endpoint after replay: %v", counts)
	}

	// A test event goes to one endpoint whatever its filter.
	r = s.do("POST", "/v1/endpoints/"+refunds+"/test", nil, p.Key)
	if r.Status != http.StatusAccepted || r.Body["endpoint_id"] != refunds || r.Body["status"] != "pending" {
		t.Fatalf("test event: %d %v", r.Status, r.Body)
	}
	testEvent := s.do("GET", "/v1/events/"+r.Body["event_id"].(string), nil, p.Key)
	if testEvent.Body["event_type"] != "endpoint.test" {
		t.Errorf("test event type: %v", testEvent.Body)
	}
	if got := s.deliveriesOf(p.Key, r.Body["event_id"].(string)); len(got) != 1 {
		t.Errorf("test event must reach only its endpoint, got %d deliveries", len(got))
	}

	s.do("PATCH", "/v1/endpoints/"+refunds, map[string]any{"status": "disabled"}, p.Key)
	if r := s.do("POST", "/v1/endpoints/"+refunds+"/test", nil, p.Key); r.Status != http.StatusConflict || errorCode(r) != "endpoint_disabled" {
		t.Errorf("test to a disabled endpoint: %d %v", r.Status, r.Body)
	}
	if r := s.do("POST", "/v1/events/evt_00000000000000000000000000/replay", nil, p.Key); r.Status != http.StatusNotFound {
		t.Errorf("replay unknown event: want 404, got %d", r.Status)
	}
}

func TestDeliveryListFiltersAndReplayRules(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	ep, _ := s.createEndpoint(p.Key, "https://hooks.example.com/a", "*")
	ev := s.sendEvent(p.Key, "k", "order.completed", map[string]any{}).Body["id"].(string)
	d := s.deliveriesOf(p.Key, ev)[0]
	id := d["id"].(string)

	for q, want := range map[string]int{
		"status=pending": 1, "status=dead": 0, "endpoint_id=" + ep: 1, "endpoint_id=ep_x": 0, "event_id=" + ev: 1,
	} {
		if r := s.do("GET", "/v1/deliveries?"+q, nil, p.Key); len(r.Body["data"].([]any)) != want {
			t.Errorf("?%s: want %d, got %v", q, want, r.Body)
		}
	}
	if r := s.do("GET", "/v1/deliveries?status=done", nil, p.Key); r.Status != http.StatusBadRequest || errorCode(r) != "invalid_status" {
		t.Errorf("bad status: %d %v", r.Status, r.Body)
	}

	r := s.do("GET", "/v1/deliveries/"+id, nil, p.Key)
	if r.Status != http.StatusOK || len(r.Body["attempts"].([]any)) != 0 || r.Body["event_id"] != ev {
		t.Errorf("detail: %d %v", r.Status, r.Body)
	}

	// Pending cannot be replayed.
	if r := s.do("POST", "/v1/deliveries/"+id+"/replay", nil, p.Key); r.Status != http.StatusConflict || errorCode(r) != "delivery_not_replayable" {
		t.Errorf("replay pending: %d %v", r.Status, r.Body)
	}

	// In flight cannot either: a worker is sending it right now.
	if _, err := s.pool.Exec(context.Background(),
		`UPDATE deliveries SET status = 'in_flight', locked_by = 'w', locked_until = now() + interval '1 minute', next_attempt_at = NULL WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if r := s.do("POST", "/v1/deliveries/"+id+"/replay", nil, p.Key); r.Status != http.StatusConflict || errorCode(r) != "delivery_not_replayable" {
		t.Errorf("replay in flight: %d %v", r.Status, r.Body)
	}

	// Dead can, and it restarts the retry chain.
	if _, err := s.pool.Exec(context.Background(),
		`UPDATE deliveries SET status = 'dead', attempt_count = 8, next_attempt_at = NULL, last_error = 'HTTP 500' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	r = s.do("POST", "/v1/deliveries/"+id+"/replay", nil, p.Key)
	if r.Status != http.StatusAccepted || r.Body["status"] != "pending" || r.Body["attempt_count"] != float64(0) ||
		r.Body["last_error"] != nil || r.Body["next_attempt_at"] == nil {
		t.Errorf("replay dead: %d %v", r.Status, r.Body)
	}

	// Not while the endpoint is disabled.
	_, _ = s.pool.Exec(context.Background(), `UPDATE deliveries SET status = 'dead', next_attempt_at = NULL WHERE id = $1`, id)
	s.do("PATCH", "/v1/endpoints/"+ep, map[string]any{"status": "disabled"}, p.Key)
	if r := s.do("POST", "/v1/deliveries/"+id+"/replay", nil, p.Key); r.Status != http.StatusConflict || errorCode(r) != "endpoint_disabled" {
		t.Errorf("replay to disabled endpoint: %d %v", r.Status, r.Body)
	}
}

func TestEventAndDeliveryTenantIsolation(t *testing.T) {
	s := newServer(t)
	a := s.newProject("a@example.com")
	b := s.newProject("b@example.com")
	s.createEndpoint(a.Key, "https://hooks.example.com/a", "*")
	ev := s.sendEvent(a.Key, "k", "order.completed", map[string]any{"secret": "a's data"}).Body["id"].(string)
	dl := s.deliveriesOf(a.Key, ev)[0]["id"].(string)

	for _, at := range []struct{ method, path string }{
		{"GET", "/v1/events/" + ev},
		{"POST", "/v1/events/" + ev + "/replay"},
		{"GET", "/v1/deliveries/" + dl},
		{"POST", "/v1/deliveries/" + dl + "/replay"},
	} {
		if r := s.do(at.method, at.path, nil, b.Key); r.Status != http.StatusNotFound {
			t.Errorf("%s %s by another project: want 404, got %d %v", at.method, at.path, r.Status, r.Body)
		}
	}
	for _, path := range []string{"/v1/events", "/v1/deliveries", "/v1/deliveries?event_id=" + ev} {
		if r := s.do("GET", path, nil, b.Key); len(r.Body["data"].([]any)) != 0 {
			t.Errorf("%s leaks another project's data: %v", path, r.Body)
		}
	}
	// Idempotency keys do not leak across projects either: same key, b gets its own event.
	if r := s.sendEvent(b.Key, "k", "order.completed", map[string]any{}); r.Status != http.StatusAccepted || r.Body["id"] == ev {
		t.Errorf("b reusing a's key: %d %v", r.Status, r.Body)
	}
}

func TestRateLimits(t *testing.T) {
	s := newServer(t, withRateLimit(1)) // 1 request/s per project, burst 2
	p := s.newProject("a@example.com")

	statuses := []int{}
	var retryAfter string
	for i := 0; i < 3; i++ {
		r := s.do("GET", "/v1/endpoints", nil, p.Key)
		statuses = append(statuses, r.Status)
		if r.Status == http.StatusTooManyRequests {
			retryAfter = r.Header.Get("Retry-After")
			if errorCode(r) != "rate_limited" {
				t.Errorf("429 body: %v", r.Body)
			}
		}
	}
	if statuses[0] != 200 || statuses[1] != 200 || statuses[2] != http.StatusTooManyRequests || retryAfter != "1" {
		t.Errorf("statuses %v, Retry-After %q; want [200 200 429] and 1", statuses, retryAfter)
	}
	// Another project is unaffected.
	other := s.newProject("b@example.com")
	if r := s.do("GET", "/v1/endpoints", nil, other.Key); r.Status != http.StatusOK {
		t.Errorf("other project was limited too: %d", r.Status)
	}
}

func TestLoginRateLimitIgnoresSpoofedForwardedFor(t *testing.T) {
	s := newServer(t)
	s.signup("victim@example.com") // 1 request from this IP

	limited := false
	for i := 0; i < 15; i++ {
		// A different X-Forwarded-For every time: without a trusted proxy it
		// must be ignored, so all of these count against the same client.
		r := s.doWith("POST", "/v1/auth/login", map[string]string{"email": "victim@example.com", "password": "wrong-password-1"}, "",
			map[string]string{"X-Forwarded-For": "198.51.100." + string(rune('1'+i%9))})
		if r.Status == http.StatusTooManyRequests {
			limited = true
			if i+1 < 10 {
				t.Errorf("limited too early, after %d logins", i+1)
			}
			break
		}
	}
	if !limited {
		t.Fatal("15 rapid logins were never rate limited")
	}
}
