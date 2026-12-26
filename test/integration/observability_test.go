package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Munna-Git/firewebhook/internal/domain"
	"github.com/Munna-Git/firewebhook/internal/obs"
	"github.com/Munna-Git/firewebhook/internal/server"
	"github.com/Munna-Git/firewebhook/internal/store/postgres"
	"github.com/Munna-Git/firewebhook/internal/worker"
)

// ---- retention ----

// ageEvent moves an event (and its deliveries) back in time.
func (s *testServer) ageEvent(eventID string, days int) {
	s.t.Helper()
	_, err := s.pool.Exec(context.Background(),
		`UPDATE events SET created_at = now() - make_interval(days => $2) WHERE id = $1`, eventID, days)
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s *testServer) exists(table, id string) bool {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table+` WHERE id = $1`, id).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n == 1
}

func TestRetentionDeletesOnlyExpiredFinishedEvents(t *testing.T) {
	s := newServer(t)
	short := s.newProject("short@example.com") // retention 7 days
	long := s.newProject("long@example.com")   // default 30 days
	s.setSettings(short, map[string]any{"retention_days": 7})
	s.createEndpoint(short.Key, "https://hooks.example.com/a", "*")
	s.createEndpoint(long.Key, "https://hooks.example.com/a", "*")
	ctx := context.Background()

	send := func(p project, key string, ageDays int, status string) (eventID, deliveryID string) {
		r := s.sendEvent(p.Key, key, "order.completed", map[string]any{})
		eventID = r.Body["id"].(string)
		deliveryID = s.deliveriesOf(p.Key, eventID)[0]["id"].(string)
		if status != "pending" {
			_, err := s.pool.Exec(ctx, `UPDATE deliveries SET status = $2, next_attempt_at = NULL WHERE id = $1`, deliveryID, status)
			if err != nil {
				t.Fatal(err)
			}
		}
		_, err := s.pool.Exec(ctx,
			`INSERT INTO delivery_attempts (id, delivery_id, attempt_number, started_at, duration_ms, response_status)
			 VALUES ($1, $2, 1, now(), 5, 200)`, "att_"+key, deliveryID)
		if err != nil {
			t.Fatal(err)
		}
		s.ageEvent(eventID, ageDays)
		return eventID, deliveryID
	}

	expired, expiredDelivery := send(short, "a", 10, "succeeded") // 10 days > 7: goes
	expiredDead, _ := send(short, "b", 10, "dead")                // dead counts as finished: goes
	stillPending, _ := send(short, "c", 10, "pending")            // old but still being delivered: stays
	recent, _ := send(short, "d", 3, "succeeded")                 // 3 days < 7: stays
	otherProject, _ := send(long, "e", 10, "succeeded")           // 10 days < 30: stays
	veryOld, _ := send(long, "f", 31, "succeeded")                // 31 days > 30: goes

	n, err := postgres.NewRetentionStore(s.pool).PurgeBatch(ctx, 500)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("deleted %d events, want 3", n)
	}
	for id, want := range map[string]bool{
		expired: false, expiredDead: false, veryOld: false,
		stillPending: true, recent: true, otherProject: true,
	} {
		if got := s.exists("events", id); got != want {
			t.Errorf("event %s exists=%v, want %v", id, got, want)
		}
	}
	// Deliveries and attempts went with their event.
	if s.exists("deliveries", expiredDelivery) || s.exists("delivery_attempts", "att_a") {
		t.Error("deliveries/attempts of a deleted event were left behind")
	}
	if !s.exists("delivery_attempts", "att_c") {
		t.Error("attempts of a kept event were deleted")
	}

	// Nothing left to do: a second run deletes nothing.
	if n, _ := postgres.NewRetentionStore(s.pool).PurgeBatch(ctx, 500); n != 0 {
		t.Errorf("second run deleted %d", n)
	}
}

func TestRetentionWorksInBatches(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		r := s.sendEvent(p.Key, "k"+string(rune('0'+i)), "order.completed", map[string]any{})
		s.ageEvent(r.Body["id"].(string), 40)
	}
	store := postgres.NewRetentionStore(s.pool)
	var got []int
	for {
		n, err := store.PurgeBatch(ctx, 2)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, n)
		if n < 2 {
			break
		}
	}
	if len(got) != 3 || got[0] != 2 || got[1] != 2 || got[2] != 1 {
		t.Errorf("batches %v, want [2 2 1]", got)
	}
}

