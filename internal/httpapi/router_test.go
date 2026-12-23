package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func newTestRouter(ready ReadinessFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewRouter(Deps{Logger: logger, Ready: ready})
}

func get(r http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestHealthz(t *testing.T) {
	r := newTestRouter(func(context.Context) error { return nil })
	w := get(r, "/healthz")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok"`) {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestReadyzOK(t *testing.T) {
	r := newTestRouter(func(context.Context) error { return nil })
	if w := get(r, "/readyz"); w.Code != http.StatusOK {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestReadyzFailureUsesErrorSchema(t *testing.T) {
	r := newTestRouter(func(context.Context) error { return errors.New("db down") })
	w := get(r, "/readyz")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("got status %d", w.Code)
	}

	var body errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "not_ready" || body.Error.RequestID == "" {
		t.Errorf("unexpected error body: %+v", body)
	}
	if body.Error.RequestID != w.Header().Get("X-Request-ID") {
		t.Errorf("body request_id %q does not match header %q", body.Error.RequestID, w.Header().Get("X-Request-ID"))
	}
}

func TestPanicBecomesJSON500(t *testing.T) {
	r := newTestRouter(func(context.Context) error { return nil })
	r.GET("/boom", func(*gin.Context) { panic("boom") })

	w := get(r, "/boom")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("got status %d", w.Code)
	}
	var body errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error.Code != "internal_error" {
		t.Errorf("unexpected body %s (err %v)", w.Body.String(), err)
	}
}
