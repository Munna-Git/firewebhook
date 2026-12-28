package testreceiver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func send(rc *Receiver, path, webhookID string) int {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, strings.NewReader("{}"))
	req.Header.Set("webhook-id", webhookID)
	rec := httptest.NewRecorder()
	rc.ServeHTTP(rec, req)
	return rec.Code
}

func TestFlakyFailsNTimesPerWebhook(t *testing.T) {
	rc := New()
	for i, want := range []int{500, 500, 200, 200} {
		if got := send(rc, "/flaky/2", "msg_a"); got != want {
			t.Fatalf("request %d: status %d, want %d", i+1, got, want)
		}
	}
	if got := send(rc, "/flaky/2", "msg_b"); got != 500 {
		t.Errorf("a new webhook-id starts over: status %d, want 500", got)
	}
}

func TestKeepBoundsHistory(t *testing.T) {
	rc := New()
	rc.Keep = 2
	for _, id := range []string{"a", "b", "c"} {
		send(rc, "/ok", id)
	}
	reqs := rc.Requests()
	if len(reqs) != 2 || reqs[0].WebhookID != "b" || reqs[1].WebhookID != "c" {
		t.Fatalf("kept %d requests %v, want the latest two (b, c)", len(reqs), reqs)
	}
	if last, ok := rc.Last(); !ok || last.WebhookID != "c" {
		t.Errorf("Last = %v, %v; want c", last.WebhookID, ok)
	}
}

func TestFlakyCountersStayBounded(t *testing.T) {
	rc := New()
	now := time.Now()
	for i := 0; i < maxSeen; i++ {
		rc.count(strings.Repeat("x", 3)+string(rune('a'+i%26))+time.Duration(i).String(), now.Add(-2*seenTTL))
	}
	rc.count("fresh", now)
	if len(rc.seen) != 1 {
		t.Errorf("after pruning: %d counters, want only the fresh one", len(rc.seen))
	}
	if k := truncate(strings.Repeat("y", 10_000)); len(k) != maxKeyIn {
		t.Errorf("key length %d, want %d", len(k), maxKeyIn)
	}
}
