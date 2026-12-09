// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/whiteravens20/darknode/internal/store"
)

// launderSetup is an agent with a run and the engine that pays laundered
// money back.
func launderSetup(t *testing.T) (*Env, *Engine, *recorder, Player) {
	t.Helper()
	env, _, accounts := engineEnv(t, "agent")
	rec := &recorder{}
	return env, NewEngine(env, rec, quietLogger()), rec, Player{AccountID: accounts[0], Username: "agent"}
}

// TestLaunderingTurnsDirtyMoneyClean: dirty money laundered leaves the
// account at once and comes back clean, less a fifth rounded up to the
// dollar, after six game hours of play — not a second before, and once.
func TestLaunderingTurnsDirtyMoneyClean(t *testing.T) {
	env, e, rec, p := launderSetup(t)
	ctx := context.Background()
	if out := say(t, env, p, ctx, "launder"); !strings.Contains(out,
		"Nothing is being laundered. `launder <amount>` turns dirty money clean, less 20%, in 0d 06h 00m of play.") {
		t.Errorf("`launder` with nothing laundered:\n%s", out)
	}
	holding(t, env, p, 0, 10007)
	if out := say(t, env, p, ctx, "launder 10000"); !strings.Contains(out, "$10,000 goes out in ") ||
		!strings.Contains(out, " transfers through accounts nobody connects to you. $8,000 comes back clean in 0d 06h 00m of play.") ||
		strings.Contains(out, "A bank is looking into you") {
		t.Errorf("laundering:\n%s", out)
	}
	if out := say(t, env, p, ctx, "launder 7"); !strings.Contains(out, "$5 comes back clean") {
		t.Errorf("laundering $7:\n%s", out)
	}
	if own := ownAccount(mustRun(t, env, p.AccountID)); own.Clean != 0 || own.Dirty != 0 {
		t.Errorf("while laundering the account holds %+v", own)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 60); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"launder", "bank"} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, "Laundering $10,000: $8,000 comes back clean in 0d 05h 00m of play.") ||
			!strings.Contains(out, "Laundering $7: $5 comes back clean in 0d 05h 00m of play.") {
			t.Errorf("`%s` while laundering:\n%s", line, out)
		}
	}

	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, LaunderTime-60-1); err != nil {
		t.Fatal(err)
	}
	e.advanceLaunderings(ctx)
	if own := ownAccount(mustRun(t, env, p.AccountID)); own.Clean != 0 {
		t.Errorf("a second before it is due the account holds $%d clean", own.Clean)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 1); err != nil {
		t.Fatal(err)
	}
	e.advanceLaunderings(ctx)
	e.advanceLaunderings(ctx)
	if own := ownAccount(mustRun(t, env, p.AccountID)); own.Clean != 8005 || own.Dirty != 0 {
		t.Errorf("once it is due the account holds %+v, want $8,005 clean", own)
	}
	if !alerted(rec, p.AccountID, "The $10,000 you laundered is back: $8,000, clean.") {
		t.Error("the player was not told the money is back")
	}
	if out := say(t, env, p, ctx, "launder"); !strings.Contains(out, "Nothing is being laundered.") {
		t.Errorf("`launder` once it is all back:\n%s", out)
	}
}

// TestLaunderingIsRefused: more than the dirty money held, and an amount
// that is not one, are refused, with nothing taken.
func TestLaunderingIsRefused(t *testing.T) {
	env, _, _, p := launderSetup(t)
	ctx := context.Background()
	holding(t, env, p, 5000, 300)
	for line, want := range map[string]string{
		"launder 301":   "You have $300 dirty.",
		"launder 0":     "Usage: launder, or launder <amount>",
		"launder lots":  "Usage: launder, or launder <amount>",
		"launder 100 2": "Usage: launder, or launder <amount>",
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s:\n%s\nwant %q", line, out, want)
		}
	}
	if own := ownAccount(mustRun(t, env, p.AccountID)); own.Clean != 5000 || own.Dirty != 300 {
		t.Errorf("refused launderings took money: %+v", own)
	}
}

