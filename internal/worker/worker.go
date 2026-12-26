// Package worker runs the delivery loop: claim due deliveries from PostgreSQL,
// send them concurrently, and recover deliveries abandoned by dead workers.
package worker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	mrand "math/rand"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Munna-Git/firewebhook/internal/app"
	"github.com/Munna-Git/firewebhook/internal/domain"
	"github.com/Munna-Git/firewebhook/internal/obs"
	"github.com/Munna-Git/firewebhook/internal/security"
	"github.com/Munna-Git/firewebhook/internal/sender"
	"github.com/Munna-Git/firewebhook/internal/store/postgres"
)

// Options configures a Worker.
type Options struct {
	Logger     *slog.Logger
	Pool       *pgxpool.Pool
	SecretsKey []byte
	// AllowLocalDestinations (development only) lets the sender connect to
	// private and loopback addresses.
	AllowLocalDestinations bool

	Concurrency     int           // deliveries in flight at once
	PollInterval    time.Duration // wait before polling again when the queue is empty
	Lease           time.Duration // how long a claimed delivery is reserved
	ReaperInterval  time.Duration // how often to look for abandoned deliveries
	ShutdownTimeout time.Duration // how long to let in-flight deliveries finish on shutdown

	// Policy overrides the retry schedule (tests use millisecond schedules).
	Policy *domain.RetryPolicy

	// RetentionInterval is how often to delete data older than each project's
	// retention period. Zero disables the retention job in this worker.
	RetentionInterval time.Duration

	// Metrics records what the worker does; nil records nothing.
	Metrics *obs.WorkerMetrics
}

// retentionBatch is how many events one retention transaction deletes.
const retentionBatch = 500

// purger deletes expired data (implemented by postgres.RetentionStore).
type purger interface {
	PurgeBatch(ctx context.Context, limit int) (int, error)
}

// Worker is one delivery worker process. Run as many as you like: they
// coordinate only through the database.
type Worker struct {
	id              string
	log             *slog.Logger
	queue           app.DeliveryQueue
	processor       *app.Processor
	purger          purger
	metrics         *obs.WorkerMetrics
	retention       time.Duration
	concurrency     int
	pollInterval    time.Duration
	lease           time.Duration
	reaperInterval  time.Duration
	shutdownTimeout time.Duration
}

// New builds a Worker from its options.
func New(o Options) (*Worker, error) {
	switch {
	case o.Concurrency < 1:
		return nil, errors.New("worker: concurrency must be at least 1")
	case o.PollInterval <= 0 || o.Lease <= 0 || o.ReaperInterval <= 0 || o.ShutdownTimeout <= 0:
		return nil, errors.New("worker: poll interval, lease, reaper interval and shutdown timeout must be positive")
	case o.RetentionInterval < 0:
		return nil, errors.New("worker: retention interval must not be negative")
	}
	box, err := security.NewSecretBox(o.SecretsKey)
	if err != nil {
		return nil, fmt.Errorf("worker: secrets key: %w", err)
	}

	policy := domain.DefaultRetryPolicy()
	if o.Policy != nil {
		policy = *o.Policy
	}

	id := newID()
	deliveries := postgres.NewDeliveryStore(o.Pool)
	endpoints := postgres.NewEndpointStore(o.Pool)
	snd := sender.New(sender.Options{AllowLocal: o.AllowLocalDestinations})

	return &Worker{
		id:              id,
		log:             o.Logger.With(slog.String("worker_id", id)),
		queue:           deliveries,
		processor:       app.NewProcessor(id, deliveries, endpoints, box, snd, policy),
		purger:          postgres.NewRetentionStore(o.Pool),
		metrics:         o.Metrics,
		retention:       o.RetentionInterval,
		concurrency:     o.Concurrency,
		pollInterval:    o.PollInterval,
		lease:           o.Lease,
		reaperInterval:  o.ReaperInterval,
		shutdownTimeout: o.ShutdownTimeout,
	}, nil
}

// ID identifies this worker in the delivery table (locked_by) and in logs.
func (w *Worker) ID() string { return w.id }

func newID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "worker"
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%d-%s", host, os.Getpid(), hex.EncodeToString(b))
}

