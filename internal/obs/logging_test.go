package obs

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestNewLoggerJSONIncludesService(t *testing.T) {
	var buf bytes.Buffer
	logger, err := NewLogger(&buf, "info", "json", "api")
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("hello", "request_id", "req_1")

	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, buf.String())
	}
	if rec["service"] != "api" || rec["msg"] != "hello" || rec["request_id"] != "req_1" {
		t.Errorf("unexpected record: %v", rec)
	}
}

func TestNewLoggerRespectsLevel(t *testing.T) {
	var buf bytes.Buffer
	logger, _ := NewLogger(&buf, "warn", "json", "api")
	logger.Info("should be dropped")
	if buf.Len() != 0 {
		t.Errorf("info record leaked at warn level: %s", buf.String())
	}
}

func TestNewLoggerRejectsBadInput(t *testing.T) {
	if _, err := NewLogger(&bytes.Buffer{}, "loud", "json", "api"); err == nil {
		t.Error("expected error for bad level")
	}
	if _, err := NewLogger(&bytes.Buffer{}, "info", "xml", "api"); err == nil {
		t.Error("expected error for bad format")
	}
}
