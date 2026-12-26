package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Munna-Git/firewebhook/internal/domain"
	"github.com/Munna-Git/firewebhook/internal/store/postgres"
	"github.com/Munna-Git/firewebhook/internal/testreceiver"
	"github.com/Munna-Git/firewebhook/internal/worker"
)

// fastPolicy retries after 50ms, so retry tests take milliseconds, not hours.
var fastPolicy = domain.RetryPolicy{Schedule: []time.Duration{50 * time.Millisecond}, MaxDelay: time.Minute}

type workerOption func(*worker.Options)

func withLease(d time.Duration) workerOption { return func(o *worker.Options) { o.Lease = d } }
func withShutdownTimeout(d time.Duration) workerOption {
	return func(o *worker.Options) { o.ShutdownTimeout = d }
}
func withConcurrency(n int) workerOption { return func(o *worker.Options) { o.Concurrency = n } }

// runningWorker is a worker started in the background for one test.
type runningWorker struct {
	stop func() error // cancels the worker and returns what Run returned
}

func (s *testServer) startWorker(opts ...workerOption) *runningWorker {
	s.t.Helper()
	o := worker.Options{
		Logger:                 slog.New(slog.NewTextHandler(io.Discard, nil)),
		Pool:                   s.pool,
		SecretsKey:             []byte("0123456789abcdef0123456789abcdef"),
		AllowLocalDestinations: true, // receivers are httptest servers on 127.0.0.1
		Concurrency:            4,
		PollInterval:           20 * time.Millisecond,
		Lease:                  30 * time.Second,
		ReaperInterval:         100 * time.Millisecond,
		ShutdownTimeout:        5 * time.Second,
		Policy:                 &fastPolicy,
	}
	for _, opt := range opts {
		opt(&o)
	}
	w, err := worker.New(o)
	if err != nil {
		s.t.Fatalf("new worker: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()

	var once sync.Once
	var result error
	stop := func() error {
		once.Do(func() {
			cancel()
			select {
			case result = <-done:
			case <-time.After(30 * time.Second):
				result = errors.New("worker did not stop within 30s")
			}
		})
		return result
	}
	s.t.Cleanup(func() { _ = stop() })
	return &runningWorker{stop: stop}
}

// newReceiver starts a chaos receiver; base is its URL without a path.
func newReceiver(t *testing.T) (*testreceiver.Receiver, string) {
	t.Helper()
	rc := testreceiver.New()
	srv := httptest.NewServer(rc)
	t.Cleanup(srv.Close)
	return rc, srv.URL
}

// delivery fetches one delivery with its attempts through the API.
func (s *testServer) delivery(key, id string) map[string]any {
	s.t.Helper()
	r := s.do("GET", "/v1/deliveries/"+id, nil, key)
	if r.Status != http.StatusOK {
		s.t.Fatalf("get delivery: %d %v", r.Status, r.Body)
	}
	return r.Body
}

// sendOne sends an event that fans out to exactly one endpoint and returns the
// event and delivery IDs.
func (s *testServer) sendOne(key, eventType string) (eventID, deliveryID string) {
	s.t.Helper()
	r := s.sendEvent(key, domain.NewID("idem"), eventType, map[string]any{"order_id": "ord_1"})
	if r.Status != http.StatusAccepted {
		s.t.Fatalf("send event: %d %v", r.Status, r.Body)
	}
	eventID = r.Body["id"].(string)
	ds := s.deliveriesOf(key, eventID)
	if len(ds) != 1 {
		s.t.Fatalf("want 1 delivery, got %d", len(ds))
	}
	return eventID, ds[0]["id"].(string)
}

func (s *testServer) waitStatus(key, deliveryID, status string, timeout time.Duration) map[string]any {
	s.t.Helper()
	var d map[string]any
	waitFor(s.t, timeout, "delivery "+deliveryID+" to become "+status, func() bool {
		d = s.delivery(key, deliveryID)
		return d["status"] == status
	})
	return d
}

func attempts(d map[string]any) []map[string]any {
	var out []map[string]any
	for _, a := range d["attempts"].([]any) {
		out = append(out, a.(map[string]any))
	}
	return out
}

// ---- the happy path ----

func TestDeliveryEndToEnd(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	rc, base := newReceiver(t)
	epID, secret := s.createEndpoint(p.Key, base+"/ok", "order.completed")
	rc.SetSecrets(secret)

	s.startWorker()
	eventID, deliveryID := s.sendOne(p.Key, "order.completed")

	d := s.waitStatus(p.Key, deliveryID, "succeeded", 10*time.Second)
	if d["attempt_count"] != float64(1) || d["last_error"] != nil || d["next_attempt_at"] != nil {
		t.Errorf("delivery: %v", d)
	}
	at := attempts(d)
	if len(at) != 1 || at[0]["response_status"] != float64(200) || at[0]["attempt_number"] != float64(1) ||
		at[0]["response_body_snippet"] != "ok" || at[0]["error"] != nil {
		t.Errorf("attempts: %v", at)
	}

	reqs := rc.Requests()
	if len(reqs) != 1 {
		t.Fatalf("receiver got %d requests, want 1", len(reqs))
	}
	got := reqs[0]
	if !got.SignatureOK {
		t.Error("the receiver could not verify the signature with the endpoint's secret")
	}
	if got.WebhookID != eventID {
		t.Errorf("webhook-id = %q, want the event ID %q", got.WebhookID, eventID)
	}
	var env struct {
		ID, Type  string
		CreatedAt time.Time `json:"created_at"`
		Data      map[string]any
	}
	if err := json.Unmarshal(got.Body, &env); err != nil {
		t.Fatal(err)
	}
	if env.ID != eventID || env.Type != "order.completed" || env.Data["order_id"] != "ord_1" || env.CreatedAt.IsZero() {
		t.Errorf("body = %s", got.Body)
	}

	// A healthy endpoint has no failure streak.
	if ep := s.do("GET", "/v1/endpoints/"+epID, nil, p.Key); ep.Body["consecutive_failures"] != float64(0) {
		t.Errorf("endpoint: %v", ep.Body)
	}
}

// ---- failures and retries ----

func TestFlakyReceiverIsRetriedUntilItSucceeds(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	rc, base := newReceiver(t)
	epID, _ := s.createEndpoint(p.Key, base+"/flaky/3", "*")

	s.startWorker()
	_, deliveryID := s.sendOne(p.Key, "order.completed")

	d := s.waitStatus(p.Key, deliveryID, "succeeded", 10*time.Second)
	at := attempts(d)
	if len(at) != 4 || d["attempt_count"] != float64(4) || d["last_error"] != nil {
		t.Fatalf("want 3 failures then a success, got %d attempts: %v", len(at), d)
	}
	for i, a := range at {
		want := float64(500)
		if i == 3 {
			want = 200
		}
		if a["response_status"] != want || a["attempt_number"] != float64(i+1) {
			t.Errorf("attempt %d = %v", i+1, a)
		}
	}
	if rc.Count("/flaky/3") != 4 {
		t.Errorf("receiver saw %d requests, want 4", rc.Count("/flaky/3"))
	}
	if ep := s.do("GET", "/v1/endpoints/"+epID, nil, p.Key); ep.Body["consecutive_failures"] != float64(0) {
		t.Errorf("success must reset the failure streak: %v", ep.Body)
	}
}

func TestPermanentFailureEndsDeadAndCanBeReplayed(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	s.setSettings(p, map[string]any{"max_attempts": 3})
	rc, base := newReceiver(t)
	epID, _ := s.createEndpoint(p.Key, base+"/status/503", "*")

	s.startWorker()
	_, deliveryID := s.sendOne(p.Key, "order.completed")

	d := s.waitStatus(p.Key, deliveryID, "dead", 10*time.Second)
	if len(attempts(d)) != 3 || d["attempt_count"] != float64(3) || d["last_error"] != "HTTP 503" || d["next_attempt_at"] != nil {
		t.Fatalf("dead delivery: %v", d)
	}
	time.Sleep(200 * time.Millisecond) // nothing more may be sent once dead
	if rc.Count("/status/503") != 3 {
		t.Fatalf("receiver saw %d requests, want exactly 3", rc.Count("/status/503"))
	}
	if ep := s.do("GET", "/v1/endpoints/"+epID, nil, p.Key); ep.Body["consecutive_failures"] != float64(3) {
		t.Errorf("failure streak: %v", ep.Body)
	}

	// The receiver is fixed; the owner replays from the dead letter.
	newURL := base + "/ok"
	if r := s.do("PATCH", "/v1/endpoints/"+epID, map[string]any{"url": newURL}, p.Key); r.Status != http.StatusOK {
		t.Fatalf("fix endpoint: %d %v", r.Status, r.Body)
	}
	if r := s.do("POST", "/v1/deliveries/"+deliveryID+"/replay", nil, p.Key); r.Status != http.StatusAccepted {
		t.Fatalf("replay: %d %v", r.Status, r.Body)
	}
	d = s.waitStatus(p.Key, deliveryID, "succeeded", 10*time.Second)
	at := attempts(d)
	if len(at) != 4 || d["attempt_count"] != float64(1) {
		t.Fatalf("after replay want the 3 old attempts kept plus 1 new, and a fresh chain: %v", d)
	}
	if last := at[3]; last["response_status"] != float64(200) || last["attempt_number"] != float64(1) {
		t.Errorf("replayed attempt: %v", last)
	}
}

func TestRetryAfterIsHonoured(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	s.setSettings(p, map[string]any{"max_attempts": 2})
	rc, base := newReceiver(t)
	s.createEndpoint(p.Key, base+"/retry-after/1", "*")

	s.startWorker()
	_, deliveryID := s.sendOne(p.Key, "order.completed")
	d := s.waitStatus(p.Key, deliveryID, "dead", 15*time.Second)

	reqs := rc.Requests()
	if len(reqs) != 2 || d["last_error"] != "HTTP 429" {
		t.Fatalf("want 2 requests ending dead with 429, got %d: %v", len(reqs), d)
	}
	// The backoff is 50ms but the receiver asked for 1s: the larger wins.
	if gap := reqs[1].ReceivedAt.Sub(reqs[0].ReceivedAt); gap < 900*time.Millisecond {
		t.Errorf("second attempt came %s after the first; Retry-After: 1 was ignored", gap)
	}
}

func TestTimeoutIsAFailedAttempt(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	s.setSettings(p, map[string]any{"max_attempts": 1, "timeout_seconds": 1})
	_, base := newReceiver(t)
	s.createEndpoint(p.Key, base+"/hang", "*")

	s.startWorker()
	_, deliveryID := s.sendOne(p.Key, "order.completed")
	d := s.waitStatus(p.Key, deliveryID, "dead", 10*time.Second)

	at := attempts(d)
	if len(at) != 1 || at[0]["response_status"] != nil || !strings.Contains(fmt.Sprint(at[0]["error"]), "timed out after 1s") {
		t.Fatalf("attempt: %v", at)
	}
	if ms := at[0]["duration_ms"].(float64); ms < 900 || ms > 5000 {
		t.Errorf("duration_ms = %v, want about 1000", ms)
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	s.setSettings(p, map[string]any{"max_attempts": 1})
	rc, base := newReceiver(t)
	s.createEndpoint(p.Key, base+"/redirect", "*")

	s.startWorker()
	_, deliveryID := s.sendOne(p.Key, "order.completed")
	d := s.waitStatus(p.Key, deliveryID, "dead", 10*time.Second)

	if d["last_error"] != "HTTP 302" {
		t.Errorf("last_error = %v, want HTTP 302", d["last_error"])
	}
	if rc.Count("/ok") != 0 {
		t.Error("the worker followed the redirect")
	}
}

func TestDeletedAndDisabledEndpointsReceiveNothing(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	rc, base := newReceiver(t)
	toDisable, _ := s.createEndpoint(p.Key, base+"/ok", "order.completed")
	_, deliveryID := s.sendOne(p.Key, "order.completed")

	// Disabled after the event was accepted, before any worker ran.
	s.do("PATCH", "/v1/endpoints/"+toDisable, map[string]any{"status": "disabled"}, p.Key)

	s.startWorker()
	d := s.waitStatus(p.Key, deliveryID, "dead", 10*time.Second)
	if d["last_error"] != "endpoint disabled" || len(attempts(d)) != 0 {
		t.Errorf("delivery to a disabled endpoint: %v", d)
	}
	if rc.Count("/ok") != 0 {
		t.Error("a disabled endpoint received a request")
	}
}

// ---- SSRF at connect time ----

// The URL was accepted while the API ran in development mode, but the worker
// runs in production mode: its dialer refuses the loopback address at the
// moment of connecting. This is the defence that also catches DNS rebinding.
func TestWorkerBlocksPrivateAddressesAtConnectTime(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	s.setSettings(p, map[string]any{"max_attempts": 1})
	rc, base := newReceiver(t)
	s.createEndpoint(p.Key, strings.Replace(base, "127.0.0.1", "localhost", 1)+"/ok", "*")

	s.startWorker(func(o *worker.Options) { o.AllowLocalDestinations = false })
	_, deliveryID := s.sendOne(p.Key, "order.completed")
	d := s.waitStatus(p.Key, deliveryID, "dead", 10*time.Second)

	at := attempts(d)
	if len(at) != 1 || at[0]["response_status"] != nil || !strings.Contains(fmt.Sprint(at[0]["error"]), "not allowed") {
		t.Fatalf("attempt: %v", at)
	}
	if len(rc.Requests()) != 0 {
		t.Error("the private address received a request")
	}
}

// ---- crashes, leases and the reaper ----

// A worker claims a delivery and dies without finishing. Its lease expires,
// the reaper returns the delivery to the queue, and another worker delivers it.
func TestCrashedWorkerDeliveryIsRecovered(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	rc, base := newReceiver(t)
	s.createEndpoint(p.Key, base+"/ok", "*")
	_, deliveryID := s.sendOne(p.Key, "order.completed")

	// The "crashed" worker: claim with a 1s lease, then never report back.
	claimed, err := postgres.NewDeliveryStore(s.pool).Claim(context.Background(), "crashed-worker", time.Second, 10)
	if err != nil || len(claimed) != 1 || claimed[0].DeliveryID != deliveryID {
		t.Fatalf("claim: %v %v", claimed, err)
	}
	if d := s.delivery(p.Key, deliveryID); d["status"] != "in_flight" {
		t.Fatalf("after the claim: %v", d)
	}

	s.startWorker()
	d := s.waitStatus(p.Key, deliveryID, "succeeded", 15*time.Second)

	// The crashed attempt counts (so a poison message cannot loop forever),
	// but only the real request left an attempt record.
	if d["attempt_count"] != float64(2) || len(attempts(d)) != 1 || rc.Count("/ok") != 1 {
		t.Errorf("attempt_count=%v attempts=%d requests=%d; want 2, 1, 1", d["attempt_count"], len(attempts(d)), rc.Count("/ok"))
	}
}

func TestCrashOnTheLastAttemptEndsDead(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	s.setSettings(p, map[string]any{"max_attempts": 1})
	rc, base := newReceiver(t)
	s.createEndpoint(p.Key, base+"/ok", "*")
	_, deliveryID := s.sendOne(p.Key, "order.completed")

	if _, err := postgres.NewDeliveryStore(s.pool).Claim(context.Background(), "crashed-worker", time.Second, 10); err != nil {
		t.Fatal(err)
	}
	s.startWorker()
	d := s.waitStatus(p.Key, deliveryID, "dead", 15*time.Second)
	if !strings.Contains(fmt.Sprint(d["last_error"]), "lease expired") || rc.Count("/ok") != 0 {
		t.Errorf("delivery: %v, requests: %d", d, rc.Count("/ok"))
	}
}

// A worker that lost its lease (it was presumed dead and someone else took
// over) must not overwrite the new owner's state when it finally reports.
func TestLateResultFromAnExpiredLeaseIsDiscarded(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	s.createEndpoint(p.Key, "https://hooks.example.com/a", "*")
	_, deliveryID := s.sendOne(p.Key, "order.completed")

	store := postgres.NewDeliveryStore(s.pool)
	ctx := context.Background()
	if _, err := store.Claim(ctx, "slow-worker", 100*time.Millisecond, 1); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if res, err := store.ReapExpired(ctx); err != nil || res.Requeued != 1 {
		t.Fatalf("reap: %+v %v", res, err)
	}
	second, err := store.Claim(ctx, "new-worker", time.Minute, 1)
	if err != nil || len(second) != 1 || second[0].AttemptCount != 2 {
		t.Fatalf("second claim: %v %v", second, err)
	}

	applied, err := store.Complete(ctx, domain.Completion{
		DeliveryID: deliveryID, EndpointID: second[0].EndpointID,
		WorkerID: "slow-worker", AttemptCount: 1,
		Attempt: &domain.Attempt{ID: domain.NewID(domain.PrefixAttempt), DeliveryID: deliveryID, Number: 1, StartedAt: time.Now()},
		Status:  domain.DeliverySucceeded,
	})
	if err != nil || applied {
		t.Fatalf("the stale completion was applied (applied=%v err=%v)", applied, err)
	}
	d := s.delivery(p.Key, deliveryID)
	if d["status"] != "in_flight" || d["attempt_count"] != float64(2) {
		t.Errorf("the new owner's state was overwritten: %v", d)
	}
	if len(attempts(d)) != 1 {
		t.Errorf("the real (late) attempt should still be recorded: %v", d["attempts"])
	}

	// The real owner can still finish.
	applied, err = store.Complete(ctx, domain.Completion{
		DeliveryID: deliveryID, EndpointID: second[0].EndpointID, WorkerID: "new-worker", AttemptCount: 2,
		Status: domain.DeliverySucceeded,
	})
	if err != nil || !applied {
		t.Errorf("owner's completion: applied=%v err=%v", applied, err)
	}
}

// ---- shutdown ----

func TestGracefulShutdownFinishesInFlightDeliveries(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	rc, base := newReceiver(t)
	s.createEndpoint(p.Key, base+"/slow/700", "*")

	w := s.startWorker()
	_, deliveryID := s.sendOne(p.Key, "order.completed")
	s.waitStatus(p.Key, deliveryID, "in_flight", 10*time.Second)
	waitFor(t, 5*time.Second, "the request to reach the receiver", func() bool { return len(rc.Requests()) == 1 })

	if err := w.stop(); err != nil {
		t.Fatalf("graceful shutdown returned %v", err)
	}
	// Run has returned, so the result must already be saved.
	if d := s.delivery(p.Key, deliveryID); d["status"] != "succeeded" || len(attempts(d)) != 1 {
		t.Errorf("the in-flight delivery was not finished before exit: %v", d)
	}
}

func TestShutdownTimeoutLeavesTheDeliveryForTheReaper(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	rc, base := newReceiver(t)
	epID, _ := s.createEndpoint(p.Key, base+"/hang", "*")

	w := s.startWorker(withShutdownTimeout(300*time.Millisecond), withLease(time.Second))
	_, deliveryID := s.sendOne(p.Key, "order.completed")
	waitFor(t, 5*time.Second, "the request to reach the receiver", func() bool { return len(rc.Requests()) == 1 })

	if err := w.stop(); err == nil {
		t.Fatal("a forced shutdown should report an error")
	}
	d := s.delivery(p.Key, deliveryID)
	if d["status"] != "in_flight" || len(attempts(d)) != 0 {
		t.Fatalf("an abandoned delivery must stay leased and unrecorded: %v", d)
	}

	// The receiver recovers; a new worker picks the delivery up once the
	// lease expires.
	s.do("PATCH", "/v1/endpoints/"+epID, map[string]any{"url": base + "/ok"}, p.Key)
	s.startWorker()
	d = s.waitStatus(p.Key, deliveryID, "succeeded", 15*time.Second)
	if len(attempts(d)) != 1 {
		t.Errorf("attempts: %v", d["attempts"])
	}
}

// ---- concurrency ----

// Three workers share one queue of 150 deliveries. Each delivery must reach
// its receiver exactly once.
func TestManyWorkersDeliverEachDeliveryExactlyOnce(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")

	const endpoints, events = 3, 50
	var receivers []*testreceiver.Receiver
	for i := 0; i < endpoints; i++ {
		rc, base := newReceiver(t)
		receivers = append(receivers, rc)
		s.createEndpoint(p.Key, base+"/ok", "*")
	}
	for i := 0; i < events; i++ {
		if r := s.sendEvent(p.Key, fmt.Sprintf("evt-%d", i), "order.completed", map[string]any{"i": i}); r.Status != http.StatusAccepted {
			t.Fatalf("send: %d %v", r.Status, r.Body)
		}
	}

	for i := 0; i < 3; i++ {
		s.startWorker(withConcurrency(8))
	}

	waitFor(t, 30*time.Second, "all deliveries to succeed", func() bool {
		var n int
		_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM deliveries WHERE status = 'succeeded'`).Scan(&n)
		return n == endpoints*events
	})
	for i, rc := range receivers {
		seen := map[string]int{}
		for _, r := range rc.Requests() {
			seen[r.WebhookID]++
		}
		if len(seen) != events {
			t.Errorf("receiver %d got %d distinct events, want %d", i, len(seen), events)
		}
		for id, n := range seen {
			if n != 1 {
				t.Errorf("receiver %d got event %s %d times", i, id, n)
			}
		}
	}
	var attemptsN int
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts`).Scan(&attemptsN)
	if attemptsN != endpoints*events {
		t.Errorf("%d attempts recorded, want %d", attemptsN, endpoints*events)
	}
}

// Twenty claimers race over 2,000 due deliveries. SKIP LOCKED must hand every
// row to exactly one of them.
func TestConcurrentClaimsNeverOverlap(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	epID, _ := s.createEndpoint(p.Key, "https://hooks.example.com/a", "*")
	ev := s.sendEvent(p.Key, "seed", "order.completed", map[string]any{}).Body["id"].(string)

	const total = 2000
	_, err := s.pool.Exec(context.Background(),
		`INSERT INTO deliveries (id, event_id, endpoint_id, project_id, status, next_attempt_at)
		 SELECT 'dlv_bulk_' || g, $1, $2, $3, 'pending', now() FROM generate_series(1, $4) g`,
		ev, epID, p.ID, total-1) // plus the one created by the event itself
	if err != nil {
		t.Fatal(err)
	}

	store := postgres.NewDeliveryStore(s.pool)
	var mu sync.Mutex
	owner := map[string]int{}
	var wg sync.WaitGroup
	for c := 0; c < 20; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			for {
				got, err := store.Claim(context.Background(), fmt.Sprintf("claimer-%d", c), time.Minute, 25)
				if err != nil {
					t.Errorf("claim: %v", err)
					return
				}
				if len(got) == 0 {
					return
				}
				mu.Lock()
				for _, d := range got {
					owner[d.DeliveryID]++
				}
				mu.Unlock()
			}
		}(c)
	}
	wg.Wait()

	if len(owner) != total {
		t.Errorf("%d distinct deliveries claimed, want %d", len(owner), total)
	}
	for id, n := range owner {
		if n != 1 {
			t.Fatalf("delivery %s was claimed %d times", id, n)
		}
	}
}
