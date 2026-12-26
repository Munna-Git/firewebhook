package app

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Munna-Git/firewebhook/internal/domain"
	"github.com/Munna-Git/firewebhook/internal/security"
)

// ---- fakes ----

type fakeQueue struct {
	completions []domain.Completion
	applied     bool
	err         error
}

func (q *fakeQueue) Claim(context.Context, string, time.Duration, int) ([]domain.ClaimedDelivery, error) {
	return nil, nil
}
func (q *fakeQueue) ReapExpired(context.Context) (ReapResult, error) { return ReapResult{}, nil }
func (q *fakeQueue) Complete(_ context.Context, c domain.Completion) (bool, error) {
	q.completions = append(q.completions, c)
	return q.applied, q.err
}

type fakeSecrets struct {
	secrets []domain.EndpointSecret
	err     error
}

func (f fakeSecrets) ActiveSecrets(context.Context, string) ([]domain.EndpointSecret, error) {
	return f.secrets, f.err
}

type fakeSender struct {
	res   SendResult
	calls []SendRequest
}

func (f *fakeSender) Send(_ context.Context, r SendRequest) SendResult {
	f.calls = append(f.calls, r)
	return f.res
}

// ---- harness ----

type harness struct {
	p       *Processor
	queue   *fakeQueue
	sender  *fakeSender
	secrets []string // plaintext "whsec_..." secrets, newest first
}

func newHarness(t *testing.T, nSecrets int) *harness {
	t.Helper()
	box, err := security.NewSecretBox([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{queue: &fakeQueue{applied: true}, sender: &fakeSender{res: SendResult{StatusCode: 200, Duration: 12 * time.Millisecond}}}

	var stored []domain.EndpointSecret
	for i := 0; i < nSecrets; i++ {
		plain := security.NewSigningSecret()
		ct, _ := box.Seal([]byte(plain), []byte("ep_1"))
		stored = append(stored, domain.EndpointSecret{ID: "sec_" + strconv.Itoa(i), EndpointID: "ep_1", Ciphertext: ct})
		h.secrets = append(h.secrets, plain)
	}

	h.p = NewProcessor("worker_a", h.queue, fakeSecrets{secrets: stored}, box, h.sender, domain.DefaultRetryPolicy())
	h.p.now = func() time.Time { return time.Unix(1_800_000_000, 0) }
	h.p.rand = func() float64 { return 0.5 } // jitter factor exactly 1
	return h
}

func claimed(attempt, maxAttempts int) domain.ClaimedDelivery {
	return domain.ClaimedDelivery{
		DeliveryID: "dlv_1", EventID: "evt_1", EndpointID: "ep_1", ProjectID: "prj_1",
		AttemptCount: attempt, EventType: "order.completed",
		Payload:        json.RawMessage(`{"order_id":"ord_1"}`),
		EventCreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		EndpointURL:    "https://hooks.example.com/x",
		EndpointStatus: domain.EndpointActive,
		Settings:       domain.ProjectSettings{MaxAttempts: maxAttempts, TimeoutSeconds: 7, RetentionDays: 30},
	}
}

func (h *harness) only(t *testing.T) domain.Completion {
	t.Helper()
	if len(h.queue.completions) != 1 {
		t.Fatalf("want exactly one completion, got %d", len(h.queue.completions))
	}
	return h.queue.completions[0]
}

// ---- tests ----

func TestProcessSuccess(t *testing.T) {
	h := newHarness(t, 1)
	out, err := h.p.Process(context.Background(), claimed(1, 8))
	if err != nil {
		t.Fatal(err)
	}
	c := h.only(t)

	if c.Status != domain.DeliverySucceeded || c.LastError != nil || c.RetryDelay != 0 {
		t.Errorf("completion = %+v", c)
	}
	if c.WorkerID != "worker_a" || c.AttemptCount != 1 || c.DeliveryID != "dlv_1" || c.EndpointID != "ep_1" {
		t.Errorf("claim identity wrong: %+v", c)
	}
	a := c.Attempt
	if a == nil || a.Number != 1 || a.DurationMS != 12 || a.ResponseStatus == nil || *a.ResponseStatus != 200 || a.Error != nil {
		t.Errorf("attempt = %+v", a)
	}
	if !out.Applied || out.Status != domain.DeliverySucceeded || out.HTTPStatus != 200 {
		t.Errorf("outcome = %+v", out)
	}

	// What the receiver is sent.
	req := h.sender.calls[0]
	if req.URL != "https://hooks.example.com/x" || req.Timeout != 7*time.Second {
		t.Errorf("request = %+v", req)
	}
	var env struct {
		ID, Type  string
		CreatedAt time.Time `json:"created_at"`
		Data      map[string]string
	}
	if err := json.Unmarshal(req.Body, &env); err != nil {
		t.Fatal(err)
	}
	if env.ID != "evt_1" || env.Type != "order.completed" || env.Data["order_id"] != "ord_1" || env.CreatedAt.Year() != 2026 {
		t.Errorf("envelope = %+v (%s)", env, req.Body)
	}
	if req.Headers[security.HeaderWebhookID] != "evt_1" || req.Headers[security.HeaderWebhookTimestamp] != "1800000000" {
		t.Errorf("headers = %v", req.Headers)
	}
	// ...and the signature is one a real receiver accepts.
	err = security.VerifyWebhook(h.secrets, "evt_1", req.Headers[security.HeaderWebhookTimestamp],
		req.Headers[security.HeaderWebhookSignature], req.Body, 5*time.Minute, time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Errorf("receiver cannot verify our signature: %v", err)
	}
}

func TestProcessRetriesFailuresWithBackoff(t *testing.T) {
	for _, tt := range []struct {
		name    string
		res     SendResult
		attempt int
		want    time.Duration
		wantErr string
	}{
		{"500 on first attempt", SendResult{StatusCode: 500}, 1, 5 * time.Second, "HTTP 500"},
		{"500 on third attempt", SendResult{StatusCode: 500}, 3, 2 * time.Minute, "HTTP 500"},
		{"redirect is a failure", SendResult{StatusCode: 302}, 1, 5 * time.Second, "HTTP 302"},
		{"client error is retried too", SendResult{StatusCode: 404}, 1, 5 * time.Second, "HTTP 404"},
		{"429 asks for longer than backoff", SendResult{StatusCode: 429, RetryAfter: 90 * time.Second}, 1, 90 * time.Second, "HTTP 429"},
		{"503 asks for less than backoff", SendResult{StatusCode: 503, RetryAfter: time.Second}, 2, 30 * time.Second, "HTTP 503"},
		{"timeout", SendResult{Error: "request timed out after 10s"}, 1, 5 * time.Second, "request timed out after 10s"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, 1)
			h.sender.res = tt.res
			out, err := h.p.Process(context.Background(), claimed(tt.attempt, 8))
			if err != nil {
				t.Fatal(err)
			}
			c := h.only(t)
			if c.Status != domain.DeliveryPending || c.RetryDelay != tt.want {
				t.Errorf("status=%s delay=%s, want pending and %s", c.Status, c.RetryDelay, tt.want)
			}
			if c.LastError == nil || *c.LastError != tt.wantErr {
				t.Errorf("last error = %v, want %q", c.LastError, tt.wantErr)
			}
			if out.Status != domain.DeliveryPending {
				t.Errorf("outcome = %+v", out)
			}
		})
	}
}

