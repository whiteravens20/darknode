// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"testing"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
)

// lapsedOffer puts on a run's board an offer on a file its owner does not keep:
// the board dealt again withdraws it.
func lapsedOffer(t *testing.T, env *Env, run *store.Run) {
	t.Helper()
	if err := env.Store.AddMissions(context.Background(), []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "practice", File: "/gone.txt",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 500, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
}

// firstState is the state of a run's first contract.
func firstState(t *testing.T, env *Env, run *store.Run) string {
	t.Helper()
	missions, err := env.Store.MissionsOfRun(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return missions[0].State
}

// runsSent counts the run states the loop sent an account.
func runsSent(out *recorder, account int64) int {
	n := 0
	for _, s := range out.all() {
		if s.kind == DeltaRun && s.account == account {
			n++
		}
	}
	return n
}

// TestANewDayDealsTheBoardsOfThoseOnline: a new day of the game's clock
// changes the files of the day, so the loop deals the boards of the players
// online again and sends them their run; a player who closed the game, even
// within the grace the loop gives them, is dealt theirs when they come back.
// The loop's first look only takes note of the day.
func TestANewDayDealsTheBoardsOfThoseOnline(t *testing.T) {
	env, now, accounts := engineEnv(t, "online", "away")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	online, away := mustRun(t, env, accounts[0]), mustRun(t, env, accounts[1])
	lapsedOffer(t, env, online)
	lapsedOffer(t, env, away)
	e.Join(accounts[0])

	e.tick(ctx, Tick, env.Now())
	*now = now.Add(23 * time.Minute) // still the first day of the clock
	e.tick(ctx, Tick, env.Now())
	if n := runsSent(out, accounts[0]); n != 0 || firstState(t, env, online) != store.MissionAvailable {
		t.Errorf("within one day the run went out %d times and the board was dealt again", n)
	}

	// The other player closes the game moments before the day turns, and
	// is still within the grace when it does.
	*now = now.Add(55 * time.Second)
	e.Join(accounts[1])
	e.Leave(accounts[1])
	*now = now.Add(5 * time.Second) // the second day
	e.tick(ctx, Tick, env.Now())
	if n := runsSent(out, accounts[0]); n != 1 {
		t.Errorf("the new day sent the run %d times, want once", n)
	}
	if got := firstState(t, env, online); got != store.MissionWithdrawn {
		t.Errorf("the online player's board was not dealt again: the offer is %s", got)
	}
	if got := firstState(t, env, away); got != store.MissionAvailable {
		t.Errorf("the board of a player away was dealt: the offer is %s", got)
	}
}

// TestAFileBackFromABackupReachesThePanel: the play that brings a destroyed
// file back deals the board again and sends the run, once.
func TestAFileBackFromABackupReachesThePanel(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	run := mustRun(t, env, account)
	if err := env.Store.DeleteFile(ctx, run.ID, "fort-main", "/data/ledger.db", env.Now()); err != nil {
		t.Fatal(err)
	}
	lapsedOffer(t, env, run)
	for _, step := range []struct {
		played int64
		want   int
	}{
		{BackupAfter - 1, 0}, // still gone
		{2, 1},               // back with this count
		{100, 1},             // long back: nothing new to say
	} {
		play(t, env, account, step.played)
		e.refreshBackups(ctx, []int64{account})
		if got := runsSent(out, account); got != step.want {
			t.Errorf("after %d more seconds of play the run went out %d times, want %d", step.played, got, step.want)
		}
		if want := map[bool]string{false: store.MissionAvailable, true: store.MissionWithdrawn}[step.want > 0]; firstState(t, env, run) != want {
			t.Errorf("after %d more seconds of play the board's offer is %s, want %s", step.played, firstState(t, env, run), want)
		}
	}
}

// TestABoardNobodyLookedAtIsNotDealtByTime: dealing a board again for time's
// sake leaves one the player has not looked at yet for them to deal.
func TestABoardNobodyLookedAtIsNotDealtByTime(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	ctx := context.Background()
	if err := env.RefreshBoard(ctx, accounts[0]); err != nil {
		t.Fatal(err)
	}
	missions, err := env.Store.MissionsOfRun(ctx, mustRun(t, env, accounts[0]).ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) != 0 {
		t.Errorf("a board nobody looked at was dealt %d contracts", len(missions))
	}
}
