package domain

import (
	"regexp"
	"testing"
	"time"
)

func TestNewIDFormat(t *testing.T) {
	re := regexp.MustCompile(`^evt_[0-9A-HJKMNP-TV-Z]{26}$`)
	for i := 0; i < 100; i++ {
		if id := NewID(PrefixEvent); !re.MatchString(id) {
			t.Fatalf("bad id %q", id)
		}
	}
}

func TestNewIDUnique(t *testing.T) {
	seen := make(map[string]bool, 20000)
	for i := 0; i < 20000; i++ {
		id := NewID(PrefixDelivery)
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestNewIDSortsByTime(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	prev := ""
	for i := 0; i < 50; i++ {
		id := newID("x", base.Add(time.Duration(i)*time.Millisecond))
		if id <= prev {
			t.Fatalf("id %q does not sort after %q", id, prev)
		}
		prev = id
	}
}

// IDs created in the same millisecond, or after the clock moves backwards,
// must still sort in creation order. This used to be flaky.
func TestNewIDIsMonotonicWithinAMillisecond(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	prev := ""
	for i := 0; i < 20000; i++ {
		at := now
		if i%7 == 0 {
			at = now.Add(-time.Second) // clock stepping backwards
		}
		id := newID("x", at)
		if id <= prev {
			t.Fatalf("id %d (%q) does not sort after %q", i, id, prev)
		}
		prev = id
	}
}

func TestIncrementCarries(t *testing.T) {
	b := []byte{0, 0xFF, 0xFF}
	if increment(b) || b[0] != 1 || b[1] != 0 || b[2] != 0 {
		t.Errorf("carry failed: %v", b)
	}
	if !increment([]byte{0xFF, 0xFF}) {
		t.Error("overflow not reported")
	}
}
