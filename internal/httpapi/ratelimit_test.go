package httpapi

import (
	"testing"
	"time"
)

func TestRateLimiterBurstThenRefill(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := newRateLimiter(2, 3) // 2 per second, burst of 3
	l.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		if ok, _ := l.allow("k"); !ok {
			t.Fatalf("request %d of the burst was refused", i+1)
		}
	}
	ok, wait := l.allow("k")
	if ok {
		t.Fatal("request beyond the burst was allowed")
	}
	if wait != 500*time.Millisecond {
		t.Errorf("wait = %s, want 500ms (one token at 2/s)", wait)
	}

	now = now.Add(500 * time.Millisecond) // one token back
	if ok, _ := l.allow("k"); !ok {
		t.Error("a token should have refilled")
	}
	if ok, _ := l.allow("k"); ok {
		t.Error("only one token should have refilled")
	}

	now = now.Add(time.Hour) // refill is capped at the burst
	allowed := 0
	for i := 0; i < 10; i++ {
		if ok, _ := l.allow("k"); ok {
			allowed++
		}
	}
	if allowed != 3 {
		t.Errorf("after a long idle period %d requests were allowed, want the burst of 3", allowed)
	}
}

func TestRateLimiterKeysAreIndependent(t *testing.T) {
	l := newRateLimiter(1, 1)
	if ok, _ := l.allow("a"); !ok {
		t.Fatal("a refused")
	}
	if ok, _ := l.allow("a"); ok {
		t.Error("a should be exhausted")
	}
	if ok, _ := l.allow("b"); !ok {
		t.Error("b must not be affected by a")
	}
}

func TestRateLimiterForgetsIdleKeys(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := newRateLimiter(1, 2)
	l.now = func() time.Time { return now }
	for i := 0; i < 50; i++ {
		l.allow(string(rune('a' + i)))
	}
	now = now.Add(10 * time.Minute)
	l.allow("fresh")
	if len(l.buckets) != 1 {
		t.Errorf("%d buckets kept after a long idle period, want 1", len(l.buckets))
	}
}
