// Command testreceiver runs the chaos webhook receiver on your machine, for
// manual experiments with a local FireWebhook (ALLOW_LOCAL_DESTINATIONS=true).
//
//	go run ./cmd/testreceiver                       # listens on :9000
//	go run ./cmd/testreceiver -addr :9001 -secret whsec_...
//
// Then register endpoints such as http://localhost:9000/flaky/3 and send events.
// See internal/testreceiver for every path it understands.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/Munna-Git/firewebhook/internal/testreceiver"
)

// logged prints one line per request so you can watch deliveries arrive.
type logged struct{ rc *testreceiver.Receiver }

func (l logged) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.rc.ServeHTTP(w, r)
	last, ok := l.rc.Last()
	if !ok {
		return
	}
	sig := "not checked"
	if len(l.rc.Secrets) > 0 {
		sig = "INVALID"
		if last.SignatureOK {
			sig = "valid"
		}
	}
	log.Printf("%-18s webhook-id=%s signature=%s bytes=%d", last.Path, last.WebhookID, sig, len(last.Body))
}

func main() {
	addr := flag.String("addr", ":9000", "listen address")
	secret := flag.String("secret", "", "endpoint signing secret (whsec_...) to verify signatures with")
	flag.Parse()

	rc := testreceiver.New()
	rc.Keep = 1 // only the latest request is needed (for this log line): memory stays flat
	if *secret != "" {
		rc.SetSecrets(*secret)
	}
	srv := &http.Server{Addr: *addr, Handler: logged{rc}, ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 64 << 10}
	log.Printf("test receiver listening on %s (paths: /ok /status/{code} /flaky/{n} /slow/{ms} /hang /retry-after/{secs} /redirect)", *addr)
	log.Fatal(srv.ListenAndServe())
}
