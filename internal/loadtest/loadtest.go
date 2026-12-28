// Package loadtest measures FireWebhook end to end: how fast the API accepts
// events, and how long it takes until each one actually reaches a receiver.
//
// It runs its own receiver, provisions a fresh account, project, API key and
// endpoint through the public API, fires events concurrently, and times every
// event from the moment the POST starts until the first delivery arrives.
package loadtest

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Config describes one run.
type Config struct {
	APIURL      string        // e.g. http://localhost:8080
	Events      int           // how many events to send
	Concurrency int           // parallel senders
	Listen      string        // address the built-in receiver listens on, e.g. :9300
	ReceiverURL string        // how the worker reaches the receiver; empty means the receiver's own address
	Timeout     time.Duration // give up waiting for deliveries after this long
	// NoWait skips the built-in receiver: events go to ReceiverURL (required),
	// for example a deployed receiver, and deliveries are not measured here.
	// Use it against a live deployment and watch deliveries in Grafana.
	NoWait bool
	Log    io.Writer // progress messages; nil for none
}

// Report is what a run measured.
type Report struct {
	Events      int
	Accepted    int
	Errors      int // requests that failed for a reason other than rate limiting
	RateLimited int // 429 responses (each was retried after Retry-After)
	Delivered   int // distinct events that reached the receiver
	Duplicates  int // deliveries beyond the first for the same event (at-least-once in action)
	Missing     int // accepted but not delivered before the timeout
	// DeliveryMeasured is false in NoWait runs: Delivered, Duplicates, Missing
	// and EndToEnd are then not known.
	DeliveryMeasured bool

	IngestDuration time.Duration // first send to last API response
	TotalDuration  time.Duration // first send to last delivery
	Ingest         Percentiles   // API response time per event
	EndToEnd       Percentiles   // POST start to first delivery, per event
}

// Percentiles summarises a latency distribution.
type Percentiles struct{ P50, P95, P99, Max time.Duration }

// IngestRate is events accepted per second.
func (r Report) IngestRate() float64 { return rate(r.Accepted, r.IngestDuration) }

// DeliveryRate is events delivered per second, measured end to end.
func (r Report) DeliveryRate() float64 { return rate(r.Delivered, r.TotalDuration) }

func rate(n int, d time.Duration) float64 {
	if d <= 0 {
		return 0
	}
	return float64(n) / d.Seconds()
}

// receiver records the first arrival time of every webhook-id.
type receiver struct {
	mu         sync.Mutex
	first      map[string]time.Time
	duplicates int
}

func (rc *receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	now := time.Now()
	id := r.Header.Get("webhook-id")
	rc.mu.Lock()
	if _, seen := rc.first[id]; seen {
		rc.duplicates++
	} else {
		rc.first[id] = now
	}
	rc.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (rc *receiver) count() int {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return len(rc.first)
}

// Run executes one load test.
func Run(ctx context.Context, cfg Config) (*Report, error) {
	if cfg.Events < 1 || cfg.Concurrency < 1 {
		return nil, errors.New("loadtest: events and concurrency must be at least 1")
	}
	logf := func(format string, a ...any) {
		if cfg.Log != nil {
			_, _ = fmt.Fprintf(cfg.Log, format+"\n", a...)
		}
	}

	// 1. Receiver (unless deliveries go to a remote one).
	rc := &receiver{first: make(map[string]time.Time)}
	if cfg.NoWait {
		if cfg.ReceiverURL == "" {
			return nil, errors.New("loadtest: NoWait needs a ReceiverURL")
		}
	} else {
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
		if err != nil {
			return nil, fmt.Errorf("receiver: %w", err)
		}
		if cfg.ReceiverURL == "" {
			cfg.ReceiverURL = "http://" + ln.Addr().String()
		}
		srv := &http.Server{Handler: rc, ReadHeaderTimeout: 5 * time.Second}
		go func() { _ = srv.Serve(ln) }()
		defer func() { _ = srv.Close() }()
	}

	client := &http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{MaxIdleConnsPerHost: cfg.Concurrency, MaxIdleConns: cfg.Concurrency},
	}
	api := &apiClient{base: cfg.APIURL, http: client}

	// 2. Provision a fresh tenant so runs never interfere with each other.
	run := randomHex(4)
	key, err := api.provision(ctx, run, cfg.ReceiverURL+"/hook")
	if err != nil {
		return nil, fmt.Errorf("provision: %w", err)
	}
	logf("provisioned project for run %s; sending %d events with %d senders", run, cfg.Events, cfg.Concurrency)

	// 3. Send.
	type sent struct {
		id      string
		start   time.Time
		latency time.Duration
	}
	var (
		mu          sync.Mutex
		results     = make([]sent, 0, cfg.Events)
		errorsN     atomic.Int64
		rateLimited atomic.Int64
		jobs        = make(chan int)
		wg          sync.WaitGroup
	)
	begin := time.Now()
	for w := 0; w < cfg.Concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				start := time.Now()
				id, throttled, err := api.sendEvent(ctx, key, fmt.Sprintf("load-%s-%d", run, i), i)
				rateLimited.Add(int64(throttled))
				if err != nil {
					errorsN.Add(1)
					continue
				}
				mu.Lock()
				results = append(results, sent{id: id, start: start, latency: time.Since(start)})
				mu.Unlock()
			}
		}()
	}
	for i := 0; i < cfg.Events; i++ {
		select {
		case jobs <- i:
		case <-ctx.Done():
		}
	}
	close(jobs)
	wg.Wait()
	ingestDone := time.Now()
	logf("API accepted %d events in %s", len(results), ingestDone.Sub(begin).Round(time.Millisecond))

	rep := &Report{
		Events: cfg.Events, Accepted: len(results),
		Errors: int(errorsN.Load()), RateLimited: int(rateLimited.Load()),
		IngestDuration: ingestDone.Sub(begin),
	}
	var ingest []time.Duration
	for _, r := range results {
		ingest = append(ingest, r.latency)
	}
	rep.Ingest = percentiles(ingest)
	if cfg.NoWait {
		logf("deliveries go to %s and are not measured here; watch them in Grafana", cfg.ReceiverURL)
		return rep, nil
	}

	// 4. Wait for deliveries.
	logf("waiting for deliveries")
	deadline := time.Now().Add(cfg.Timeout)
	for rc.count() < len(results) && time.Now().Before(deadline) && ctx.Err() == nil {
		time.Sleep(50 * time.Millisecond)
	}

	// 5. Measure.
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rep.DeliveryMeasured = true
	rep.Duplicates = rc.duplicates
	var e2e []time.Duration
	var last time.Time
	for _, r := range results {
		arrived, ok := rc.first[r.id]
		if !ok {
			rep.Missing++
			continue
		}
		rep.Delivered++
		e2e = append(e2e, arrived.Sub(r.start))
		if arrived.After(last) {
			last = arrived
		}
	}
	if !last.IsZero() {
		rep.TotalDuration = last.Sub(begin)
	}
	rep.EndToEnd = percentiles(e2e)
	return rep, nil
}

