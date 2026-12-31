// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package store_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/store/storetest"
)

// TestABountyIsPaidOncePerEvent: root won in two windows at the same moment is
// paid for once; another event's bounty is another payment, and what one run
// was paid takes nothing from another.
func TestABountyIsPaidOncePerEvent(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	first, firstAccount := payingRun(t, s, "first", 100, 50)
	second, secondAccount := payingRun(t, s, "second", 0, 0)

	for round, event := range []int64{7, 8, 9} {
		got := make([]bool, 16)
		errs := make([]error, 16)
		var wg sync.WaitGroup
		begin := make(chan struct{})
		for i := range got {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-begin
				got[i], errs[i] = s.PayBounty(ctx, first, event, 5200, at)
			}()
		}
		close(begin)
		wg.Wait()
		paid := 0
		for i := range got {
			if errs[i] != nil {
				t.Fatal(errs[i])
			}
			if got[i] {
				paid++
			}
		}
		if paid != 1 {
			t.Errorf("event %d says it paid %d times", event, paid)
		}
		if want := int64(100 + 5200*(round+1)); firstAccount().Clean != want {
			t.Errorf("after event %d the account holds %d clean, want %d", event, firstAccount().Clean, want)
		}
	}
	if firstAccount().Dirty != 50 {
		t.Errorf("a bounty touched the dirty money: %d", firstAccount().Dirty)
	}

	if ok, err := s.PayBounty(ctx, second, 7, 5200, at); err != nil || !ok {
		t.Fatalf("a second run was not paid the same event: %v, %v", ok, err)
	}
	if secondAccount().Clean != 5200 {
		t.Errorf("the second run holds %d", secondAccount().Clean)
	}
	paid, err := s.BountiesPaid(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	if len(paid) != 3 || !paid[7] || !paid[8] || !paid[9] {
		t.Errorf("the first run was paid for %v", paid)
	}
}

// TestHeadlinesAreReadNewestFirst: the news is read from the newest back, no
// further than asked and no more than asked, and what is older than the news
// keeps is dropped as something new is written.
func TestHeadlinesAreReadNewestFirst(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	day := time.Date(2049, 3, 1, 0, 0, 0, 0, time.UTC)
	add := func(hours int, server, offence string, before time.Time) {
		t.Helper()
		if err := s.AddHeadline(ctx, store.Headline{
			At: day.Add(time.Duration(hours) * time.Hour), Server: server, Offence: offence,
		}, before); err != nil {
			t.Fatal(err)
		}
	}
	read := func(since time.Time, limit int) []string {
		t.Helper()
		all, err := s.Headlines(ctx, since, limit)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, h := range all {
			out = append(out, h.At.UTC().Format("2 15h ")+h.Server+": "+h.Offence)
		}
		return out
	}

	add(1, "fort-main", "data theft", time.Time{})
	add(30, "home-bank", "fraud", time.Time{})
	// Two at one moment are read in the order they were written, the later first.
	add(30, "fort-annex", "sabotage", time.Time{})
	want := []string{"2 06h fort-annex: sabotage", "2 06h home-bank: fraud", "1 01h fort-main: data theft"}
	if got := read(day, 10); !slices.Equal(got, want) {
		t.Errorf("the news reads %q, want %q", got, want)
	}
	if got := read(day.Add(30*time.Hour), 10); !slices.Equal(got, want[:2]) {
		t.Errorf("since the second day it reads %q", got)
	}
	if got := read(day, 1); !slices.Equal(got, want[:1]) {
		t.Errorf("cut to one it reads %q", got)
	}

	add(80, "fort-main", "break-in", day.Add(30*time.Hour))
	want = []string{"4 08h fort-main: break-in", "2 06h fort-annex: sabotage", "2 06h home-bank: fraud"}
	if got := read(time.Time{}, 10); !slices.Equal(got, want) {
		t.Errorf("after the old ones were dropped it reads %q, want %q", got, want)
	}
}

// TestWhatWasNoticedIsKept: a walk that has noticed something loud says so for
// its server, with the online time of the last one, and the log line it had to
// go on; a walk that has noticed nothing says nothing.
func TestWhatWasNoticedIsKept(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("agent"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank", Balance: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	walk := func(server string, noticed *int64) {
		t.Helper()
		if err := s.AddLogs(ctx, run, []store.LogEntry{{Server: server, WorldTime: time.Now(), Action: "COPY"}}); err != nil {
			t.Fatal(err)
		}
		id, err := s.StartInvestigation(ctx, store.Investigation{
			RunID: run, Target: server, Route: []string{}, State: store.InvestigationRunning, StartedAt: time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SaveInvestigation(ctx, store.Investigation{
			ID: id, State: store.InvestigationStalled, Noticed: noticed,
		}); err != nil {
			t.Fatal(err)
		}
	}
	at := func(seconds int64) *int64 { return &seconds }
	upTo := func(server string) int64 {
		t.Helper()
		line, err := s.NoticedUpTo(ctx, run, server)
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	lines := func() []store.LogEntry {
		t.Helper()
		all, err := s.LogsOfRun(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		return all
	}

	walk("fort-main", nil)
	r, err := s.ActiveRun(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Noticed) != 0 || upTo("fort-main") != 0 {
		t.Errorf("a walk that noticed nothing left %v, up to line %d", r.Noticed, upTo("fort-main"))
	}

	walk("fort-main", at(100))
	walk("fort-main", at(900))
	walk("home-bank", at(500))
	walk("fort-main", nil)
	if r, err = s.ActiveRun(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if len(r.Noticed) != 2 || r.Noticed["fort-main"] != 900 || r.Noticed["home-bank"] != 500 {
		t.Errorf("the run was noticed at %v, want fort-main at 900 and home-bank at 500", r.Noticed)
	}
	all := lines()
	if upTo("fort-main") != all[2].ID || upTo("home-bank") != all[3].ID || upTo("relay-1") != 0 {
		t.Errorf("noticed up to lines %d, %d and %d; the lines are %v", upTo("fort-main"), upTo("home-bank"), upTo("relay-1"), all)
	}
	walks, err := s.InvestigationsOfRun(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if walks[0].Noticed != nil || walks[2].Noticed == nil || *walks[2].Noticed != 900 {
		t.Errorf("the walks read back noticed at %v and %v", walks[0].Noticed, walks[2].Noticed)
	}
}
