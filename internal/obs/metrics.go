package obs

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

// Every metric is prefixed firewebhook_.
const namespace = "firewebhook"

// NewRegistry returns a registry with the standard Go runtime and process
// metrics. Each process (and each test) uses its own registry, never the
// global one, so registering twice can never panic.
func NewRegistry() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	return reg
}

// ---- API metrics ----

// HTTPMetrics are the API's metrics. A nil *HTTPMetrics is valid and records
// nothing, so code and tests that do not care about metrics can pass nil.
type HTTPMetrics struct {
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	events   *prometheus.CounterVec
}

// NewHTTPMetrics creates the API metrics and registers them on reg.
func NewHTTPMetrics(reg prometheus.Registerer) *HTTPMetrics {
	m := &HTTPMetrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Name: "http_requests_total",
			Help: "HTTP requests handled, by method, route pattern and status code.",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace, Name: "http_request_duration_seconds",
			Help:    "HTTP request latency, by method and route pattern.",
			Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
		}, []string{"method", "route"}),
		events: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Name: "events_ingested_total",
			Help: "Events accepted by the API. result=created for new events, duplicate for repeated Idempotency-Keys.",
		}, []string{"result"}),
	}
	reg.MustRegister(m.requests, m.duration, m.events)
	// Start both series at zero so dashboards and rate() see them immediately.
	m.events.WithLabelValues("created")
	m.events.WithLabelValues("duplicate")
	return m
}

// ObserveRequest records one handled request. route must be the route
// pattern (/v1/endpoints/:endpoint_id), never the raw path: raw paths contain
// IDs and would create a new time series per resource.
func (m *HTTPMetrics) ObserveRequest(method, route string, status int, d time.Duration) {
	if m == nil {
		return
	}
	m.requests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	m.duration.WithLabelValues(method, route).Observe(d.Seconds())
}

// EventIngested records an accepted event.
func (m *HTTPMetrics) EventIngested(duplicate bool) {
	if m == nil {
		return
	}
	if duplicate {
		m.events.WithLabelValues("duplicate").Inc()
	} else {
		m.events.WithLabelValues("created").Inc()
	}
}

// ---- worker metrics ----

// Delivery outcomes, as recorded by WorkerMetrics.Processed.
const (
	OutcomeSucceeded = "succeeded"  // the endpoint answered 2xx
	OutcomeRetry     = "retry"      // failed; scheduled for another attempt
	OutcomeDead      = "dead"       // failed for the last time (or endpoint gone)
	OutcomeAbandoned = "abandoned"  // not completed (shutdown, database error); the reaper will retry it
	OutcomeLeaseLost = "lease_lost" // finished after another worker had taken over; result not applied
)

// WorkerMetrics are the worker's metrics. A nil *WorkerMetrics is valid and
// records nothing.
type WorkerMetrics struct {
	processed        *prometheus.CounterVec
	attemptDuration  *prometheus.HistogramVec
	inFlight         prometheus.Gauge
	reaped           *prometheus.CounterVec
	claimErrors      prometheus.Counter
	retentionDeleted prometheus.Counter
	retentionErrors  prometheus.Counter
}

// NewWorkerMetrics creates the worker metrics and registers them on reg.
func NewWorkerMetrics(reg prometheus.Registerer) *WorkerMetrics {
	m := &WorkerMetrics{
		processed: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Name: "deliveries_processed_total",
			Help: "Deliveries handled by this worker, by outcome (succeeded, retry, dead, abandoned, lease_lost).",
		}, []string{"outcome"}),
		attemptDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace, Name: "delivery_attempt_duration_seconds",
			Help:    "Duration of HTTP delivery attempts, by result (success or failure).",
			Buckets: []float64{.01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30},
		}, []string{"result"}),
		inFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace, Name: "worker_in_flight_deliveries",
			Help: "Deliveries this worker is sending right now.",
		}),
		reaped: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Name: "deliveries_reaped_total",
			Help: "Deliveries recovered from workers whose lease expired, by result (requeued or dead).",
		}, []string{"result"}),
		claimErrors: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: namespace, Name: "claim_errors_total",
			Help: "Failed attempts to claim deliveries from the database.",
		}),
		retentionDeleted: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: namespace, Name: "retention_events_deleted_total",
			Help: "Events (with their deliveries and attempts) deleted by the retention job.",
		}),
		retentionErrors: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: namespace, Name: "retention_errors_total",
			Help: "Failed retention job runs.",
		}),
	}
	reg.MustRegister(m.processed, m.attemptDuration, m.inFlight, m.reaped,
		m.claimErrors, m.retentionDeleted, m.retentionErrors)
	for _, o := range []string{OutcomeSucceeded, OutcomeRetry, OutcomeDead, OutcomeAbandoned, OutcomeLeaseLost} {
		m.processed.WithLabelValues(o)
	}
	m.attemptDuration.WithLabelValues("success")
	m.attemptDuration.WithLabelValues("failure")
	m.reaped.WithLabelValues("requeued")
	m.reaped.WithLabelValues("dead")
	return m
}

