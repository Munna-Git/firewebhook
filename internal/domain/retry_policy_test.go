package domain

import (
	"testing"
	"time"
)

func TestRetryPolicyDelay(t *testing.T) {
	p := DefaultRetryPolicy()

	tests := []struct {
		name       string
		failed     int
		retryAfter time.Duration
		rnd        float64
		want       time.Duration
	}{
		{"first failure, no jitter offset", 1, 0, 0.5, 5 * time.Second},
		{"first failure, lowest jitter", 1, 0, 0, 4 * time.Second},
		{"first failure, highest jitter", 1, 0, 1, 6 * time.Second},
		{"second failure", 2, 0, 0.5, 30 * time.Second},
		{"fifth failure", 5, 0, 0.5, time.Hour},
		{"seventh failure uses the last entry", 7, 0, 0.5, 24 * time.Hour},
		{"beyond the schedule repeats the last delay", 12, 0, 0.5, 24 * time.Hour},
		{"zero failures is treated as the first", 0, 0, 0.5, 5 * time.Second},
		{"retry-after longer than backoff wins", 1, 90 * time.Second, 0.5, 90 * time.Second},
		{"retry-after shorter than backoff loses", 3, 10 * time.Second, 0.5, 2 * time.Minute},
		{"retry-after is capped", 1, 72 * time.Hour, 0.5, 24 * time.Hour},
		{"jitter cannot exceed the cap", 7, 0, 1, 24 * time.Hour},
		{"out-of-range rnd is clamped", 1, 0, 7, 6 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := p.Delay(tt.failed, tt.retryAfter, tt.rnd); got != tt.want {
				t.Errorf("Delay(%d, %s, %v) = %s, want %s", tt.failed, tt.retryAfter, tt.rnd, got, tt.want)
			}
		})
	}
}

func TestRetryPolicyEmptySchedule(t *testing.T) {
	if got := (RetryPolicy{}).Delay(3, 7*time.Second, 0.5); got != 7*time.Second {
		t.Errorf("empty schedule should fall back to retry-after, got %s", got)
	}
}

func TestDeliveryStatusValid(t *testing.T) {
	for _, s := range []DeliveryStatus{DeliveryPending, DeliveryInFlight, DeliverySucceeded, DeliveryDead} {
		if !s.Valid() {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range []DeliveryStatus{"", "done", "PENDING"} {
		if s.Valid() {
			t.Errorf("%q should be invalid", s)
		}
	}
}
