package loadtest

import (
	"fmt"
	"io"
	"time"
)

// Print writes a human-readable summary.
func (r Report) Print(w io.Writer) {
	pf := printer(w)
	pf("\nEvents sent        %d (accepted %d, errors %d, rate-limited retries %d)\n", r.Events, r.Accepted, r.Errors, r.RateLimited)
	if r.DeliveryMeasured {
		pf("Delivered          %d (missing %d, duplicates %d)\n", r.Delivered, r.Missing, r.Duplicates)
	} else {
		pf("Delivered          not measured (remote receiver: see Grafana)\n")
	}
	pf("Ingest throughput  %.0f events/s\n", r.IngestRate())
	if r.DeliveryMeasured {
		pf("Delivery throughput %.0f events/s (end to end)\n", r.DeliveryRate())
	}
	pf("\n")
	pf("%-24s %10s %10s %10s %10s\n", "latency", "p50", "p95", "p99", "max")
	row := func(name string, p Percentiles) {
		pf("%-24s %10s %10s %10s %10s\n", name, ms(p.P50), ms(p.P95), ms(p.P99), ms(p.Max))
	}
	row("API (POST /v1/events)", r.Ingest)
	if r.DeliveryMeasured {
		row("end to end (delivered)", r.EndToEnd)
	}
}

// Markdown writes the summary as a Markdown table, ready for docs/benchmarks.md.
func (r Report) Markdown(w io.Writer) {
	pf := printer(w)
	pf("| Metric | Value |\n|---|---|\n")
	pf("| Events sent / accepted / delivered | %d / %d / %d |\n", r.Events, r.Accepted, r.Delivered)
	pf("| Missing / duplicates / errors | %d / %d / %d |\n", r.Missing, r.Duplicates, r.Errors)
	pf("| Ingest throughput | %.0f events/s |\n", r.IngestRate())
	pf("| End-to-end delivery throughput | %.0f events/s |\n", r.DeliveryRate())
	pf("| API latency p50 / p95 / p99 | %s / %s / %s |\n", ms(r.Ingest.P50), ms(r.Ingest.P95), ms(r.Ingest.P99))
	pf("| End-to-end latency p50 / p95 / p99 | %s / %s / %s |\n", ms(r.EndToEnd.P50), ms(r.EndToEnd.P95), ms(r.EndToEnd.P99))
}

// printer returns a Printf to w. Errors writing a report to the terminal are
// not actionable, so they are deliberately ignored in one place.
func printer(w io.Writer) func(format string, a ...any) {
	return func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
}

func ms(d time.Duration) string {
	if d == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
}
