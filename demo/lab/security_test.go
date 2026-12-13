package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The controller authenticates nobody, so its input bounds and its Host check
// are what stand between a browser tab and 2000 Workflow starts.

func TestHostGuard(t *testing.T) {
	t.Setenv("LAB_ALLOWED_HOSTS", "lab.internal")
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := hostGuard(allowedHosts(), ok)

	cases := []struct {
		host string
		want int
	}{
		{"localhost:8095", 200},
		{"127.0.0.1:8095", 200},
		{"[::1]:8095", 200},
		{"lab-controller:8095", 200}, // how the Workers reach it
		{"LOCALHOST:8095", 200},
		{"lab.internal", 200}, // LAB_ALLOWED_HOSTS
		// DNS rebinding: the browser thinks this is same-origin, the Host
		// header still names the attacker's domain.
		{"evil.example:8095", http.StatusMisdirectedRequest},
		{"evil.example", http.StatusMisdirectedRequest},
		{"", http.StatusMisdirectedRequest},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/burst", nil)
		req.Host = tc.host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("Host %q: status %d, want %d", tc.host, rec.Code, tc.want)
		}
	}
}

func TestDownstreamRejectsOutOfRangeMs(t *testing.T) {
	c := &controller{lanes: map[string]*laneState{"go": {ds: newLimiter(1)}}}
	for _, q := range []string{"ms=2147483647", "ms=60001", "ms=-1", "ms=abc", ""} {
		rec := httptest.NewRecorder()
		c.handleDownstream(rec, httptest.NewRequest(http.MethodGet, "/downstream?lane=go&"+q, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%q: status %d, want 400", q, rec.Code)
		}
	}
	// A rejected request must not have taken the only slot.
	if _, inflight, _ := c.lanes["go"].ds.stats(); inflight != 0 {
		t.Fatalf("rejected requests left %d slots held", inflight)
	}
	rec := httptest.NewRecorder()
	c.handleDownstream(rec, httptest.NewRequest(http.MethodGet, "/downstream?lane=go&ms=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("ms=1: status %d, want 200", rec.Code)
	}
}

// A waiter whose request is cancelled must leave the queue, not sit parked
// until a slot frees. Before the channel-based limiter, Cond.Wait could not be
// abandoned, so "waiting" stayed up and the goroutine stayed alive.
func TestLimiterAcquireHonoursCancellation(t *testing.T) {
	l := newLimiter(1)
	if err := l.acquire(context.Background()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- l.acquire(ctx) }()

	waitFor(t, func() bool { _, _, w := l.stats(); return w == 1 })
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled acquire reported success")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled acquire did not return")
	}
	if limit, inflight, waiting := l.stats(); inflight != 1 || waiting != 0 || limit != 1 {
		t.Fatalf("after cancel: limit=%d inflight=%d waiting=%d, want 1/1/0", limit, inflight, waiting)
	}
	l.release()
}

func TestLimiterAdmitsUpToLimitAndWakesOnRelease(t *testing.T) {
	l := newLimiter(2)
	var mu sync.Mutex
	maxSeen, cur := 0, 0
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.acquire(context.Background()); err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			cur++
			maxSeen = max(maxSeen, cur)
			mu.Unlock()
			time.Sleep(2 * time.Millisecond)
			mu.Lock()
			cur--
			mu.Unlock()
			l.release()
		}()
	}
	wg.Wait()
	if maxSeen > 2 {
		t.Fatalf("%d held at once with limit 2", maxSeen)
	}
	if _, inflight, waiting := l.stats(); inflight != 0 || waiting != 0 {
		t.Fatalf("leaked: inflight=%d waiting=%d", inflight, waiting)
	}

	// Raising the limit must wake a waiter without any release.
	l2 := newLimiter(0)
	got := make(chan error, 1)
	go func() { got <- l2.acquire(context.Background()) }()
	waitFor(t, func() bool { _, _, w := l2.stats(); return w == 1 })
	l2.setLimit(1)
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("setLimit did not wake the waiter")
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(time.Millisecond)
	}
}

func newTestLane() *laneState {
	return &laneState{reports: map[string]WorkerReport{}, seenAt: map[string]time.Time{},
		history: map[string][]counterPoint{}, ds: newLimiter(1)}
}

func postReport(c *controller, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/report", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.handleReport(rec, req)
	return rec
}

