// Command loadtest measures a running FireWebhook end to end.
//
// Start the API and a worker first (with ALLOW_LOCAL_DESTINATIONS=true and,
// for throughput numbers, RATE_LIMIT_RPS=0), then:
//
//	go run ./cmd/loadtest -events 2000 -concurrency 50
//	go run ./cmd/loadtest -markdown        # also print a Markdown table
//
// Against a live deployment, send deliveries to its demo receiver and watch
// them in Grafana (docs/deployment.md, "Load test the live site"):
//
//	go run ./cmd/loadtest -api https://<site> -receiver-url https://<site>/receiver/ok -no-wait
//
// It creates a fresh account and project for every run.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"time"

	"github.com/Munna-Git/firewebhook/internal/loadtest"
)

func main() {
	cfg := loadtest.Config{Log: os.Stderr}
	flag.StringVar(&cfg.APIURL, "api", "http://localhost:8080", "FireWebhook API base URL")
	flag.IntVar(&cfg.Events, "events", 1000, "number of events to send")
	flag.IntVar(&cfg.Concurrency, "concurrency", 20, "parallel senders")
	flag.StringVar(&cfg.Listen, "listen", ":9300", "address for the built-in receiver")
	flag.StringVar(&cfg.ReceiverURL, "receiver-url", "http://localhost:9300", "URL at which the worker reaches the receiver")
	flag.DurationVar(&cfg.Timeout, "timeout", 2*time.Minute, "how long to wait for deliveries")
	flag.BoolVar(&cfg.NoWait, "no-wait", false, "do not run a local receiver or wait for deliveries (for a remote -receiver-url)")
	markdown := flag.Bool("markdown", false, "also print the results as a Markdown table")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	rep, err := loadtest.Run(ctx, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		os.Exit(1)
	}
	fmt.Printf("loadtest: %d events, %d senders, %d CPUs (%s/%s)\n", cfg.Events, cfg.Concurrency, runtime.NumCPU(), runtime.GOOS, runtime.GOARCH)
	rep.Print(os.Stdout)
	if *markdown {
		fmt.Println()
		rep.Markdown(os.Stdout)
	}
	if rep.Missing > 0 || rep.Errors > 0 {
		os.Exit(2)
	}
}