// percentiles uses the nearest-rank method.
func percentiles(d []time.Duration) Percentiles {
	if len(d) == 0 {
		return Percentiles{}
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	at := func(p float64) time.Duration {
		rank := int(p*float64(len(d)) + 0.999999) // ceil(p*n)
		if rank < 1 {
			rank = 1
		}
		if rank > len(d) {
			rank = len(d)
		}
		return d[rank-1]
	}
	return Percentiles{P50: at(0.50), P95: at(0.95), P99: at(0.99), Max: d[len(d)-1]}
}

// ---- API client ----

type apiClient struct {
	base string
	http *http.Client
}

// call sends one JSON request and decodes the response into out (if non-nil).
func (c *apiClient) call(ctx context.Context, method, path, token string, headers map[string]string, body, out any) (int, http.Header, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, resp.Header, err
	}
	if out != nil && resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, resp.Header, fmt.Errorf("decode %s %s: %w", method, path, err)
		}
	}
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusTooManyRequests {
		return resp.StatusCode, resp.Header, fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, truncate(raw))
	}
	return resp.StatusCode, resp.Header, nil
}

// provision creates an account, project, API key and endpoint, returning the key.
func (c *apiClient) provision(ctx context.Context, run, endpointURL string) (string, error) {
	var session struct{ Token string }
	creds := map[string]string{"email": "loadtest-" + run + "@example.com", "password": "loadtest-password-" + run}
	if _, _, err := c.call(ctx, http.MethodPost, "/v1/auth/signup", "", nil, creds, &session); err != nil {
		return "", err
	}
	var project struct{ ID string }
	if _, _, err := c.call(ctx, http.MethodPost, "/v1/projects", session.Token, nil, map[string]string{"name": "loadtest " + run}, &project); err != nil {
		return "", err
	}
	var key struct{ Key string }
	if _, _, err := c.call(ctx, http.MethodPost, "/v1/projects/"+project.ID+"/api-keys", session.Token, nil, map[string]string{"name": "loadtest"}, &key); err != nil {
		return "", err
	}
	endpoint := map[string]any{"url": endpointURL, "event_types": []string{"load.test"}}
	if _, _, err := c.call(ctx, http.MethodPost, "/v1/endpoints", key.Key, nil, endpoint, nil); err != nil {
		return "", fmt.Errorf("%w (is the API running with ALLOW_LOCAL_DESTINATIONS=true?)", err)
	}
	return key.Key, nil
}

// sendEvent posts one event. On 429 it waits for Retry-After and retries with
// the SAME Idempotency-Key, which is exactly what a well-behaved client does:
// even if an earlier try had in fact succeeded, no duplicate event is created.
func (c *apiClient) sendEvent(ctx context.Context, key, idempotencyKey string, i int) (id string, throttled int, err error) {
	body := map[string]any{"event_type": "load.test", "payload": map[string]any{"i": i}}
	for attempt := 0; attempt < 20; attempt++ {
		var ev struct{ ID string }
		status, header, err := c.call(ctx, http.MethodPost, "/v1/events", key, map[string]string{"Idempotency-Key": idempotencyKey}, body, &ev)
		if err != nil {
			return "", throttled, err
		}
		if status == http.StatusTooManyRequests {
			throttled++
			wait, _ := strconv.Atoi(header.Get("Retry-After"))
			if wait < 1 {
				wait = 1
			}
			select {
			case <-time.After(time.Duration(wait) * time.Second):
			case <-ctx.Done():
				return "", throttled, ctx.Err()
			}
			continue
		}
		return ev.ID, throttled, nil
	}
	return "", throttled, errors.New("still rate limited after 20 tries")
}

func truncate(b []byte) string {
	if len(b) > 200 {
		return string(b[:200]) + "..."
	}
	return string(b)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
