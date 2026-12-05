// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package auth

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)

func TestWindowLimitsPerKeyAndPeriod(t *testing.T) {
	w := NewWindow(3, time.Hour)
	for i := 0; i < 3; i++ {
		if !w.Allowed("a", t0) {
			t.Fatalf("event %d refused below the limit", i+1)
		}
		w.Add("a", t0.Add(time.Duration(i)*time.Minute))
	}
	if w.Allowed("a", t0.Add(3*time.Minute)) {
		t.Fatal("a fourth event within the hour was allowed")
	}
	if !w.Allowed("b", t0.Add(3*time.Minute)) {
		t.Fatal("another key shares the limit")
	}
	// The first event leaves the window one hour after it happened.
	if w.Allowed("a", t0.Add(time.Hour-time.Nanosecond)) {
		t.Fatal("allowed before the oldest event left the window")
	}
	if !w.Allowed("a", t0.Add(time.Hour)) {
		t.Fatal("still refused after the oldest event left the window")
	}
}

func TestWindowKeepsMemoryBounded(t *testing.T) {
	w := NewWindow(2, time.Hour)
	for i := 0; i < 100; i++ {
		w.Add("a", t0.Add(time.Duration(i)*time.Second))
	}
	if n := len(w.events["a"]); n != 2 {
		t.Fatalf("a key holds %d events, want at most the limit of 2", n)
	}
	w.Prune(t0.Add(2 * time.Hour))
	if len(w.events) != 0 {
		t.Fatalf("prune left %d keys", len(w.events))
	}
}

func TestBackoffDoublesUpToTheCeiling(t *testing.T) {
	b := NewBackoff(3, 30*time.Second, 15*time.Minute)
	now := t0
	for i := 0; i < 3; i++ {
		if w := b.Attempt("k", now); w != 0 {
			t.Fatalf("free attempt %d had to wait %v", i+1, w)
		}
	}
	// After three failed attempts: 1s, then 2s, 4s, 8s, 16s, then the 30s
	// ceiling. A refused attempt is not counted; the one after the wait is.
	for _, want := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
		want *= time.Second
		if got := b.Attempt("k", now); got != want {
			t.Fatalf("wait %v, want %v", got, want)
		}
		now = now.Add(want)
		if got := b.Attempt("k", now); got != 0 {
			t.Fatalf("still waiting %v after the delay passed", got)
		}
	}
}

func TestBackoffResetAndForget(t *testing.T) {
	b := NewBackoff(1, 30*time.Second, 15*time.Minute)
	if b.Attempt("k", t0) != 0 {
		t.Fatal("the free attempt had to wait")
	}
	if b.Attempt("k", t0) == 0 {
		t.Fatal("no wait after an attempt past the free ones")
	}
	b.Reset("k") // the attempt succeeded
	if b.Attempt("k", t0) != 0 {
		t.Fatal("reset did not clear the wait")
	}
	later := t0.Add(15 * time.Minute)
	if b.Attempt("k", later) != 0 {
		t.Fatal("failures were not forgotten after the forget period")
	}
	if got := b.Attempt("k", later); got != time.Second {
		t.Fatalf("an attempt after forgetting counts as the first again: wait %v, want 1s", got)
	}
	b.Prune(later.Add(16 * time.Minute))
	if len(b.state) != 0 {
		t.Fatalf("prune left %d keys", len(b.state))
	}
}

// TestBackoffLetsOnlyTheFreeAttemptsThroughAtOnce sends twenty attempts at
// the same moment: an attempt is counted when it starts, so only the free
// ones get through, however the requests interleave.
func TestBackoffLetsOnlyTheFreeAttemptsThroughAtOnce(t *testing.T) {
	b := NewBackoff(3, 30*time.Second, 15*time.Minute)
	var passed atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if b.Attempt("k", t0) == 0 {
				passed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := passed.Load(); got != 3 {
		t.Errorf("%d attempts got through at once, want the 3 free ones", got)
	}
}

func TestWindowForgetsAnEventThatDidNotHappen(t *testing.T) {
	w := NewWindow(1, time.Hour)
	w.Add("a", t0)
	if w.Allowed("a", t0) {
		t.Fatal("the window let a second event in")
	}
	w.Remove("a", t0)
	if !w.Allowed("a", t0) {
		t.Fatal("a removed event still counts")
	}
	w.Remove("a", t0) // nothing left to remove
	if len(w.events) != 0 {
		t.Fatalf("an emptied key was kept: %v", w.events)
	}
}