// Processed records one handled delivery.
func (m *WorkerMetrics) Processed(outcome string) {
	if m != nil {
		m.processed.WithLabelValues(outcome).Inc()
	}
}

// AttemptFinished records the duration of one HTTP attempt.
func (m *WorkerMetrics) AttemptFinished(success bool, d time.Duration) {
	if m == nil {
		return
	}
	result := "failure"
	if success {
		result = "success"
	}
	m.attemptDuration.WithLabelValues(result).Observe(d.Seconds())
}

// InFlight adjusts the in-flight gauge by delta (+1 when starting, -1 when done).
func (m *WorkerMetrics) InFlight(delta float64) {
	if m != nil {
		m.inFlight.Add(delta)
	}
}

// Reaped records a reaper pass.
func (m *WorkerMetrics) Reaped(requeued, dead int) {
	if m == nil {
		return
	}
	m.reaped.WithLabelValues("requeued").Add(float64(requeued))
	m.reaped.WithLabelValues("dead").Add(float64(dead))
}

// ClaimError records a failed claim.
func (m *WorkerMetrics) ClaimError() {
	if m != nil {
		m.claimErrors.Inc()
	}
}

// RetentionRun records a retention pass: how many events it deleted, and
// whether it failed.
func (m *WorkerMetrics) RetentionRun(deleted int, failed bool) {
	if m == nil {
		return
	}
	m.retentionDeleted.Add(float64(deleted))
	if failed {
		m.retentionErrors.Inc()
	}
}

// ---- queue gauges ----

// QueueStatsFunc reads the current queue state from the database.
type QueueStatsFunc func(ctx context.Context) (domain.QueueStats, error)

type queueCollector struct {
	stats                                 QueueStatsFunc
	pending, due, inFlight, oldestAge, up *prometheus.Desc
}

// NewQueueCollector reports the delivery queue's state, read from the
// database at scrape time. Every worker can register it: the values describe
// the shared queue, so aggregate them with max(), not sum().
func NewQueueCollector(stats QueueStatsFunc) prometheus.Collector {
	d := func(name, help string) *prometheus.Desc {
		return prometheus.NewDesc(prometheus.BuildFQName(namespace, "", name), help, nil, nil)
	}
	return &queueCollector{
		stats:     stats,
		pending:   d("deliveries_pending", "Deliveries waiting for an attempt, due or not."),
		due:       d("deliveries_due", "Pending deliveries whose attempt is due now (the backlog)."),
		inFlight:  d("deliveries_in_flight", "Deliveries claimed by a worker."),
		oldestAge: d("oldest_due_delivery_age_seconds", "How long the oldest due delivery has been waiting past its due time."),
		up:        d("queue_stats_up", "1 if the queue statistics could be read from the database, else 0."),
	}
}

func (c *queueCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.pending
	ch <- c.due
	ch <- c.inFlight
	ch <- c.oldestAge
	ch <- c.up
}

func (c *queueCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s, err := c.stats(ctx)
	if err != nil {
		ch <- prometheus.MustNewConstMetric(c.up, prometheus.GaugeValue, 0)
		return
	}
	ch <- prometheus.MustNewConstMetric(c.up, prometheus.GaugeValue, 1)
	ch <- prometheus.MustNewConstMetric(c.pending, prometheus.GaugeValue, float64(s.Pending))
	ch <- prometheus.MustNewConstMetric(c.due, prometheus.GaugeValue, float64(s.Due))
	ch <- prometheus.MustNewConstMetric(c.inFlight, prometheus.GaugeValue, float64(s.InFlight))
	ch <- prometheus.MustNewConstMetric(c.oldestAge, prometheus.GaugeValue, s.OldestDueAge.Seconds())
}

// ---- metrics endpoint ----

// MetricsServer serves /metrics (and /healthz) on its own address, separate
// from the public API, so metrics are not exposed to the internet by default.
type MetricsServer struct {
	srv  *http.Server
	addr string
	done chan struct{}
}

// Addr is the address actually bound (useful with port 0).
func (m *MetricsServer) Addr() string { return m.addr }

// StartMetricsServer binds addr immediately (so a port conflict is reported
// at startup, not lost in a goroutine) and serves in the background.
func StartMetricsServer(addr string, reg *prometheus.Registry, logger *slog.Logger) (*MetricsServer, error) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{Registry: reg}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	m := &MetricsServer{
		srv:  &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second},
		addr: ln.Addr().String(),
		done: make(chan struct{}),
	}
	go func() {
		defer close(m.done)
		logger.Info("metrics listening", slog.String("addr", ln.Addr().String()))
		if err := m.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("metrics server stopped", slog.Any("error", err))
		}
	}()
	return m, nil
}

// Stop shuts the server down, waiting up to the context deadline.
func (m *MetricsServer) Stop(ctx context.Context) error {
	err := m.srv.Shutdown(ctx)
	<-m.done
	return err
}