// Run delivers until ctx is cancelled, then shuts down gracefully:
//
//  1. it stops claiming new deliveries;
//  2. it lets deliveries already in flight finish, for up to ShutdownTimeout;
//  3. past that, it cancels them. A cancelled delivery is not recorded; its
//     lease expires and the reaper (in any worker) puts it back in the queue.
//
// It returns nil after a clean shutdown and an error if step 3 was needed.
func (w *Worker) Run(ctx context.Context) error {
	// In-flight work must outlive the shutdown signal, so its context is cut
	// loose from ctx and cancelled only by step 3.
	workCtx, cancelWork := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelWork()

	w.log.Info("worker started",
		slog.Int("concurrency", w.concurrency),
		slog.Duration("poll_interval", w.pollInterval),
		slog.Duration("lease", w.lease),
	)

	var inFlight sync.WaitGroup
	var background sync.WaitGroup // the reaper and the retention job
	background.Add(1)
	go func() {
		defer background.Done()
		w.reapLoop(ctx, workCtx)
	}()
	if w.retention > 0 {
		background.Add(1)
		go func() {
			defer background.Done()
			w.retentionLoop(ctx, workCtx)
		}()
	}

	w.claimLoop(ctx, workCtx, &inFlight)

	w.log.Info("shutdown: no longer claiming; waiting for in-flight deliveries")
	done := make(chan struct{})
	go func() { inFlight.Wait(); close(done) }()

	var forced bool
	select {
	case <-done:
	case <-time.After(w.shutdownTimeout):
		forced = true
		w.log.Warn("shutdown timeout reached: cancelling in-flight deliveries (they will be retried after their lease expires)")
		cancelWork()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	background.Wait()

	if forced {
		return errors.New("worker: shutdown timed out with deliveries still in flight")
	}
	w.log.Info("worker stopped cleanly")
	return nil
}

// claimLoop pulls work until ctx is cancelled. It never claims more than it
// has free slots for, so a claimed delivery never sits idle while its lease
// runs down.
func (w *Worker) claimLoop(ctx, workCtx context.Context, inFlight *sync.WaitGroup) {
	slots := make(chan struct{}, w.concurrency) // one token per delivery in flight
	freed := make(chan struct{}, 1)             // poked whenever a slot frees up
	failures := 0

	for ctx.Err() == nil {
		free := cap(slots) - len(slots)
		if free == 0 {
			select {
			case <-freed:
			case <-ctx.Done():
			case <-time.After(w.pollInterval): // safety net; normally <-freed fires
			}
			continue
		}

		// The claim itself is not tied to ctx: once the database has leased
		// rows to us we must also receive them, or they would sit in flight
		// until the lease expired.
		claimCtx, cancel := context.WithTimeout(workCtx, 10*time.Second)
		claimed, err := w.queue.Claim(claimCtx, w.id, w.lease, free)
		cancel()
		if err != nil {
			failures++
			w.metrics.ClaimError()
			w.log.Error("claiming deliveries failed", slog.Any("error", err), slog.Int("consecutive_failures", failures))
			sleep(ctx, backoff(failures))
			continue
		}
		failures = 0

		for _, d := range claimed {
			slots <- struct{}{} // never blocks: only this goroutine adds tokens, and we checked free
			inFlight.Add(1)
			w.metrics.InFlight(1)
			go func(d domain.ClaimedDelivery) {
				defer func() {
					w.metrics.InFlight(-1)
					<-slots
					inFlight.Done()
					select {
					case freed <- struct{}{}:
					default:
					}
				}()
				w.handle(workCtx, d)
			}(d)
		}

		if len(claimed) < free { // the queue is drained: wait before polling again
			sleep(ctx, jitter(w.pollInterval))
		}
	}
}

// handle processes one delivery. It never lets a panic take the worker down.
func (w *Worker) handle(ctx context.Context, d domain.ClaimedDelivery) {
	log := w.log.With(
		slog.String("delivery_id", d.DeliveryID),
		slog.String("event_id", d.EventID),
		slog.String("project_id", d.ProjectID),
		slog.Int("attempt", d.AttemptCount),
	)
	defer func() {
		if r := recover(); r != nil {
			w.metrics.Processed(obs.OutcomeAbandoned)
			log.Error("panic while processing delivery; its lease will expire and it will be retried", slog.Any("panic", r))
		}
	}()

	out, err := w.processor.Process(ctx, d)
	if err == nil && out.Attempted {
		w.metrics.AttemptFinished(out.Status == domain.DeliverySucceeded, out.Duration)
	}
	switch {
	case err != nil:
		w.metrics.Processed(obs.OutcomeAbandoned)
		log.Error("delivery not completed; it stays in flight until its lease expires", slog.Any("error", err))
	case !out.Applied:
		w.metrics.Processed(obs.OutcomeLeaseLost)
		log.Warn("delivery result discarded: the lease was lost to another worker", slog.String("status", string(out.Status)))
	default:
		w.metrics.Processed(outcomeLabel(out.Status))
		log.Info("delivery processed",
			slog.String("status", string(out.Status)),
			slog.Int("http_status", out.HTTPStatus),
			slog.Duration("duration", out.Duration),
		)
	}
}

// reapLoop periodically returns deliveries abandoned by dead workers to the
// queue. Every worker runs one; they cannot conflict because the reap query
// skips rows another reaper has locked.
func (w *Worker) reapLoop(ctx, workCtx context.Context) {
	w.reapOnce(workCtx)
	t := time.NewTicker(w.reaperInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.reapOnce(workCtx)
		}
	}
}

