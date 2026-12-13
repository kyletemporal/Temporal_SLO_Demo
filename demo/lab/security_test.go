package main

import (
	"context"
	"net/http"
	"net/http/httptest"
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
