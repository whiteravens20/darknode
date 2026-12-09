// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"maps"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// trailContract is a contract on a trail in Fort Holdings' log, written by
// hand.
func trailContract(run *store.Run, kind, value string, at time.Time) store.Mission {
	return store.Mission{
		RunID: run.ID, Kind: kind, Target: "fort-main", Value: value,
		Client: "Somebody", Difficulty: "MEDIUM", Reward: 4000, ReputationGain: 4,
		State: store.MissionAvailable, CreatedAt: at,
	}
}

// TestATrailIsPlantedWithTheLogEditor: a contract to plant a trail is done by
// a line of the player's in the target's log that says it came from the
// address the client named — edited after the contract was taken on.
func TestATrailIsPlantedWithTheLogEditor(t *testing.T) {
	env, e, now, p, _ := editorSetup(t, 1)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	annex := ipOf(t, env, "fort-annex")
	if err := env.Store.AddMissions(ctx, []store.Mission{trailContract(run, MissionPlantTrail, annex, env.Now())}); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "Taken on: plant a trail to "+annex+" (Fort Holdings, Annex) on Fort Holdings") {
		t.Fatalf("taking it on:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "No line of yours in the log of Fort Holdings says it came from "+annex+" yet.") {
		t.Errorf("handing it in before the edit:\n%s", out)
	}
	*now = now.Add(time.Second)
	// A line sent anywhere else is not the trail the client wants.
	say(t, env, p, ctx, "log edit 4 198.51.100.7")
	tickFor(env, e, now, 1100*time.Millisecond)
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "No line of yours") {
		t.Errorf("handing it in with the line sent elsewhere:\n%s", out)
	}
	say(t, env, p, ctx, "log edit 4 "+annex)
	tickFor(env, e, now, 1100*time.Millisecond)
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered") {
		t.Errorf("handing it in after the edit:\n%s", out)
	}

	// The same trail laid before a contract was taken on does not count.
	if err := env.Store.AddMissions(ctx, []store.Mission{trailContract(run, MissionPlantTrail, annex, env.Now())}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Second)
	missions, _ := env.Store.MissionsOfRun(ctx, run.ID)
	second := len(missions)
	say(t, env, p, ctx, "mission accept "+itoa(second))
	if out := say(t, env, p, ctx, "mission submit "+itoa(second)); !strings.Contains(out, "No line of yours") {
		t.Errorf("handing in a trail laid before the contract was taken on:\n%s", out)
	}
}

// TestSomebodysTrailIsTurnedAway: a contract to clear somebody's trail is done
// when none of their lines in the target's log points back to them any more,
// each edited after the contract was taken on; somebody else's lines there
// are no part of it.
func TestSomebodysTrailIsTurnedAway(t *testing.T) {
	env, e, now, p, _ := editorSetup(t, 1)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.AddMissions(ctx, []store.Mission{trailContract(run, MissionClearTrail, "203.0.113.77", env.Now())}); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "Taken on: clear the trail of 203.0.113.77 on Fort Holdings") {
		t.Fatalf("taking it on:\n%s", out)
	}
	*now = now.Add(time.Second)
	say(t, env, p, ctx, "log edit 1 198.51.100.7")
	tickFor(env, e, now, 1100*time.Millisecond)
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "1 line(s) in the log of Fort Holdings still lead back to 203.0.113.77.") {
		t.Errorf("handing it in with one line left:\n%s", out)
	}
	say(t, env, p, ctx, "log edit 2 198.51.100.7")
	tickFor(env, e, now, 1100*time.Millisecond)
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered") {
		t.Errorf("handing it in with both lines turned away:\n%s", out)
	}
}