func TestProcessDeadLettersAfterTheLastAttempt(t *testing.T) {
	h := newHarness(t, 1)
	h.sender.res = SendResult{StatusCode: 503}
	if _, err := h.p.Process(context.Background(), claimed(3, 3)); err != nil {
		t.Fatal(err)
	}
	c := h.only(t)
	if c.Status != domain.DeliveryDead || c.RetryDelay != 0 || c.LastError == nil || *c.LastError != "HTTP 503" {
		t.Errorf("completion = %+v", c)
	}

	// One attempt short of the limit still retries.
	h = newHarness(t, 1)
	h.sender.res = SendResult{StatusCode: 503}
	_, _ = h.p.Process(context.Background(), claimed(2, 3))
	if h.only(t).Status != domain.DeliveryPending {
		t.Error("attempt 2 of 3 should be retried")
	}
}

func TestProcessRecordsTransportErrorsWithoutAStatus(t *testing.T) {
	h := newHarness(t, 1)
	h.sender.res = SendResult{Error: "destination address is not allowed", Duration: 3 * time.Millisecond}
	_, _ = h.p.Process(context.Background(), claimed(1, 8))
	a := h.only(t).Attempt
	if a.ResponseStatus != nil || a.Error == nil || *a.Error != "destination address is not allowed" {
		t.Errorf("attempt = %+v", a)
	}
}

func TestProcessKeepsResponseSnippet(t *testing.T) {
	h := newHarness(t, 1)
	h.sender.res = SendResult{StatusCode: 500, BodySnippet: `{"error":"database down"}`}
	_, _ = h.p.Process(context.Background(), claimed(1, 8))
	if a := h.only(t).Attempt; a.ResponseBodySnippet == nil || *a.ResponseBodySnippet != `{"error":"database down"}` {
		t.Errorf("attempt = %+v", a)
	}
}

func TestProcessSkipsDeletedAndDisabledEndpoints(t *testing.T) {
	for name, mutate := range map[string]func(*domain.ClaimedDelivery){
		"endpoint deleted":  func(d *domain.ClaimedDelivery) { d.EndpointDeleted = true },
		"endpoint disabled": func(d *domain.ClaimedDelivery) { d.EndpointStatus = domain.EndpointDisabled },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, 1)
			d := claimed(1, 8)
			mutate(&d)
			out, err := h.p.Process(context.Background(), d)
			if err != nil {
				t.Fatal(err)
			}
			c := h.only(t)
			if c.Status != domain.DeliveryDead || c.Attempt != nil || c.LastError == nil || *c.LastError != name {
				t.Errorf("completion = %+v", c)
			}
			if len(h.sender.calls) != 0 {
				t.Error("a request was sent to an endpoint that must not receive it")
			}
			if out.Status != domain.DeliveryDead {
				t.Errorf("outcome = %+v", out)
			}
		})
	}
}