func TestWorkerRunsTheRetentionJob(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	r := s.sendEvent(p.Key, "old", "order.completed", map[string]any{}) // no endpoints: no deliveries
	old := r.Body["id"].(string)
	s.ageEvent(old, 40)

	reg := prometheus.NewRegistry()
	m := obs.NewWorkerMetrics(reg)
	s.startWorker(func(o *worker.Options) {
		o.RetentionInterval = 100 * time.Millisecond
		o.Metrics = m
	})
	waitFor(t, 10*time.Second, "the retention job to delete the old event", func() bool { return !s.exists("events", old) })
	waitFor(t, 5*time.Second, "the retention metric", func() bool {
		return metricValue(t, reg, "firewebhook_retention_events_deleted_total") == 1
	})
}

// ---- queue gauges ----

func TestQueueStats(t *testing.T) {
	s := newServer(t)
	p := s.newProject("a@example.com")
	s.createEndpoint(p.Key, "https://hooks.example.com/a", "*")
	ctx := context.Background()
	var ids []string
	for i := 0; i < 4; i++ {
		ev := s.sendEvent(p.Key, "k"+string(rune('0'+i)), "order.completed", map[string]any{}).Body["id"].(string)
		ids = append(ids, s.deliveriesOf(p.Key, ev)[0]["id"].(string))
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE deliveries SET next_attempt_at = now() - interval '2 minutes' WHERE id = $1`, ids[0]) // due, late
	exec(`UPDATE deliveries SET next_attempt_at = now() + interval '1 hour' WHERE id = $1`, ids[1])    // pending, not due
	exec(`UPDATE deliveries SET status = 'in_flight', locked_by = 'w', locked_until = now() + interval '1 minute', next_attempt_at = NULL WHERE id = $1`, ids[2])
	exec(`UPDATE deliveries SET status = 'succeeded', next_attempt_at = NULL WHERE id = $1`, ids[3])

	st, err := postgres.NewDeliveryStore(s.pool).QueueStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Pending != 2 || st.Due != 1 || st.InFlight != 1 {
		t.Errorf("stats = %+v, want pending 2, due 1, in flight 1", st)
	}
	if st.OldestDueAge < 119*time.Second || st.OldestDueAge > 10*time.Minute {
		t.Errorf("oldest due age = %s, want about 2m", st.OldestDueAge)
	}

	// An empty queue reports zero age, not an error.
	exec(`UPDATE deliveries SET status = 'succeeded', next_attempt_at = NULL, locked_until = NULL`)
	st, err = postgres.NewDeliveryStore(s.pool).QueueStats(ctx)
	if err != nil || st != (domain.QueueStats{}) {
		t.Errorf("empty queue: %+v %v", st, err)
	}
}

// ---- worker metrics ----

// metricValue reads one sample from reg: a counter's or gauge's value, or a
// histogram's observation count. labels are name, value pairs that must match.
// It returns -1 if no such sample exists.
func metricValue(t *testing.T, reg *prometheus.Registry, name string, labels ...string) float64 {
	t.Helper()
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range families {
		if f.GetName() != name {
			continue
		}
	samples:
		for _, m := range f.GetMetric() {
			for k := 0; k+1 < len(labels); k += 2 {
				found := false
				for _, l := range m.GetLabel() {
					if l.GetName() == labels[k] && l.GetValue() == labels[k+1] {
						found = true
					}
				}
				if !found {
					continue samples
				}
			}
			switch {
			case m.GetHistogram() != nil:
				return float64(m.GetHistogram().GetSampleCount())
			case m.GetGauge() != nil:
				return m.GetGauge().GetValue()
			case m.GetCounter() != nil:
				return m.GetCounter().GetValue()
			}
		}
	}
	return -1
}

func TestWorkerMetrics(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	_, base := newReceiver(t)
	s.createEndpoint(p.Key, base+"/flaky/2", "*")

	reg := prometheus.NewRegistry()
	m := obs.NewWorkerMetrics(reg)
	reg.MustRegister(obs.NewQueueCollector(postgres.NewDeliveryStore(s.pool).QueueStats))
	s.startWorker(func(o *worker.Options) { o.Metrics = m })

	_, deliveryID := s.sendOne(p.Key, "order.completed")
	s.waitStatus(p.Key, deliveryID, "succeeded", 10*time.Second)

	val := func(name string, labels ...string) float64 { return metricValue(t, reg, name, labels...) }
	waitFor(t, 5*time.Second, "the success to be counted", func() bool {
		return val("firewebhook_deliveries_processed_total", "outcome", "succeeded") == 1
	})
	if got := val("firewebhook_deliveries_processed_total", "outcome", "retry"); got != 2 {
		t.Errorf("retries = %v, want 2", got)
	}
	if got := val("firewebhook_delivery_attempt_duration_seconds", "result", "failure"); got != 2 {
		t.Errorf("failed attempt observations = %v, want 2", got)
	}
	if got := val("firewebhook_delivery_attempt_duration_seconds", "result", "success"); got != 1 {
		t.Errorf("successful attempt observations = %v, want 1", got)
	}
	if got := val("firewebhook_worker_in_flight_deliveries"); got != 0 {
		t.Errorf("in flight = %v after everything finished", got)
	}
	if got := val("firewebhook_queue_stats_up"); got != 1 {
		t.Errorf("queue_stats_up = %v", got)
	}
}

func TestReaperMetrics(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	p := s.newProject("a@example.com")
	_, base := newReceiver(t)
	s.createEndpoint(p.Key, base+"/ok", "*")
	_, deliveryID := s.sendOne(p.Key, "order.completed")
	if _, err := postgres.NewDeliveryStore(s.pool).Claim(context.Background(), "crashed", time.Second, 1); err != nil {
		t.Fatal(err)
	}

	reg := prometheus.NewRegistry()
	m := obs.NewWorkerMetrics(reg)
	s.startWorker(func(o *worker.Options) { o.Metrics = m })
	s.waitStatus(p.Key, deliveryID, "succeeded", 15*time.Second)
	if got := metricValue(t, reg, "firewebhook_deliveries_reaped_total", "result", "requeued"); got != 1 {
		t.Errorf("reaped requeued = %v, want 1", got)
	}
}

// ---- API metrics ----

func TestAPIMetricsUseRoutePatterns(t *testing.T) {
	reg := prometheus.NewRegistry()
	s := newServer(t, func(o *server.Options) { o.Metrics = obs.NewHTTPMetrics(reg) })
	p := s.newProject("a@example.com")
	id1, _ := s.createEndpoint(p.Key, "https://hooks.example.com/a", "*")
	id2, _ := s.createEndpoint(p.Key, "https://hooks.example.com/b", "*")
	s.do("GET", "/v1/endpoints/"+id1, nil, p.Key)
	s.do("GET", "/v1/endpoints/"+id2, nil, p.Key)
	s.do("GET", "/no/such/path/123", nil, "")
	s.sendEvent(p.Key, "k", "order.completed", map[string]any{})
	s.sendEvent(p.Key, "k", "order.completed", map[string]any{})

	val := func(name string, labels ...string) float64 { return metricValue(t, reg, name, labels...) }
	if got := val("firewebhook_http_requests_total", "route", "/v1/endpoints/:endpoint_id", "status", "200"); got != 2 {
		t.Errorf("two different endpoint IDs should share one series with value 2, got %v", got)
	}
	if got := val("firewebhook_http_requests_total", "route", "unmatched", "status", "404"); got != 1 {
		t.Errorf("unknown path: %v", got)
	}
	if got := val("firewebhook_events_ingested_total", "result", "created"); got != 1 {
		t.Errorf("created events: %v", got)
	}
	if got := val("firewebhook_events_ingested_total", "result", "duplicate"); got != 1 {
		t.Errorf("duplicate events: %v", got)
	}
	// No series may contain a raw ID.
	families, _ := reg.Gather()
	for _, f := range families {
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "route" && (strings.Contains(l.GetValue(), id1) || strings.Contains(l.GetValue(), "123")) {
					t.Errorf("raw path leaked into a label: %s", l.GetValue())
				}
			}
		}
	}
}