// TestATrailTurnedAwayIsKnown: the board knows a trail is turned away once
// none of the lines from that address points back to it — not with one of
// two edited, and not again once a line is edited back to where it came
// from.
func TestATrailTurnedAwayIsKnown(t *testing.T) {
	env, e, now, p, _ := editorSetup(t, 2)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	turned := func() map[string]bool {
		t.Helper()
		got, err := env.turnedAway(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	edit := func(line int, to string) {
		t.Helper()
		say(t, env, p, ctx, "log edit "+itoa(line)+" "+to)
		tickFor(env, e, now, 1100*time.Millisecond)
	}
	edit(1, "198.51.100.7")
	if got := turned(); len(got) != 0 {
		t.Errorf("with one of two lines turned away the board knows %v", got)
	}
	edit(2, "198.51.100.7")
	if got := turned(); !maps.Equal(got, map[string]bool{"fort-main\x00203.0.113.77": true}) {
		t.Errorf("with both lines turned away the board knows %v", got)
	}
	edit(2, "203.0.113.77")
	if got := turned(); len(got) != 0 {
		t.Errorf("with a line edited back the board knows %v", got)
	}
}

// TestTrailWorkIsOfferedFromMediumUp: the board offers trail work on servers
// from the MEDIUM band up — on Home Bank, the only one in the test world,
// where there is nothing else to do — and never below it, never to the
// practice machine; a trail the run has
// turned away already is not offered again; and with a kit kept to the
// programs, only where its LogEditor reaches.
func TestTrailWorkIsOfferedFromMediumUp(t *testing.T) {
	env, _, accounts := engineEnvIn(t, editorWorld(t), "agent")
	run := mustRun(t, env, accounts[0])
	board := func() boardState {
		return boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}}
	}
	seen := map[string]bool{}
	for seed := range uint64(40) {
		m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 1)), board(), difficulties[2], "")
		if !ok {
			t.Fatalf("seed %d: no MEDIUM work at all", seed)
		}
		if m.Kind == MissionTraceHack || m.Kind == MissionShutdown {
			continue // the other work MEDIUM servers carry
		}
		if m.Kind != MissionPlantTrail || m.Target != "home-bank" {
			t.Errorf("seed %d: MEDIUM work is %s on %s", seed, m.Kind, m.Target)
		}
		seen[m.Value] = true
		if ip := ipOf(t, env, "home-bank"); m.Value == ip {
			t.Errorf("seed %d: a trail to the target itself", seed)
		}
		if ip := ipOf(t, env, "practice"); m.Value == ip {
			t.Errorf("seed %d: a trail to the practice machine", seed)
		}
		for _, band := range difficulties[:2] {
			if low, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 2)), board(), band, ""); ok &&
				(low.Kind == MissionPlantTrail || low.Kind == MissionClearTrail) {
				t.Errorf("seed %d: trail work offered in the %s band", seed, band.name)
			}
		}
	}
	if len(seen) < 2 {
		t.Errorf("every trail led to the same server: %v", seen)
	}

	// Somebody else's trail on a MEDIUM server: offered until it is turned away.
	world := editorWorld(t)
	fort, _ := world.ServerByID("fort-main")
	fort.Security = 5 // into the MEDIUM band, for this draw
	env.World = world
	clearDrawn := false
	for seed := range uint64(40) {
		st := board()
		st.taken["home-bank"] = true
		m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 3)), st, difficulties[2], "")
		if ok && m.Kind == MissionClearTrail {
			clearDrawn = true
		}
		st.cleared["fort-main\x00203.0.113.77"] = true
		st.cleared["fort-main\x00203.0.113.88"] = true
		if m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 3)), st, difficulties[2], ""); ok && m.Kind == MissionClearTrail {
			t.Errorf("seed %d: a trail turned away already was offered again", seed)
		}
	}
	if !clearDrawn {
		t.Error("somebody else's trail on a MEDIUM server was never offered")
	}
	// A trail is laid to another organisation's server, never to the
	// target's own sibling.
	annex := ipOf(t, env, "fort-annex")
	for seed := range uint64(40) {
		st := board()
		st.taken["home-bank"] = true
		if m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 4)), st, difficulties[2], ""); ok &&
			m.Kind == MissionPlantTrail && m.Value == annex {
			t.Errorf("seed %d: a trail from Fort Holdings to its own annex", seed)
		}
	}

	// Kept to the programs: no LogEditor, no trail work.
	st := board()
	k := kit{reach: map[Layer]int{LayerProxy: 99, LayerFirewall: 99, LayerPassword: 99}}
	st.kit = &k
	trails := func() int {
		n := 0
		for seed := range uint64(40) {
			if m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 1)), st, difficulties[2], ""); ok &&
				(m.Kind == MissionPlantTrail || m.Kind == MissionClearTrail) {
				n++
			}
		}
		return n
	}
	if n := trails(); n != 0 {
		t.Errorf("a kit without a LogEditor was dealt trail work %d times", n)
	}
	k.editor = 4
	if n := trails(); n != 0 {
		t.Errorf("a LogEditor reaching security 4 was dealt trail work on security 5 %d times", n)
	}
	k.editor = 7
	if n := trails(); n == 0 {
		t.Error("a LogEditor reaching security 7 was never dealt trail work")
	}
}