func TestProcessSignsWithEveryActiveSecretDuringRotation(t *testing.T) {
	h := newHarness(t, 2)
	_, _ = h.p.Process(context.Background(), claimed(1, 8))
	req := h.sender.calls[0]

	header := req.Headers[security.HeaderWebhookSignature]
	if n := len(strings.Fields(header)); n != 2 {
		t.Fatalf("want 2 signatures, got %d in %q", n, header)
	}
	now := time.Unix(1_800_000_000, 0)
	for i, secret := range h.secrets {
		err := security.VerifyWebhook([]string{secret}, "evt_1", req.Headers[security.HeaderWebhookTimestamp], header, req.Body, time.Minute, now)
		if err != nil {
			t.Errorf("secret %d does not verify: %v", i, err)
		}
	}
}

func TestProcessCannotSignRecordsAFailedAttempt(t *testing.T) {
	t.Run("no secrets", func(t *testing.T) {
		h := newHarness(t, 0)
		_, err := h.p.Process(context.Background(), claimed(1, 8))
		c := h.only(t)
		if err != nil || len(h.sender.calls) != 0 || c.Attempt == nil || c.Attempt.Error == nil ||
			!strings.Contains(*c.Attempt.Error, "no active signing secret") || c.Status != domain.DeliveryPending {
			t.Errorf("err=%v calls=%d completion=%+v", err, len(h.sender.calls), c)
		}
	})
	t.Run("ciphertext belongs to another endpoint", func(t *testing.T) {
		h := newHarness(t, 1)
		d := claimed(1, 8)
		d.EndpointID = "ep_other" // secrets were sealed for ep_1
		h.p.secrets = fakeSecrets{secrets: []domain.EndpointSecret{{Ciphertext: mustSeal(t, "ep_1")}}}
		_, _ = h.p.Process(context.Background(), d)
		c := h.only(t)
		if len(h.sender.calls) != 0 || c.Attempt == nil || !strings.Contains(*c.Attempt.Error, "could not be decrypted") {
			t.Errorf("completion = %+v", c)
		}
	})
}

func mustSeal(t *testing.T, aad string) []byte {
	t.Helper()
	box, _ := security.NewSecretBox([]byte("0123456789abcdef0123456789abcdef"))
	ct, err := box.Seal([]byte(security.NewSigningSecret()), []byte(aad))
	if err != nil {
		t.Fatal(err)
	}
	return ct
}

func TestProcessAbandonsWhenCancelled(t *testing.T) {
	t.Run("sender reports cancellation", func(t *testing.T) {
		h := newHarness(t, 1)
		h.sender.res = SendResult{Canceled: true}
		out, err := h.p.Process(context.Background(), claimed(1, 8))
		if err == nil || out != nil || len(h.queue.completions) != 0 {
			t.Errorf("out=%v err=%v completions=%d: a cancelled attempt must not be recorded", out, err, len(h.queue.completions))
		}
	})
	t.Run("context ended during the request", func(t *testing.T) {
		h := newHarness(t, 1)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		h.sender.res = SendResult{StatusCode: 500}
		if _, err := h.p.Process(ctx, claimed(1, 8)); err == nil || len(h.queue.completions) != 0 {
			t.Errorf("err=%v completions=%d", err, len(h.queue.completions))
		}
	})
}

func TestProcessInfrastructureErrors(t *testing.T) {
	t.Run("secrets cannot be loaded", func(t *testing.T) {
		h := newHarness(t, 1)
		h.p.secrets = fakeSecrets{err: errors.New("db down")}
		if _, err := h.p.Process(context.Background(), claimed(1, 8)); err == nil || len(h.sender.calls) != 0 || len(h.queue.completions) != 0 {
			t.Errorf("err=%v calls=%d completions=%d", err, len(h.sender.calls), len(h.queue.completions))
		}
	})
	t.Run("result cannot be saved", func(t *testing.T) {
		h := newHarness(t, 1)
		h.queue.err = errors.New("db down")
		if _, err := h.p.Process(context.Background(), claimed(1, 8)); err == nil {
			t.Error("a failed save must be reported")
		}
	})
}

func TestProcessReportsLostLease(t *testing.T) {
	h := newHarness(t, 1)
	h.queue.applied = false
	out, err := h.p.Process(context.Background(), claimed(1, 8))
	if err != nil || out.Applied {
		t.Errorf("out=%+v err=%v: the outcome must say the delivery was not updated", out, err)
	}
}

func TestProcessTruncatesLongErrors(t *testing.T) {
	h := newHarness(t, 1)
	h.sender.res = SendResult{Error: strings.Repeat("e", 5000)}
	_, _ = h.p.Process(context.Background(), claimed(1, 8))
	if c := h.only(t); len(*c.LastError) > maxErrorText+3 || len(*c.Attempt.Error) > maxErrorText+3 {
		t.Errorf("error text not truncated: %d / %d bytes", len(*c.LastError), len(*c.Attempt.Error))
	}
}