func (w *Worker) reapOnce(ctx context.Context) {
	reapCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := w.queue.ReapExpired(reapCtx)
	if err != nil {
		w.log.Error("reaping expired deliveries failed", slog.Any("error", err))
		return
	}
	w.metrics.Reaped(res.Requeued, res.DeadLettered)
	if res.Requeued > 0 || res.DeadLettered > 0 {
		w.log.Warn("recovered deliveries abandoned by a stopped worker",
			slog.Int("requeued", res.Requeued), slog.Int("dead_lettered", res.DeadLettered))
	}
}

// retentionLoop deletes expired data now and then every RetentionInterval.
// Every worker may run it; SKIP LOCKED in the purge keeps them from blocking
// one another.
func (w *Worker) retentionLoop(ctx, workCtx context.Context) {
	w.purgeExpired(ctx, workCtx)
	t := time.NewTicker(w.retention)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.purgeExpired(ctx, workCtx)
		}
	}
}

// purgeExpired deletes expired events batch by batch until none are left or
// shutdown begins (a half-finished purge is fine: the next run continues it).
func (w *Worker) purgeExpired(ctx, workCtx context.Context) {
	total := 0
	for ctx.Err() == nil {
		batchCtx, cancel := context.WithTimeout(workCtx, 30*time.Second)
		n, err := w.purger.PurgeBatch(batchCtx, retentionBatch)
		cancel()
		if err != nil {
			w.metrics.RetentionRun(total, true)
			w.log.Error("retention job failed", slog.Any("error", err), slog.Int("deleted_before_failure", total))
			return
		}
		total += n
		if n < retentionBatch {
			break
		}
	}
	w.metrics.RetentionRun(total, false)
	if total > 0 {
		w.log.Info("retention job deleted expired events", slog.Int("events_deleted", total))
	}
}

func outcomeLabel(s domain.DeliveryStatus) string {
	switch s {
	case domain.DeliverySucceeded:
		return obs.OutcomeSucceeded
	case domain.DeliveryPending:
		return obs.OutcomeRetry
	default:
		return obs.OutcomeDead
	}
}

// sleep waits for d or until ctx ends.
func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

// jitter spreads d by +/-20% so several workers do not poll in lockstep.
func jitter(d time.Duration) time.Duration {
	return time.Duration(float64(d) * (0.8 + 0.4*mrand.Float64())) //nolint:gosec // not security-sensitive
}

// backoff is the pause after n consecutive claim failures: 0.5s, 1s, 2s ... 10s.
func backoff(n int) time.Duration {
	d := 500 * time.Millisecond * time.Duration(math.Pow(2, float64(minInt(n-1, 5))))
	if d > 10*time.Second {
		d = 10 * time.Second
	}
	return d
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
