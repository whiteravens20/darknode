// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/whiteravens20/darknode/internal/store"
)

// heldContracts gives a run with no contracts yet one it holds for each
// deadline given, each earning two of reputation, and returns them in the
// order they are numbered: from 1.
func heldContracts(t *testing.T, env *Env, run *store.Run, deadlines ...int64) []store.Mission {
	t.Helper()
	ctx := context.Background()
	if before, err := env.Store.MissionsOfRun(ctx, run.ID); err != nil || len(before) > 0 {
		t.Fatalf("the run has contracts already: %+v (%v)", before, err)
	}
	for _, deadline := range deadlines {
		if err := env.Store.AddMissions(ctx, []store.Mission{{
			RunID: run.ID, Kind: MissionDestroy, Target: "fort-main", File: "/data/ledger.db",
			Client: "Somebody", Difficulty: "EASY", Reward: 2000, ReputationGain: 2,
			Deadline: deadline, State: store.MissionAvailable, CreatedAt: env.Now(),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range missions {
		if err := env.Store.AcceptMission(ctx, run.ID, m.ID, run.ExposureSeconds, env.Now(), m.Reward); err != nil {
			t.Fatal(err)
		}
	}
	return missions
}

// reputationOf is the run's reputation now.
func reputationOf(t *testing.T, env *Env, account int64) int {
	t.Helper()
	return mustRun(t, env, account).Reputation
}

// TestAContractDroppedCostsItsReputation: dropping a contract takes back
// the reputation it would have earned, and says so; reputation never falls
// below nothing, and with none to lose nothing is said of it.
func TestAContractDroppedCostsItsReputation(t *testing.T) {
	env, p := testEnv(t)
	ctx := context.Background()
	say(t, env, p, ctx, "run new")
	run := mustRun(t, env, p.AccountID)
	missions := heldContracts(t, env, run, 0, 0, 0, 0, 0, 0)
	if err := env.Store.CompleteMission(ctx, run.ID, missions[0].ID, 2000, store.Repute{Reputation: 3}); err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct {
		number, want int
		says         string
		// earned is reputation earned before the step, by contract 5.
		earned int
	}{
		{number: 2, want: 1, says: "Dropped. Whoever was paying will remember it. Your reputation falls by 2, to 1."},
		{number: 3, want: 0, says: "Dropped. Whoever was paying will remember it. Your reputation falls to 0."},
		{number: 4, want: 0, says: "Dropped. Whoever was paying will remember it."},
		{number: 6, want: 0, says: "Dropped. Whoever was paying will remember it. Your reputation falls by 2, to 0.", earned: 2},
	} {
		if step.earned > 0 {
			if err := env.Store.CompleteMission(ctx, run.ID, missions[4].ID, 2000, store.Repute{Reputation: step.earned}); err != nil {
				t.Fatal(err)
			}
		}
		if out := strings.TrimSpace(say(t, env, p, ctx, fmt.Sprintf("mission abandon %d", step.number))); out != step.says {
			t.Errorf("dropping #%d says %q, want %q", step.number, out, step.says)
		}
		if got := reputationOf(t, env, p.AccountID); got != step.want {
			t.Errorf("after dropping #%d the reputation is %d, want %d", step.number, got, step.want)
		}
	}
}

// TestAContractPastItsDeadlineCostsItsReputation: a contract handed in past
// its deadline is closed, and takes back the reputation it would have earned.
func TestAContractPastItsDeadlineCostsItsReputation(t *testing.T) {
	env, p := testEnv(t)
	ctx := context.Background()
	say(t, env, p, ctx, "run new")
	run := mustRun(t, env, p.AccountID)
	missions := heldContracts(t, env, run, 0, 72*GameHour)
	if err := env.Store.CompleteMission(ctx, run.ID, missions[0].ID, 2000, store.Repute{Reputation: 5}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 72*GameHour+1); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission submit 2"); !strings.Contains(out, "You are past the deadline. The contract is closed. Your reputation falls by 2, to 3.") {
		t.Errorf("handing in late:\n%s", out)
	}
	if got := reputationOf(t, env, p.AccountID); got != 3 {
		t.Errorf("the reputation is %d, want 3", got)
	}
}

// TestALateContractClosesAtItsDeadline: the loop closes a contract the
// moment its deadline passes in online time, whether the player touches it
// or not, takes back its reputation and tells them; a contract with time
// left, and one with no deadline, stay theirs.
func TestALateContractClosesAtItsDeadline(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	run := mustRun(t, env, account)
	missions := heldContracts(t, env, run, 0, 0, 72*GameHour, 96*GameHour)
	if err := env.Store.CompleteMission(ctx, run.ID, missions[0].ID, 2000, store.Repute{Reputation: 5}); err != nil {
		t.Fatal(err)
	}

	if err := env.Store.AddExposure(ctx, []int64{account}, 72*GameHour); err != nil {
		t.Fatal(err)
	}
	e.refreshDeadlines(ctx, []int64{account})
	if got := statesOf(t, env, run.ID); got != "DONE ACCEPTED ACCEPTED ACCEPTED" {
		t.Errorf("at the deadline, not past it, the contracts are %s", got)
	}

	if err := env.Store.AddExposure(ctx, []int64{account}, 1); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Tick)
	sent := len(out.all())
	e.refreshDeadlines(ctx, []int64{account})
	if got := statesOf(t, env, run.ID); got != "DONE ACCEPTED FAILED ACCEPTED" {
		t.Errorf("past the deadline the contracts are %s, want the third closed", got)
	}
	if got := reputationOf(t, env, account); got != 3 {
		t.Errorf("the reputation is %d, want 3", got)
	}
	var told []string
	ran := false
	for _, s := range out.all()[sent:] {
		switch d := s.delta.(type) {
		case AlertDelta:
			told = append(told, d.Text)
		case RunDelta:
			ran = true
		}
	}
	if want := "Contract #3 ran past its deadline, and Somebody takes it back. Your reputation falls by 2, to 3."; len(told) != 1 || told[0] != want {
		t.Errorf("the player was told %q, want %q", told, want)
	}
	if !ran {
		t.Error("the run did not go out again after a contract was closed")
	}

	// Nothing more is closed, or said, the next time.
	sent = len(out.all())
	e.refreshDeadlines(ctx, []int64{account})
	for _, s := range out.all()[sent:] {
		if d, ok := s.delta.(AlertDelta); ok {
			t.Errorf("a second look said %q", d.Text)
		}
	}
}

// statesOf is the states of the contracts the run has taken on, in their
// order: the offers a board dealt meanwhile are left out.
func statesOf(t *testing.T, env *Env, runID int64) string {
	t.Helper()
	missions, err := env.Store.MissionsOfRun(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	for _, m := range missions {
		if m.State != store.MissionAvailable {
			states = append(states, m.State)
		}
	}
	return strings.Join(states, " ")
}

// earn gives the run a contract done that earned it n of reputation, and
// paid nothing.
func earn(t *testing.T, env *Env, account int64, n int) {
	t.Helper()
	favour(t, env, account, store.Repute{Reputation: n})
}

// favour gives the run a contract done that made the change given to how
// the world sees it, and paid nothing.
func favour(t *testing.T, env *Env, account int64, r store.Repute) {
	t.Helper()
	ctx := context.Background()
	run := mustRun(t, env, account)
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionDestroy, Target: "fort-main", File: "/data/earned.db",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 300, ReputationGain: r.Reputation,
		State: store.MissionAccepted, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Store.CompleteMission(ctx, run.ID, missions[len(missions)-1].ID, 0, r); err != nil {
		t.Fatal(err)
	}
}

// TestAnEntryCostsTheAgentsName: what an entry costs is said against the run
// as it stood: reputation, never below nothing, and standing with the
// government, never below -100; with neither to lose, nothing is said.
func TestAnEntryCostsTheAgentsName(t *testing.T) {
	for _, c := range []struct {
		reputation, government int
		want                   string
	}{
		{12, 0, "Your reputation falls by 5, to 7, and your standing with the government by 5, to -5."},
		{3, 10, "Your reputation falls by 3, to 0, and your standing with the government by 5, to 5."},
		{0, -40, "Your standing with the government falls by 5, to -45."},
		{8, -100, "Your reputation falls by 5, to 3."},
		{0, -98, "Your standing with the government falls by 2, to -100."},
		{0, -100, ""},
	} {
		run := &store.Run{Reputation: c.reputation, Factions: map[string]int{"GOVERNMENT": c.government}}
		if got := entryFalls(run); got != c.want {
			t.Errorf("at reputation %d and government %d: %q, want %q", c.reputation, c.government, got, c.want)
		}
	}
}

// TestALapsedContractIsWithdrawnAtItsDeadline: a contract whose file is gone
// by its deadline is withdrawn then, as it would be when the player came to
// it: nothing is held against them, and they are told so.
func TestALapsedContractIsWithdrawnAtItsDeadline(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	run := mustRun(t, env, account)
	earn(t, env, account, 5)
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-main", File: "/data/gone.db",
		Client: "Somebody", Difficulty: "EASY", Reward: 2000, ReputationGain: 2,
		Deadline: 72 * GameHour, State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AcceptMission(ctx, run.ID, mustMission(t, env, run.ID, 1).ID, 0, env.Now(), 2000); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddExposure(ctx, []int64{account}, 72*GameHour+1); err != nil {
		t.Fatal(err)
	}
	sent := len(out.all())
	e.refreshDeadlines(ctx, []int64{account})
	if got := statesOf(t, env, run.ID); got != "DONE WITHDRAWN" {
		t.Errorf("the contracts are %s, want the lapsed one withdrawn", got)
	}
	if got := reputationOf(t, env, account); got != 5 {
		t.Errorf("the reputation is %d, want the 5 earned", got)
	}
	var told []string
	for _, s := range out.all()[sent:] {
		if d, ok := s.delta.(AlertDelta); ok {
			told = append(told, d.Text)
		}
	}
	if want := "Contract #2: the client withdrew it: /data/gone.db is not on Fort Holdings any more. Nothing is held against you."; len(told) != 1 || told[0] != want {
		t.Errorf("the player was told %q, want %q", told, want)
	}
}
