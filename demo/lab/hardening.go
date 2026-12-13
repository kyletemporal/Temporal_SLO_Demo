package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"regexp"
	"time"
)

// Bounds on what an unauthenticated caller can make the controller hold.
// Audit L4/L5 (2026-12-13). The controller is loopback-only by default, but a
// page in the user's own browser is still a caller (see hostGuard), so these
// are about cost, not about who may call.
const (
	// Each /api/stream subscriber costs a full history marshal on connect
	// (600 snapshots) and a fan-out send every second. A couple of lab tabs is
	// the normal case; 16 leaves room for that many times over and still
	// bounds a reconnect loop.
	maxStreamSubscribers = 16
	// A real report is a few KB (counters, gauges, a latency map). 64 KiB is
	// an order of magnitude of headroom; the decoder used to read any size.
	maxReportBytes = 64 << 10
	// Distinct WorkerIDs a lane will track at once. Reports are keyed by a
	// caller-chosen ID, so before this a loop of unique IDs grew three maps
	// without bound for 30 s at a time. A lane runs one Worker, briefly two
	// during a restart; 32 also covers `--scale` experiments.
	maxWorkersPerLane = 32
	// Stale reports are dropped from the snapshot after 30 s (laneSnapshot);
	// admission evicts on the same rule so a restarted Worker is never
	// refused because its previous incarnation still holds a seat.
	workerEvictAfter = 30 * time.Second
)

var workerIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

// errMetricsUnavailable is all a viewer sees when Prometheus cannot be read.
// The raw error used to go into the public snapshot, and with it the
// internal Prometheus URL ("Get \"http://prometheus:9090/api/v1/query...\"").
// The UI only ever tested it for truthiness. The detail goes to the log.
const errMetricsUnavailable = "server metrics unavailable"

// logOnChange logs a background loop's failure once when it starts and once
// when it clears, not every tick. Keyed on the state, not the message: each
// Prometheus query puts its own URL in the error, so a message comparison
// still logged every second (measured in the isolated e2e: 6 lines in 3 s
// with Prometheus absent).
type logOnChange struct{ failing bool }

func (l *logOnChange) report(what string, err error) {
	switch {
	case err != nil && !l.failing:
		log.Printf("%s: %v (logged once until it recovers)", what, err)
	case err == nil && l.failing:
		log.Printf("%s: recovered", what)
	}
	l.failing = err != nil
}

// admitWorker decides whether a report from id may be stored, evicting
// expired entries first. Caller holds ls.mu.
func admitWorker(ls *laneState, id string, now time.Time) bool {
	if _, known := ls.reports[id]; known {
		return true
	}
	if len(ls.reports) < maxWorkersPerLane {
		return true
	}
	for old, at := range ls.seenAt {
		if now.Sub(at) > workerEvictAfter {
			delete(ls.reports, old)
			delete(ls.seenAt, old)
			delete(ls.history, old)
		}
	}
	return len(ls.reports) < maxWorkersPerLane
}

// securityHeaders sets the browser-side defences on every response. Audit
// L13: the UI builds DOM from server data, and nothing limited what a
// successful injection could load or where it could send data.
//
// script-src is the SHA-256 of the page's one inline <script>, computed from
// the embedded file at startup, so the policy cannot drift from the page and
// 'unsafe-inline' is not needed for scripts. style-src DOES keep
// 'unsafe-inline': the page sets style="" attributes through template
// strings (meters, chart legends), and CSP hashes cannot cover attributes.
// That is the lower-risk half — CSS cannot run code — and the attribute
// values are constants in the page, not server data.
func securityHeaders(csp string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// buildCSP hashes every inline <script> in index.html. It fails, rather than
// falling back to 'unsafe-inline', if the page has none: a policy that
// silently allowed all inline script would look like protection and not be.
func buildCSP(ui fs.FS) (string, error) {
	page, err := fs.ReadFile(ui, "index.html")
	if err != nil {
		return "", err
	}
	scripts := inlineScript.FindAllSubmatch(page, -1)
	if len(scripts) == 0 {
		return "", fmt.Errorf("index.html: no inline <script> to hash")
	}
	src := ""
	for _, m := range scripts {
		sum := sha256.Sum256(m[1])
		src += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return "default-src 'none'; script-src" + src +
		"; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'" +
		"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'", nil
}
