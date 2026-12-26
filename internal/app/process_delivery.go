package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"github.com/Munna-Git/firewebhook/internal/domain"
	"github.com/Munna-Git/firewebhook/internal/security"
)

// maxErrorText caps the error text stored on a delivery.
const maxErrorText = 500

// Processor sends one claimed delivery and records what happened. It holds the
// rules the whole system's reliability rests on:
//
//   - 2xx means delivered; anything else (including a redirect, a timeout or a
//     blocked address) is a failure;
//   - a failure is retried after the policy's delay until the project's
//     attempt limit is reached, then the delivery is dead;
//   - a Retry-After from the receiver lengthens the wait, never shortens it;
//   - a delivery to a deleted or disabled endpoint is not sent at all.
type Processor struct {
	queue   DeliveryQueue
	secrets SecretSource
	box     SecretSealer
	sender  Sender
	policy  domain.RetryPolicy
	workID  string

	// Injected so tests control time and randomness.
	now  func() time.Time
	rand func() float64
}

// NewProcessor creates a Processor that completes deliveries as workerID.
func NewProcessor(workerID string, queue DeliveryQueue, secrets SecretSource, box SecretSealer, sender Sender, policy domain.RetryPolicy) *Processor {
	return &Processor{
		queue: queue, secrets: secrets, box: box, sender: sender, policy: policy, workID: workerID,
		now: time.Now, rand: rand.Float64, //nolint:gosec // jitter does not need a secure RNG
	}
}

// Outcome describes what Process did, for logging and metrics.
type Outcome struct {
	DeliveryID string
	Status     domain.DeliveryStatus // the status the delivery moved to
	Attempt    int
	HTTPStatus int // 0 if no response arrived
	Duration   time.Duration
	// Attempted is true when an attempt was recorded (a request was made, or
	// could not be made for a reason that counts as a failed attempt).
	Attempted bool
	// Applied is false if the worker had lost its lease by the time the
	// attempt finished (the result was recorded but the delivery was not changed).
	Applied bool
}

// envelope is the JSON body every receiver gets.
type envelope struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	CreatedAt time.Time       `json:"created_at"`
	Data      json.RawMessage `json:"data"`
}

// Process handles one claimed delivery. It returns an error only when the
// result could not be saved or the work was abandoned because ctx ended; in
// both cases the delivery stays in flight and the reaper returns it to the
// queue when its lease expires (so it is retried, never lost).
func (p *Processor) Process(ctx context.Context, d domain.ClaimedDelivery) (*Outcome, error) {
	switch {
	case d.EndpointDeleted:
		return p.skip(ctx, d, "endpoint deleted")
	case d.EndpointStatus != domain.EndpointActive:
		return p.skip(ctx, d, "endpoint disabled")
	}

	startedAt := p.now()
	var res SendResult

	keys, problem, err := p.signingKeys(ctx, d.EndpointID)
	switch {
	case err != nil:
		return nil, fmt.Errorf("load signing secrets: %w", err)
	case problem != "":
		res = SendResult{Error: problem} // not the receiver's fault, but still a failed attempt
	default:
		body, err := json.Marshal(envelope{ID: d.EventID, Type: d.EventType, CreatedAt: d.EventCreatedAt.UTC(), Data: d.Payload})
		if err != nil {
			return nil, fmt.Errorf("encode webhook body: %w", err)
		}
		ts := startedAt.Unix()
		res = p.sender.Send(ctx, SendRequest{
			URL: d.EndpointURL,
			Headers: map[string]string{
				security.HeaderWebhookID:        d.EventID,
				security.HeaderWebhookTimestamp: strconv.FormatInt(ts, 10),
				security.HeaderWebhookSignature: security.SignatureHeader(keys, d.EventID, ts, body),
			},
			Body:    body,
			Timeout: time.Duration(d.Settings.TimeoutSeconds) * time.Second,
		})
	}

	// Shutdown interrupted the request: no verdict about the receiver. Leave
	// the lease to expire so the reaper requeues it.
	if res.Canceled || ctx.Err() != nil {
		return nil, fmt.Errorf("delivery %s abandoned: %w", d.DeliveryID, context.Canceled)
	}

	c := domain.Completion{
		DeliveryID: d.DeliveryID, EndpointID: d.EndpointID,
		WorkerID: p.workID, AttemptCount: d.AttemptCount,
		Attempt: p.attemptRecord(d, startedAt, res),
	}

	if res.Error == "" && res.StatusCode >= 200 && res.StatusCode < 300 {
		c.Status = domain.DeliverySucceeded
	} else {
		lastErr := res.Error
		if lastErr == "" {
			lastErr = fmt.Sprintf("HTTP %d", res.StatusCode)
		}
		c.LastError = ptr(truncate(lastErr))

		if d.AttemptCount >= d.Settings.MaxAttempts {
			c.Status = domain.DeliveryDead
		} else {
			c.Status = domain.DeliveryPending
			c.RetryDelay = p.policy.Delay(d.AttemptCount, res.RetryAfter, p.rand())
		}
	}

	applied, err := p.complete(ctx, c)
	if err != nil {
		return nil, err
	}
	return &Outcome{
		DeliveryID: d.DeliveryID, Status: c.Status, Attempt: d.AttemptCount,
		HTTPStatus: res.StatusCode, Duration: res.Duration, Applied: applied, Attempted: true,
	}, nil
}

