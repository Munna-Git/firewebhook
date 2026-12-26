package sender

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Munna-Git/firewebhook/internal/app"
)

func send(s *Sender, url string, timeout time.Duration, headers map[string]string) app.SendResult {
	return s.Send(context.Background(), app.SendRequest{URL: url, Body: []byte(`{"a":1}`), Headers: headers, Timeout: timeout})
}

func TestSendSuccessAndRequestShape(t *testing.T) {
	var gotBody, gotCT, gotUA, gotID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody, gotCT, gotUA, gotID = string(b), r.Header.Get("Content-Type"), r.Header.Get("User-Agent"), r.Header.Get("webhook-id")
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		_, _ = io.WriteString(w, "thanks")
	}))
	defer srv.Close()

	res := send(New(Options{AllowLocal: true}), srv.URL, 5*time.Second, map[string]string{"webhook-id": "evt_1"})
	if res.StatusCode != 200 || res.BodySnippet != "thanks" || res.Error != "" || res.Canceled {
		t.Fatalf("unexpected result %+v", res)
	}
	if gotBody != `{"a":1}` || gotCT != "application/json" || gotUA != "FireWebhook/1.0" || gotID != "evt_1" {
		t.Errorf("request shape: body=%q ct=%q ua=%q id=%q", gotBody, gotCT, gotUA, gotID)
	}
}

func TestSendDoesNotFollowRedirects(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { targetHits.Add(1) }))
	defer target.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirector.Close()

	res := send(New(Options{AllowLocal: true}), redirector.URL, 5*time.Second, nil)
	if res.StatusCode != http.StatusFound {
		t.Fatalf("want the 302 itself, got %+v", res)
	}
	if targetHits.Load() != 0 {
		t.Error("the redirect was followed")
	}
}

func TestSendTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read the body first: Go's server only notices a client that hung up
		// once the request body has been consumed.
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	start := time.Now()
	res := send(New(Options{AllowLocal: true}), srv.URL, 300*time.Millisecond, nil)
	if res.StatusCode != 0 || !strings.Contains(res.Error, "timed out") || res.Canceled {
		t.Fatalf("unexpected result %+v", res)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("did not give up promptly: %s", time.Since(start))
	}
}

func TestSendReportsCancellationSeparately(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	res := New(Options{AllowLocal: true}).Send(ctx, app.SendRequest{URL: srv.URL, Body: []byte("{}"), Timeout: 5 * time.Second})
	if !res.Canceled || res.Error != "" {
		t.Fatalf("a cancelled context must not look like a receiver failure: %+v", res)
	}
}

func TestSendBlocksPrivateAddressesAtConnectTime(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()

	strict := New(Options{AllowLocal: false})

	// The literal loopback IP.
	res := send(strict, srv.URL, 2*time.Second, nil)
	if res.StatusCode != 0 || !strings.Contains(res.Error, "not allowed") {
		t.Fatalf("loopback IP was not blocked: %+v", res)
	}

	// A hostname that resolves to loopback: the URL "looks" harmless, only the
	// resolved address gives it away. This is the DNS-rebinding case.
	res = send(strict, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1), 2*time.Second, nil)
	if res.StatusCode != 0 || !strings.Contains(res.Error, "not allowed") {
		t.Fatalf("hostname resolving to loopback was not blocked: %+v", res)
	}

	if hits.Load() != 0 {
		t.Errorf("the blocked destination received %d request(s)", hits.Load())
	}
}

func TestSendRetryAfterOnlyFor429And503(t *testing.T) {
	for _, tt := range []struct {
		status int
		want   time.Duration
	}{{429, 7 * time.Second}, {503, 7 * time.Second}, {500, 0}, {200, 0}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(tt.status)
		}))
		res := send(New(Options{AllowLocal: true}), srv.URL, 2*time.Second, nil)
		srv.Close()
		if res.StatusCode != tt.status || res.RetryAfter != tt.want {
			t.Errorf("status %d: got %+v, want RetryAfter %s", tt.status, res, tt.want)
		}
	}
}

func TestSendSnippetIsBoundedAndStorable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		_, _ = w.Write([]byte("ok\x00bad\xff"))
		_, _ = w.Write([]byte(strings.Repeat("x", 100<<10)))
	}))
	defer srv.Close()

	res := send(New(Options{AllowLocal: true}), srv.URL, 2*time.Second, nil)
	if len(res.BodySnippet) > maxSnippet+8 {
		t.Errorf("snippet is %d bytes", len(res.BodySnippet))
	}
	if strings.ContainsRune(res.BodySnippet, 0) {
		t.Error("snippet contains NUL, which PostgreSQL text rejects")
	}
	if !strings.HasPrefix(res.BodySnippet, "okbad") {
		t.Errorf("snippet was not cleaned up: %q", res.BodySnippet[:10])
	}
}

func TestSendConnectionRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close() // nothing listens any more

	res := send(New(Options{AllowLocal: true}), url, 2*time.Second, nil)
	if res.StatusCode != 0 || res.Error == "" || res.Canceled {
		t.Fatalf("unexpected result %+v", res)
	}
}
