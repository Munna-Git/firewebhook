// Package testreceiver is a deliberately badly behaved webhook receiver. It is
// used by the chaos tests and by cmd/testreceiver for manual experiments: point
// an endpoint at one of its paths and watch how FireWebhook copes.
//
// Paths (any method, any prefix-free query):
//
//	/ok                      200
//	/status/{code}           always answers {code}
//	/flaky/{n}               fails with 500 for the first n requests of each
//	                         webhook-id, then answers 200
//	/slow/{ms}               waits ms milliseconds, then 200
//	/hang                    never answers (until the client gives up)
//	/retry-after/{secs}      429 with Retry-After: {secs}
//	/redirect                302 to /ok (must NOT be followed)
//
// When Secrets is set, every request's Standard Webhooks signature is checked
// and recorded (it does not change the response).
//
// Memory stays bounded when the receiver is public (the demo receiver in
// production): set Keep to remember only the latest requests, and the /flaky
// counters use short keys that expire after an hour.
package testreceiver

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Munna-Git/firewebhook/internal/security"
)

// Request is one webhook as the receiver saw it.
type Request struct {
	Path        string
	WebhookID   string
	Timestamp   string
	Signature   string
	Body        []byte
	SignatureOK bool // only meaningful when Secrets is set
	ReceivedAt  time.Time
}

// Receiver records every request it gets. It is safe for concurrent use.
type Receiver struct {
	// Secrets, if set, are used to verify signatures (whsec_... values).
	Secrets []string

	// Keep, if above 0, is how many of the most recent requests Requests
	// returns; older ones are forgotten. 0 keeps every request (tests).
	Keep int

	mu       sync.Mutex
	requests []Request
	seen     map[string]*seenCount // per path+webhook-id request count, for /flaky
}

type seenCount struct {
	n    int
	last time.Time
}

const (
	maxSeen  = 50_000    // /flaky counters kept before old ones are pruned
	seenTTL  = time.Hour // a counter unused this long is forgotten
	maxKeyIn = 200       // bytes of path and of webhook-id used in a counter key
)

// New creates a Receiver.
func New(secrets ...string) *Receiver {
	return &Receiver{Secrets: secrets, seen: make(map[string]*seenCount)}
}

// Last returns the most recent request, if any.
func (rc *Receiver) Last() (Request, bool) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if len(rc.requests) == 0 {
		return Request{}, false
	}
	return rc.requests[len(rc.requests)-1], true
}

// Requests returns a copy of everything received so far.
func (rc *Receiver) Requests() []Request {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return append([]Request(nil), rc.requests...)
}

// Count returns how many requests arrived on path.
func (rc *Receiver) Count(path string) int {
	n := 0
	for _, r := range rc.Requests() {
		if r.Path == path {
			n++
		}
	}
	return n
}

// SetSecrets replaces the secrets used for verification.
func (rc *Receiver) SetSecrets(secrets ...string) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.Secrets = secrets
}

func (rc *Receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	req := Request{
		Path:       r.URL.Path,
		WebhookID:  r.Header.Get(security.HeaderWebhookID),
		Timestamp:  r.Header.Get(security.HeaderWebhookTimestamp),
		Signature:  r.Header.Get(security.HeaderWebhookSignature),
		Body:       body,
		ReceivedAt: time.Now(),
	}

	rc.mu.Lock()
	if len(rc.Secrets) > 0 {
		req.SignatureOK = security.VerifyWebhook(rc.Secrets, req.WebhookID, req.Timestamp, req.Signature,
			body, 5*time.Minute, time.Now()) == nil
	}
	rc.requests = append(rc.requests, req)
	if rc.Keep > 0 && len(rc.requests) > rc.Keep {
		// Copy into a new slice so the forgotten requests can be freed.
		rc.requests = append([]Request(nil), rc.requests[len(rc.requests)-rc.Keep:]...)
	}
	seen := rc.count(truncate(r.URL.Path)+"|"+truncate(req.WebhookID), req.ReceivedAt)
	rc.mu.Unlock()

	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	arg := func() int {
		if len(parts) < 2 {
			return 0
		}
		n, _ := strconv.Atoi(parts[1])
		return n
	}

	switch parts[0] {
	case "ok":
		_, _ = io.WriteString(w, "ok")
	case "status":
		code := arg()
		if code < 100 || code > 999 {
			code = 500
		}
		w.WriteHeader(code)
		_, _ = io.WriteString(w, "status "+strconv.Itoa(code))
	case "flaky":
		if seen <= arg() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "flaky failure "+strconv.Itoa(seen))
			return
		}
		_, _ = io.WriteString(w, "ok after "+strconv.Itoa(seen-1)+" failures")
	case "slow":
		select {
		case <-time.After(time.Duration(arg()) * time.Millisecond):
			_, _ = io.WriteString(w, "slow ok")
		case <-r.Context().Done():
		}
	case "hang":
		<-r.Context().Done()
	case "retry-after":
		w.Header().Set("Retry-After", strconv.Itoa(arg()))
		w.WriteHeader(http.StatusTooManyRequests)
	case "redirect":
		http.Redirect(w, r, "/ok", http.StatusFound)
	default:
		http.NotFound(w, r)
	}
}

// count records one more request for key and returns the total. The caller
// holds rc.mu.
func (rc *Receiver) count(key string, now time.Time) int {
	c := rc.seen[key]
	if c == nil {
		if len(rc.seen) >= maxSeen {
			for k, old := range rc.seen {
				if now.Sub(old.last) > seenTTL {
					delete(rc.seen, k)
				}
			}
			if len(rc.seen) >= maxSeen { // all recent: start over rather than grow
				rc.seen = make(map[string]*seenCount)
			}
		}
		c = &seenCount{}
		rc.seen[key] = c
	}
	c.n++
	c.last = now
	return c.n
}

func truncate(s string) string {
	if len(s) > maxKeyIn {
		return s[:maxKeyIn]
	}
	return s
}