// skip finishes a delivery without sending anything.
func (p *Processor) skip(ctx context.Context, d domain.ClaimedDelivery, reason string) (*Outcome, error) {
	applied, err := p.complete(ctx, domain.Completion{
		DeliveryID: d.DeliveryID, EndpointID: d.EndpointID,
		WorkerID: p.workID, AttemptCount: d.AttemptCount,
		Status: domain.DeliveryDead, LastError: &reason,
	})
	if err != nil {
		return nil, err
	}
	return &Outcome{DeliveryID: d.DeliveryID, Status: domain.DeliveryDead, Attempt: d.AttemptCount, Applied: applied}, nil
}

// complete saves the result. It deliberately ignores cancellation of ctx: a
// result that was obtained must not be thrown away because shutdown started
// while the request was finishing.
func (p *Processor) complete(ctx context.Context, c domain.Completion) (bool, error) {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	applied, err := p.queue.Complete(saveCtx, c)
	if err != nil {
		return false, fmt.Errorf("save result of delivery %s: %w", c.DeliveryID, err)
	}
	return applied, nil
}

// signingKeys decrypts the endpoint's active secrets. A problem string (rather
// than an error) means "this attempt cannot be signed": it is recorded as a
// failed attempt. An error means infrastructure trouble, so nothing is recorded.
func (p *Processor) signingKeys(ctx context.Context, endpointID string) (keys [][]byte, problem string, err error) {
	stored, err := p.secrets.ActiveSecrets(ctx, endpointID)
	if err != nil {
		return nil, "", err
	}
	if len(stored) == 0 {
		return nil, "endpoint has no active signing secret", nil
	}
	for _, s := range stored {
		plain, err := p.box.Open(s.Ciphertext, []byte(endpointID))
		if err != nil {
			return nil, "signing secret could not be decrypted", nil
		}
		key, err := security.SigningKey(string(plain))
		if err != nil {
			return nil, "signing secret is malformed", nil
		}
		keys = append(keys, key)
	}
	return keys, "", nil
}

func (p *Processor) attemptRecord(d domain.ClaimedDelivery, startedAt time.Time, res SendResult) *domain.Attempt {
	a := &domain.Attempt{
		ID:         domain.NewID(domain.PrefixAttempt),
		DeliveryID: d.DeliveryID,
		Number:     d.AttemptCount,
		StartedAt:  startedAt.UTC(),
		DurationMS: int(res.Duration / time.Millisecond),
	}
	if res.StatusCode > 0 {
		a.ResponseStatus = ptr(res.StatusCode)
	}
	if res.BodySnippet != "" {
		a.ResponseBodySnippet = ptr(res.BodySnippet)
	}
	if res.Error != "" {
		a.Error = ptr(truncate(res.Error))
	}
	return a
}

func ptr[T any](v T) *T { return &v }

func truncate(s string) string {
	if len(s) <= maxErrorText {
		return s
	}
	return strings.ToValidUTF8(s[:maxErrorText], "") + "..."
}
