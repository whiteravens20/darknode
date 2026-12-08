// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"testing"

	"github.com/whiteravens20/darknode/internal/store"
)

// TestAnInvestigationFollowsWhereTheLinesSayTheyCameFrom: the walk reads
// where the run's lines on a node say they came from. While any of them still
// tells the truth — never edited, or edited by the first version where a
// careful organisation looks — it follows the route; edited away to where the
// run never was, the trail ends there; edited to a relay further along, it
// goes straight there; edited back on itself, it ends.
func TestAnInvestigationFollowsWhereTheLinesSayTheyCameFrom(t *testing.T) {
	ctx := context.Background()
	route := []string{"relay-1", "relay-2", "relay-3"} // the walk meets relay-3 first
	cases := []struct {
		name    string
		target  string
		edit    func(env *Env, run *store.Run)
		stalled bool
		at      int // the walk's position after its first step, when it goes on
	}{
		{"nothing edited follows the route", "fort-main", func(*Env, *store.Run) {}, false, 1},
		{"edited away, the trail ends", "fort-main", func(env *Env, run *store.Run) {
			editAll(t, env, run, "fort-main", ipOf(t, env, "fort-annex"), 2)
		}, true, 0},
		{"one line still telling the truth", "fort-main", func(env *Env, run *store.Run) {
			lines, _ := env.Store.LogsOn(ctx, run.ID, "fort-main")
			if _, err := env.Store.EditLog(ctx, run.ID, lines[0].ID, ipOf(t, env, "fort-annex"), 2, env.Now()); err != nil {
				t.Fatal(err)
			}
		}, false, 1},
		{"a careless edit fools a company", "fort-main", func(env *Env, run *store.Run) {
			editAll(t, env, run, "fort-main", ipOf(t, env, "fort-annex"), 1)
		}, true, 0},
		{"a careful organisation sees through a careless edit", "home-bank", func(env *Env, run *store.Run) {
			editAll(t, env, run, "home-bank", ipOf(t, env, "fort-annex"), 1)
		}, false, 1},
		{"a clean edit fools a careful organisation", "home-bank", func(env *Env, run *store.Run) {
			editAll(t, env, run, "home-bank", ipOf(t, env, "fort-annex"), 2)
		}, true, 0},
		{"edited to a relay further along, it goes there", "fort-main", func(env *Env, run *store.Run) {
			editAll(t, env, run, "fort-main", ipOf(t, env, "relay-1"), 2)
		}, false, 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env, _, accounts := engineEnv(t, "agent")
			run, walk := afterTheBreakIn(t, env, accounts[0], walkSetup{target: c.target, route: route, severity: 1})
			if walk == nil {
				t.Fatal("no walk was opened")
			}
			c.edit(env, run)
			if _, err := env.StepInvestigation(ctx, walk, run); err != nil {
				t.Fatal(err)
			}
			switch {
			case c.stalled && walk.State != store.InvestigationStalled:
				t.Errorf("the walk is %s at position %d, want it to have ended", walk.State, walk.Position)
			case !c.stalled && (walk.State == store.InvestigationStalled || walk.Position != c.at):
				t.Errorf("the walk is %s at position %d, want it going on at %d", walk.State, walk.Position, c.at)
			}
		})
	}

	t.Run("edited back on itself, it ends", func(t *testing.T) {
		env, _, accounts := engineEnv(t, "agent")
		run, walk := afterTheBreakIn(t, env, accounts[0], walkSetup{target: "fort-main", route: route, severity: 1})
		if _, err := env.StepInvestigation(ctx, walk, run); err != nil || walk.Position != 1 {
			t.Fatalf("the first step: position %d, %v", walk.Position, err)
		}
		editAll(t, env, run, "relay-3", ipOf(t, env, "relay-3"), 2)
		if _, err := env.StepInvestigation(ctx, walk, run); err != nil {
			t.Fatal(err)
		}
		if walk.State != store.InvestigationStalled {
			t.Errorf("a relay's line pointing at itself took the walk on: %s at %d", walk.State, walk.Position)
		}
	})
}
