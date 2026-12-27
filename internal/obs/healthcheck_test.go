package obs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLocalURL(t *testing.T) {
	tests := []struct{ addr, def, want string }{
		{":8080", "", "http://127.0.0.1:8080/readyz"},
		{"0.0.0.0:8080", "", "http://127.0.0.1:8080/readyz"},
		{"[::]:8080", "", "http://127.0.0.1:8080/readyz"},
		{"127.0.0.1:9000", "", "http://127.0.0.1:9000/readyz"},
		{"", ":9102", "http://127.0.0.1:9102/readyz"},
		{"10.0.0.5:8080", "", "http://10.0.0.5:8080/readyz"},
	}
	for _, tt := range tests {
		if got := LocalURL(tt.addr, tt.def, "/readyz"); got != tt.want {
			t.Errorf("LocalURL(%q, %q) = %q, want %q", tt.addr, tt.def, got, tt.want)
		}
	}
}

func TestHealthcheck(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer bad.Close()
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()

	if !Healthcheck(ok.URL, time.Second) {
		t.Error("a 200 should be healthy")
	}
	if Healthcheck(bad.URL, time.Second) {
		t.Error("a 503 should be unhealthy")
	}
	if Healthcheck(slow.URL, 200*time.Millisecond) {
		t.Error("a timeout should be unhealthy")
	}
	if Healthcheck(strings.Replace(ok.URL, "127.0.0.1", "127.0.0.1:1", 1)+"x", time.Second) {
		t.Error("an unreachable server should be unhealthy")
	}
}