// L4: /api/report accepted any size and any number of caller-chosen IDs.
func TestReportLimits(t *testing.T) {
	ls := newTestLane()
	c := &controller{lanes: map[string]*laneState{"go": ls}}

	big := `{"lane":"go","workerId":"go-a","note":"` + strings.Repeat("x", maxReportBytes) + `"}`
	if rec := postReport(c, big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized report: %d, want 413", rec.Code)
	}
	for _, id := range []string{"", "a b", "<script>", strings.Repeat("a", 129)} {
		if rec := postReport(c, `{"lane":"go","workerId":"`+id+`"}`); rec.Code != http.StatusBadRequest {
			t.Errorf("workerId %q: %d, want 400", id, rec.Code)
		}
	}
	rec := postReport(c, `{"lane":"go",`)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "unexpected") {
		t.Errorf("bad JSON: %d %q, want 400 with a fixed message (no decoder text)", rec.Code, rec.Body.String())
	}

	for i := range maxWorkersPerLane {
		if rec := postReport(c, fmt.Sprintf(`{"lane":"go","workerId":"w%d"}`, i)); rec.Code != http.StatusNoContent {
			t.Fatalf("worker %d: %d, want 204", i, rec.Code)
		}
	}
	if rec := postReport(c, `{"lane":"go","workerId":"one-too-many"}`); rec.Code != http.StatusTooManyRequests {
		t.Errorf("worker %d: %d, want 429", maxWorkersPerLane+1, rec.Code)
	}
	// A known Worker keeps reporting at the cap.
	if rec := postReport(c, `{"lane":"go","workerId":"w0"}`); rec.Code != http.StatusNoContent {
		t.Errorf("known worker at cap: %d, want 204", rec.Code)
	}
	// An expired seat is reclaimed, so a restarted Worker is never locked out.
	ls.seenAt["w1"] = time.Now().Add(-2 * workerEvictAfter)
	if rec := postReport(c, `{"lane":"go","workerId":"go-restarted"}`); rec.Code != http.StatusNoContent {
		t.Errorf("after eviction: %d, want 204", rec.Code)
	}
	if _, still := ls.reports["w1"]; still {
		t.Error("expired worker w1 was not evicted")
	}
}

// L5: one burst per lane in flight.
func TestBurstOneInFlight(t *testing.T) {
	ls := newTestLane()
	c := &controller{lanes: map[string]*laneState{"go": ls}}
	ls.bursting.Store(true) // a burst is running
	rec := httptest.NewRecorder()
	c.handleBurst(rec, httptest.NewRequest(http.MethodPost, "/api/burst?lane=go&n=2000", nil))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second burst: %d, want 429", rec.Code)
	}
}

// L4: /api/stream subscribers are capped.
func TestStreamSubscriberCap(t *testing.T) {
	c := &controller{subs: map[chan []byte]struct{}{}}
	for range maxStreamSubscribers {
		c.subs[make(chan []byte)] = struct{}{}
	}
	rec := httptest.NewRecorder()
	c.handleStream(rec, httptest.NewRequest(http.MethodGet, "/api/stream", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("subscriber %d: %d (Retry-After %q), want 503 with Retry-After",
			maxStreamSubscribers+1, rec.Code, rec.Header().Get("Retry-After"))
	}
	if len(c.subs) != maxStreamSubscribers {
		t.Fatalf("refused subscriber was registered: %d subs", len(c.subs))
	}

	// Below the cap a stream is admitted and deregistered when it ends.
	delete(c.subs, func() chan []byte {
		for ch := range c.subs {
			return ch
		}
		return nil
	}())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	rec = httptest.NewRecorder()
	go func() {
		c.handleStream(rec, httptest.NewRequest(http.MethodGet, "/api/stream", nil).WithContext(ctx))
		close(done)
	}()
	cancel()
	<-done
	if rec.Code != http.StatusOK || len(c.subs) != maxStreamSubscribers-1 {
		t.Fatalf("admitted stream: %d, %d subs after close; want 200, %d", rec.Code, len(c.subs), maxStreamSubscribers-1)
	}
}

// L13: the CSP hashes the page's real inline script, so it neither needs
// 'unsafe-inline' for scripts nor drifts from the page.
func TestSecurityHeaders(t *testing.T) {
	ui, _ := fs.Sub(uiFS, "ui")
	csp, err := buildCSP(ui)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := fs.ReadFile(ui, "index.html")
	m := inlineScript.FindSubmatch(page)
	sum := sha256.Sum256(m[1])
	if want := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"; !strings.Contains(csp, want) {
		t.Errorf("CSP %q lacks the page script hash %s", csp, want)
	}
	scriptSrc := strings.SplitN(strings.SplitN(csp, "script-src", 2)[1], ";", 2)[0]
	if strings.Contains(scriptSrc, "unsafe-inline") {
		t.Errorf("script-src allows unsafe-inline: %q", scriptSrc)
	}
	h := securityHeaders(csp, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	for k, want := range map[string]string{
		"Content-Security-Policy": csp, "X-Content-Type-Options": "nosniff",
		"Referrer-Policy": "no-referrer", "X-Frame-Options": "DENY",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

// L3: a config POST that fails to decode returns a fixed message.
func TestConfigBadJSONFixedMessage(t *testing.T) {
	c := &controller{lanes: map[string]*laneState{"go": newTestLane()}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/config?lane=go", strings.NewReader(`{"rate":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	c.handleConfig(rec, req)
	if rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != "invalid JSON body" {
		t.Fatalf("bad config JSON: %d %q", rec.Code, rec.Body.String())
	}
}

func TestLogOnChangeIsStateKeyed(t *testing.T) {
	var buf strings.Builder
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	var l logOnChange
	for i := range 5 {
		l.report("q", fmt.Errorf("Get \"http://prometheus:9090/?q=%d\": no such host", i))
	}
	l.report("q", nil)
	l.report("q", nil)
	if n := strings.Count(buf.String(), "\n"); n != 2 {
		t.Fatalf("logged %d lines for one outage and one recovery, want 2:\n%s", n, buf.String())
	}
}
