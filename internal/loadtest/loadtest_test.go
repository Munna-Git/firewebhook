package loadtest

import (
	"testing"
	"time"
)

func TestPercentilesNearestRank(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i)*time.Millisecond)
	}
	p := percentiles(d)
	if p.P50 != 50*time.Millisecond || p.P95 != 95*time.Millisecond || p.P99 != 99*time.Millisecond || p.Max != 100*time.Millisecond {
		t.Errorf("percentiles = %+v", p)
	}
	if p := percentiles([]time.Duration{7 * time.Millisecond}); p.P50 != 7*time.Millisecond || p.P99 != 7*time.Millisecond {
		t.Errorf("single sample: %+v", p)
	}
	if p := percentiles(nil); p != (Percentiles{}) {
		t.Errorf("empty: %+v", p)
	}
}

func TestRates(t *testing.T) {
	r := Report{Accepted: 500, Delivered: 400, IngestDuration: 2 * time.Second, TotalDuration: 4 * time.Second}
	if r.IngestRate() != 250 || r.DeliveryRate() != 100 {
		t.Errorf("rates: %v %v", r.IngestRate(), r.DeliveryRate())
	}
	if (Report{}).IngestRate() != 0 {
		t.Error("zero duration must not divide by zero")
	}
}