// TestNoTrailWorkWhereTheShopSellsNoLogEditor: a world whose shop sells no
// LogEditor deals no trail work, MEDIUM servers or not.
func TestNoTrailWorkWhereTheShopSellsNoLogEditor(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	run := mustRun(t, env, accounts[0])
	for seed := range uint64(40) {
		st := boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}}
		if m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 1)), st, difficulties[2], ""); ok &&
			(m.Kind == MissionPlantTrail || m.Kind == MissionClearTrail) {
			t.Fatalf("seed %d: a world without a LogEditor dealt %s", seed, m.Kind)
		}
	}
}

// TestATrailGoneFromTheLogIsWithdrawn: a contract to clear a trail no line of
// the log leads back to any more — the catalogue changed under it — is
// withdrawn by its client, not paid.
func TestATrailGoneFromTheLogIsWithdrawn(t *testing.T) {
	env, _, _, p, _ := editorSetup(t, 1)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.AddMissions(ctx, []store.Mission{trailContract(run, MissionClearTrail, "203.0.113.77", env.Now())}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")

	files := editorFiles(t)
	fort := string(files["orgs/fort.yaml"].Data)
	for _, line := range []string{
		"      - { when: \"2048-12-28T03:12:00Z\", action: CONNECT, from: 203.0.113.77 }\n",
		"      - { when: \"2048-12-28T03:14:00Z\", action: COPY, from: 203.0.113.77 }\n",
	} {
		if !strings.Contains(fort, line) {
			t.Fatalf("the editor world's Fort Holdings has no line %q", line)
		}
		fort = strings.Replace(fort, line, "", 1)
	}
	files["orgs/fort.yaml"] = &fstest.MapFile{Data: []byte(fort)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	env.World = w
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out,
		"The client withdrew it: nothing in the log of Fort Holdings leads back to 203.0.113.77 any more.") {
		t.Errorf("handing in a trail gone from the log:\n%s", out)
	}
	if missions, _ := env.Store.MissionsOfRun(ctx, run.ID); len(missions) == 0 || missions[0].State != store.MissionWithdrawn {
		t.Errorf("the contract was left %+v", missions)
	}
}

// TestTrailWorkAsksForALogEditorThatReaches: the safety net counts a trail
// contract as work the player can do only with a LogEditor that reaches the
// target.
func TestTrailWorkAsksForALogEditorThatReaches(t *testing.T) {
	env, _, accounts := engineEnvIn(t, editorWorld(t), "agent")
	run := mustRun(t, env, accounts[0])
	offer := trailContract(run, MissionPlantTrail, "172.16.0.10", env.Now())
	offer.Target = "home-bank" // security 5
	k := kit{reach: map[Layer]int{LayerProxy: 99, LayerFirewall: 99, LayerPassword: 99}}
	for _, c := range []struct {
		editor   int
		workable bool
	}{{0, false}, {4, false}, {7, true}} {
		k.editor = c.editor
		if got := env.workable(run, k, offer); got != c.workable {
			t.Errorf("with a LogEditor reaching %d the trail on security 5 is workable %v, want %v", c.editor, got, c.workable)
		}
	}
}

// TestTheKitKnowsItsLogEditor: what the run's LogEditor reaches is read from
// the version it owns — none without one, every server with the third.
func TestTheKitKnowsItsLogEditor(t *testing.T) {
	env, _, accounts := engineEnvIn(t, editorWorld(t), "agent")
	ctx := context.Background()
	run := mustRun(t, env, accounts[0])
	if k := env.kitOf(run); k.editor != 0 {
		t.Errorf("without a LogEditor the kit reaches %d", k.editor)
	}
	for _, c := range []struct{ version, reach int }{{1, 4}, {3, math.MaxInt}} {
		if err := env.Store.InstallSoftware(ctx, run.ID, logEditor, c.version); err != nil {
			t.Fatal(err)
		}
		if k := env.kitOf(mustRun(t, env, accounts[0])); k.editor != c.reach {
			t.Errorf("with LogEditor v%d the kit reaches %d, want %d", c.version, k.editor, c.reach)
		}
	}
}

// itoa writes a contract's number for a command.
func itoa(n int) string {
	return strconv.Itoa(n)
}
