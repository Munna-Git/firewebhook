package integration

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Munna-Git/firewebhook/internal/loadtest"
	"github.com/Munna-Git/firewebhook/internal/worker"
)

// The load-test tool, run against a real API and worker: every event must be
// delivered exactly once and the report must add up.
func TestLoadTestToolEndToEnd(t *testing.T) {
	s := newServer(t, withLocalDestinations())
	api := httptest.NewServer(s.handler)
	t.Cleanup(api.Close)
	s.startWorker(func(o *worker.Options) { o.Concurrency = 16 })

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rep, err := loadtest.Run(ctx, loadtest.Config{
		APIURL: api.URL, Events: 200, Concurrency: 10, Listen: "127.0.0.1:0", Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Accepted != 200 || rep.Delivered != 200 || rep.Missing != 0 || rep.Errors != 0 || rep.Duplicates != 0 {
		t.Fatalf("report: %+v", rep)
	}
	if rep.EndToEnd.P50 <= 0 || rep.EndToEnd.P50 > rep.EndToEnd.P99 || rep.EndToEnd.P99 > rep.EndToEnd.Max {
		t.Errorf("percentiles are not ordered: %+v", rep.EndToEnd)
	}
	if rep.IngestRate() <= 0 || rep.DeliveryRate() <= 0 {
		t.Errorf("rates: %v %v", rep.IngestRate(), rep.DeliveryRate())
	}
}

// With a tight rate limit the tool waits for Retry-After and retries with the
// same Idempotency-Key: everything still arrives, and nothing twice.
func TestLoadTestToolSurvivesRateLimiting(t *testing.T) {
	s := newServer(t, withLocalDestinations(), withRateLimit(20))
	api := httptest.NewServer(s.handler)
	t.Cleanup(api.Close)
	s.startWorker()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rep, err := loadtest.Run(ctx, loadtest.Config{
		APIURL: api.URL, Events: 60, Concurrency: 10, Listen: "127.0.0.1:0", Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.RateLimited == 0 {
		t.Error("expected some 429s at 20 req/s")
	}
	if rep.Delivered != 60 || rep.Duplicates != 0 || rep.Errors != 0 {
		t.Errorf("report: %+v", rep)
	}
}
