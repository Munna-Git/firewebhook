package obs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

func TestNilMetricsAreSafe(t *testing.T) {
	var h *HTTPMetrics
	h.ObserveRequest("GET", "/x", 200, time.Millisecond)
	h.EventIngested(true)
	var w *WorkerMetrics
	w.Processed(OutcomeSucceeded)
	w.AttemptFinished(true, time.Second)
	w.InFlight(1)
	w.Reaped(1, 1)
	w.ClaimError()
	w.RetentionRun(3, true)
}

func TestHTTPMetrics(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewHTTPMetrics(reg)
	m.ObserveRequest("GET", "/v1/endpoints/:endpoint_id", 200, 20*time.Millisecond)
	m.ObserveRequest("GET", "/v1/endpoints/:endpoint_id", 200, 30*time.Millisecond)
	m.ObserveRequest("GET", "/v1/endpoints/:endpoint_id", 404, time.Millisecond)
	m.EventIngested(false)
	m.EventIngested(true)
	m.EventIngested(true)

	if got := testutil.ToFloat64(m.requests.WithLabelValues("GET", "/v1/endpoints/:endpoint_id", "200")); got != 2 {
		t.Errorf("200 requests = %v, want 2", got)
	}
	if got := testutil.ToFloat64(m.events.WithLabelValues("duplicate")); got != 2 {
		t.Errorf("duplicates = %v, want 2", got)
	}
	if got := testutil.ToFloat64(m.events.WithLabelValues("created")); got != 1 {
		t.Errorf("created = %v, want 1", got)
	}
	if n := testutil.CollectAndCount(m.duration); n != 1 {
		t.Errorf("want 1 latency series (one route+method), got %d", n)
	}
}

func TestWorkerMetricsStartAtZero(t *testing.T) {
	reg := prometheus.NewRegistry()
	NewWorkerMetrics(reg)
	// Every outcome series exists before anything happened, so a dashboard's
	// rate() works from the first scrape.
	if n := testutil.CollectAndCount(reg, "firewebhook_deliveries_processed_total"); n != 5 {
		t.Errorf("want 5 outcome series, got %d", n)
	}
}

func TestQueueCollector(t *testing.T) {
	stats := domain.QueueStats{Pending: 7, Due: 3, InFlight: 2, OldestDueAge: 90 * time.Second}
	c := NewQueueCollector(func(context.Context) (domain.QueueStats, error) { return stats, nil })

	want := `
# HELP firewebhook_deliveries_due Pending deliveries whose attempt is due now (the backlog).
# TYPE firewebhook_deliveries_due gauge
firewebhook_deliveries_due 3
# HELP firewebhook_oldest_due_delivery_age_seconds How long the oldest due delivery has been waiting past its due time.
# TYPE firewebhook_oldest_due_delivery_age_seconds gauge
firewebhook_oldest_due_delivery_age_seconds 90
# HELP firewebhook_queue_stats_up 1 if the queue statistics could be read from the database, else 0.
# TYPE firewebhook_queue_stats_up gauge
firewebhook_queue_stats_up 1
`
	if err := testutil.CollectAndCompare(c, strings.NewReader(want),
		"firewebhook_deliveries_due", "firewebhook_oldest_due_delivery_age_seconds", "firewebhook_queue_stats_up"); err != nil {
		t.Error(err)
	}

	failing := NewQueueCollector(func(context.Context) (domain.QueueStats, error) { return domain.QueueStats{}, errors.New("db down") })
	wantDown := `
# HELP firewebhook_queue_stats_up 1 if the queue statistics could be read from the database, else 0.
# TYPE firewebhook_queue_stats_up gauge
firewebhook_queue_stats_up 0
`
	if err := testutil.CollectAndCompare(failing, strings.NewReader(wantDown)); err != nil {
		t.Errorf("a failing database must report up=0 and nothing else: %v", err)
	}
}

func TestMetricsServer(t *testing.T) {
	reg := NewRegistry()
	NewWorkerMetrics(reg).Processed(OutcomeRetry)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	srv, err := StartMetricsServer("127.0.0.1:0", reg, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Stop(ctx); err != nil {
			t.Errorf("stop: %v", err)
		}
	}()

	for path, want := range map[string]string{
		"/metrics": `firewebhook_deliveries_processed_total{outcome="retry"} 1`,
		"/healthz": `"ok"`,
	} {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+srv.Addr()+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), want) {
			t.Errorf("%s: %d, want body containing %q", path, resp.StatusCode, want)
		}
	}

	// A port that is already taken is reported at once, not lost in a goroutine.
	if _, err := StartMetricsServer(srv.Addr(), reg, logger); err == nil {
		t.Error("binding a port in use should fail immediately")
	}
}