// walk is a bank's or another organisation's walk on the run, started by
// hand, its first step due at once.
func walk(t *testing.T, env *Env, run *store.Run, target string, severity int) int64 {
	t.Helper()
	id, err := env.Store.StartInvestigation(context.Background(), store.Investigation{
		RunID: run.ID, Target: target, Route: []string{target}, Severity: severity,
		State: store.InvestigationRunning, Due: run.ExposureSeconds, StartedAt: env.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// severityOfWalk is the weight a walk has on the run now.
func severityOfWalk(t *testing.T, env *Env, run *store.Run, id int64) int {
	t.Helper()
	walks, err := env.Store.InvestigationsOfRun(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range walks {
		if in.ID == id {
			return in.Severity
		}
	}
	t.Fatalf("no walk %d", id)
	return 0
}

// TestABankSeesALaundering: a laundering started while a bank walks after
// the run adds 2 to that walk, and the player is told; another organisation's
// walk sees nothing. A laundering a bank has not seen is seen by the next
// step of a bank's walk, before the step is taken — once.
func TestABankSeesALaundering(t *testing.T) {
	env, e, _, p := launderSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	holding(t, env, p, 0, 3000)

	fort := walk(t, env, run, "fort-main", 3)
	if out := say(t, env, p, ctx, "launder 1000"); strings.Contains(out, "A bank is looking into you") {
		t.Errorf("laundering under another organisation's walk:\n%s", out)
	}
	if got := severityOfWalk(t, env, run, fort); got != 3 {
		t.Errorf("another organisation's walk weighs %d after a laundering, want 3", got)
	}

	bank := walk(t, env, run, "home-bank", 3)
	if out := say(t, env, p, ctx, "launder 1000"); !strings.Contains(out,
		"A bank is looking into you right now, and it sees the transfers go: they add to what it has on you.") {
		t.Errorf("laundering under a bank's walk:\n%s", out)
	}
	// The bank sees both: the one started now and the one before it.
	if got := severityOfWalk(t, env, run, bank); got != 3+2*LaunderWeight {
		t.Errorf("the bank's walk weighs %d after two launderings, want %d", got, 3+2*LaunderWeight)
	}

	// Seen once: its steps add nothing more.
	e.advanceInvestigations(ctx)
	if got := severityOfWalk(t, env, run, bank); got != 3+2*LaunderWeight {
		t.Errorf("the bank's walk weighs %d after a step, want %d", got, 3+2*LaunderWeight)
	}

	// A laundering started with no bank walking — the one there was has
	// stopped — is seen by the next step of a bank's walk.
	if err := env.Store.SaveInvestigation(ctx, store.Investigation{ID: bank, State: store.InvestigationStalled, Position: 1}); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "launder 1000"); strings.Contains(out, "A bank is looking into you") {
		t.Errorf("laundering with no bank walking:\n%s", out)
	}
	late := walk(t, env, run, "home-bank", 1)
	e.advanceInvestigations(ctx)
	if got := severityOfWalk(t, env, run, late); got != 1+LaunderWeight {
		t.Errorf("a bank's walk weighs %d after its step with a laundering unseen, want %d", got, 1+LaunderWeight)
	}
}

// TestALaunderingWeighsOnABanksFine: a laundering a bank's walk sees at its
// step weighs on the fine that very step brings.
func TestALaunderingWeighsOnABanksFine(t *testing.T) {
	env, e, rec, p := launderSetup(t)
	ctx := context.Background()
	holding(t, env, p, 100, 1000)
	say(t, env, p, ctx, "launder 1000")
	if _, walk := afterTheBreakIn(t, env, p.AccountID, walkSetup{
		target: "home-bank", route: []string{"relay-1", "relay-2"}, severity: 2,
	}); walk == nil {
		t.Fatal("no walk was opened")
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 100*InvestigationHop); err != nil {
		t.Fatal(err)
	}
	e.advanceInvestigations(ctx)
	// $200 for each point of weight, the break-in's 2 and the laundering's 2,
	// and 30% of the $100 clean.
	if !alerted(rec, p.AccountID, "a fine of $830.") {
		t.Errorf("the fine was not weighed with the laundering: %+v", rec.all())
	}
}

// TestTheBankTabSaysWhatBankSays: the panel is given the attention and the
// money being laundered as `bank` says them, and what laundering costs.
func TestTheBankTabSaysWhatBankSays(t *testing.T) {
	env, _, _, p := launderSetup(t)
	ctx := context.Background()
	v, err := env.RunState(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if want := (MoneyView{Laundering: []LaunderingView{}, Fee: 20, Time: "0d 06h 00m"}); !reflect.DeepEqual(v.Money, want) {
		t.Errorf("without dirty money the panel is given %+v, want %+v", v.Money, want)
	}
	holding(t, env, p, 0, 3000)
	say(t, env, p, ctx, "launder 1000")
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 60); err != nil {
		t.Fatal(err)
	}
	if v, err = env.RunState(ctx, p); err != nil {
		t.Fatal(err)
	}
	out := say(t, env, p, ctx, "bank")
	if v.Money.Attention == "" || !strings.Contains(out, "  "+v.Money.Attention) {
		t.Errorf("the panel's attention %q is not what `bank` says:\n%s", v.Money.Attention, out)
	}
	if want := []LaunderingView{{Amount: 1000, Back: 800, Left: "0d 05h 00m"}}; !reflect.DeepEqual(v.Money.Laundering, want) {
		t.Errorf("the panel is given %+v, want %+v", v.Money.Laundering, want)
	}
}
