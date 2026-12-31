// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// walkSetup builds a break-in that has already happened: a run, a route, and
// the lines left on each node, with the wipes the test asks for.
type walkSetup struct {
	target string
	route  []string
	// wiped are the servers whose lines were cleared, and withV1 says the
	// clearing was done with the version that leaves a mark.
	wiped  []string
	withV1 bool
	// severity is what was done on the target.
	severity int
}

// afterTheBreakIn writes the logs and opens the walk, returning the run and
// the investigation, or nil when none was opened.
func afterTheBreakIn(t *testing.T, env *Env, account int64, s walkSetup) (*store.Run, *store.Investigation) {
	t.Helper()
	ctx := context.Background()
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	catalogue := env.World

	var lines []store.LogEntry
	hops := len(s.route)
	for i, id := range s.route {
		source := ""
		if i > 0 {
			relay, _ := catalogue.ServerByID(s.route[i-1])
			source = relay.IP.String()
		}
		lines = append(lines, store.LogEntry{
			Server: id, HopIndex: hops - i, WorldTime: env.Clock.Now(env.Now()),
			Action: ActionRelay, SourceIP: source,
		})
	}
	source := ""
	if hops > 0 {
		relay, _ := catalogue.ServerByID(s.route[hops-1])
		source = relay.IP.String()
	}
	lines = append(lines,
		store.LogEntry{Server: s.target, WorldTime: env.Clock.Now(env.Now()),
			Action: ActionConnect, SourceIP: source},
		store.LogEntry{Server: s.target, WorldTime: env.Clock.Now(env.Now()),
			Action: ActionRead, SourceIP: source, Severity: s.severity})
	if err := env.Store.AddLogs(ctx, run.ID, lines); err != nil {
		t.Fatal(err)
	}
	version := 2
	if s.withV1 {
		version = 1
	}
	for _, id := range s.wiped {
		if _, err := env.Store.WipeLogs(ctx, run.ID, id, version); err != nil {
			t.Fatal(err)
		}
	}

	target, ok := catalogue.ServerByID(s.target)
	if !ok {
		t.Fatalf("no server %q in the test world", s.target)
	}
	var route []*world.Server // the catalogue's own type
	for _, id := range s.route {
		relay, _ := catalogue.ServerByID(id)
		route = append(route, relay)
	}
	opened, err := env.OpenInvestigation(ctx, run, target, route)
	if err != nil {
		t.Fatal(err)
	}
	walks, err := env.Store.InvestigationsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !opened {
		if len(walks) != 0 {
			t.Fatalf("no walk was opened but %d stand against the run", len(walks))
		}
		return run, nil
	}
	if len(walks) != 1 {
		t.Fatalf("%d walks against the run, want 1", len(walks))
	}
	return run, &walks[0]
}

// runWalk steps a walk until it stops and returns everything that happened.
func runWalk(t *testing.T, env *Env, in *store.Investigation, run *store.Run) investigationOutcome {
	t.Helper()
	ctx := context.Background()
	var all investigationOutcome
	for range 20 {
		if in.State != store.InvestigationRunning {
			break
		}
		out, err := env.StepInvestigation(ctx, in, run)
		if err != nil {
			t.Fatal(err)
		}
		all.alerts = append(all.alerts, out.alerts...)
		all.fine += out.fine
		if out.seized != "" {
			all.seized = out.seized
		}
		all.arrested = all.arrested || out.arrested
		if err := env.Store.SaveInvestigation(ctx, *in); err != nil {
			t.Fatal(err)
		}
	}
	if in.State == store.InvestigationRunning {
		t.Fatal("the walk never stopped")
	}
	return all
}

// TestAClearedLogLeavesNothingToInvestigate is what a clean break-in buys:
// the lines are gone, nothing loud was done, and nobody comes.
func TestAClearedLogLeavesNothingToInvestigate(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	_, walk := afterTheBreakIn(t, env, accounts[0], walkSetup{
		target: "home-bank", route: []string{"relay-1"},
		wiped: []string{"home-bank", "relay-1"}, severity: 1,
	})
	if walk != nil {
		t.Error("a walk was opened although every line had been cleared")
	}
}

// TestALoudActIsNoticedEvenWithACleanLog is the other side of it: a file that
// is gone is gone, whatever the log says — but with no line to follow, the
// walk dies where it began.
func TestALoudActIsNoticedEvenWithACleanLog(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	run, walk := afterTheBreakIn(t, env, accounts[0], walkSetup{
		target: "home-bank", route: []string{"relay-1"},
		wiped: []string{"home-bank", "relay-1"}, severity: 3,
	})
	if walk == nil {
		t.Fatal("destroying something went unnoticed")
	}
	out := runWalk(t, env, walk, run)
	if walk.State != store.InvestigationStalled {
		t.Errorf("the walk ended as %s, want it to stall at the target", walk.State)
	}
	if out.fine != 0 || out.seized != "" || out.arrested {
		t.Errorf("a walk with no trail still cost something: %+v", out)
	}
}

// TestTheWalkStopsAtTheFirstClearedLog is why a route has to be cleaned hop
// by hop: one cleared log ends the trail, and the relays behind it are never
// read.
func TestTheWalkStopsAtTheFirstClearedLog(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	run, walk := afterTheBreakIn(t, env, accounts[0], walkSetup{
		target: "home-bank", route: []string{"relay-1", "relay-2"},
		wiped: []string{"relay-2"}, severity: 1,
	})
	if walk == nil {
		t.Fatal("an unwiped target started no walk")
	}
	out := runWalk(t, env, walk, run)
	if walk.State != store.InvestigationStalled {
		t.Errorf("the walk ended as %s, want STALLED at the cleared relay", walk.State)
	}
	if out.arrested {
		t.Error("the walk reached the gateway through a cleared log")
	}
}

// TestWhatTheRouteLengthDecides is the table of §6.5 in code: with no relay
// an unbroken trail is an arrest, with one it is a fine, and with two it is a
// fine, then the gear, then the arrest.
func TestWhatTheRouteLengthDecides(t *testing.T) {
	for _, c := range []struct {
		what                string
		target              string
		route               []string
		fined, seized, held bool
	}{
		{"no relay: straight to the gateway", "home-bank", nil, false, false, true},
		{"one relay: a fine", "home-bank", []string{"relay-1"}, true, false, true},
		{"two relays: a fine, then the gear", "home-bank",
			[]string{"relay-1", "relay-2"}, true, true, true},
	} {
		t.Run(c.what, func(t *testing.T) {
			env, _, accounts := engineEnv(t, "agent")
			run, walk := afterTheBreakIn(t, env, accounts[0], walkSetup{
				target: c.target, route: c.route, severity: 2,
			})
			if walk == nil {
				t.Fatal("no walk was opened")
			}
			out := runWalk(t, env, walk, run)
			if (out.fine > 0) != c.fined {
				t.Errorf("fine %d, want fined=%v", out.fine, c.fined)
			}
			if (out.seized != "") != c.seized {
				t.Errorf("seized %q, want seized=%v", out.seized, c.seized)
			}
			if out.arrested != c.held {
				t.Errorf("arrested %v, want %v", out.arrested, c.held)
			}
			if c.held && walk.State != store.InvestigationAtGateway {
				t.Errorf("the walk ended as %s, want it at the gateway", walk.State)
			}
		})
	}
}

// TestAnArrestEndsTheRunAndSaysWhy carries a walk with no relay in its way
// through the loop: the run is over, written down as an arrest, and the
// browser is asked for a fresh snapshot.
func TestAnArrestEndsTheRunAndSaysWhy(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	_, walk := afterTheBreakIn(t, env, account, walkSetup{target: "home-bank", severity: 2})
	if walk == nil {
		t.Fatal("no walk was opened")
	}
	// The walk moves once the player has been online long enough.
	if err := env.Store.AddExposure(ctx, []int64{account}, walk.Due); err != nil {
		t.Fatal(err)
	}
	e.advanceInvestigations(ctx)

	if r, err := env.Store.ActiveRun(ctx, account); err != nil {
		t.Fatal(err)
	} else if r != nil {
		t.Fatal("the walk reached the gateway and the run is still active")
	}
	if ended, err := env.Store.LastRun(ctx, account); err != nil || ended == nil ||
		ended.Outcome != store.OutcomeArrest {
		t.Errorf("the run ended as %+v (%v), want an arrest", ended, err)
	}
	// The player is told how they were found, then that the run is over, and
	// then the browser is asked for a fresh snapshot.
	var said []string
	resync := false
	for _, s := range out.all() {
		switch d := s.delta.(type) {
		case AlertDelta:
			said = append(said, d.Text)
		case ResyncDelta:
			resync = true
		}
	}
	if len(said) < 2 || !strings.Contains(said[len(said)-2], "followed the trail to your gateway") ||
		said[len(said)-1] != "They have you. This run is over." {
		t.Errorf("the arrest was told as %q, want how they got there and then the end of the run", said)
	}
	if !resync {
		t.Error("the browser was never asked for a fresh snapshot after the arrest")
	}
}

// TestACompetentOrganisationRebuildsOneHop is what the cheapest wiper costs:
// a bank reads the mark version one leaves and gets one hop further, once.
func TestACompetentOrganisationRebuildsOneHop(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	// The bank is competent, and the relay next to the target was cleared
	// with the version that leaves a mark.
	run, walk := afterTheBreakIn(t, env, accounts[0], walkSetup{
		target: "home-bank", route: []string{"relay-1", "relay-2"},
		wiped: []string{"relay-2"}, withV1: true, severity: 1,
	})
	if walk == nil {
		t.Fatal("no walk was opened")
	}
	out := runWalk(t, env, walk, run)
	if !walk.Reconstructed {
		t.Error("the bank did not rebuild the hop the mark gave it")
	}
	if out.fine == 0 && !out.arrested && out.seized == "" {
		t.Error("the rebuilt hop cost the player nothing at all")
	}

	// A company would not have managed it: reading what is left of a cleared
	// log takes people a bank has and a firm does not.
	env2, _, accounts2 := engineEnv(t, "agent")
	run2, walk2 := afterTheBreakIn(t, env2, accounts2[0], walkSetup{
		target: "fort-main", route: []string{"relay-1", "relay-2"},
		wiped: []string{"relay-2"}, withV1: true, severity: 1,
	})
	if walk2 == nil {
		t.Fatal("no walk was opened against the company")
	}
	runWalk(t, env2, walk2, run2)
	if walk2.Reconstructed {
		t.Error("a company rebuilt a hop from a mark it cannot read")
	}

	// The Social Insurance Office is one of the state's offices, and as able.
	env3, _, accounts3 := engineEnv(t, "agent")
	run3, walk3 := afterTheBreakIn(t, env3, accounts3[0], walkSetup{
		target: "ssn-register", route: []string{"relay-1", "relay-2"},
		wiped: []string{"relay-2"}, withV1: true, severity: 1,
	})
	if walk3 == nil {
		t.Fatal("no walk was opened against the Social Insurance Office")
	}
	runWalk(t, env3, walk3, run3)
	if !walk3.Reconstructed {
		t.Error("the Social Insurance Office did not rebuild the hop the mark gave it")
	}
}

// TestAWalkFollowsOnlyItsOwnBreakIn keeps a later job from finishing an old
// walk. The bank rebuilds the hop to the relay from what the first version of
// the wiper left of its log, and the relay was cleared too, so the walk has
// nothing to go on there — although the player has come through that relay
// again since and left that visit's line standing.
func TestAWalkFollowsOnlyItsOwnBreakIn(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	run, walk := afterTheBreakIn(t, env, accounts[0], walkSetup{
		target: "home-bank", route: []string{"relay-1"},
		wiped: []string{"home-bank", "relay-1"}, withV1: true, severity: 2,
	})
	if walk == nil {
		t.Fatal("no walk was opened after a loud break-in")
	}
	later := store.LogEntry{Server: "relay-1", HopIndex: 1, WorldTime: env.Clock.Now(env.Now()), Action: ActionRelay}
	if err := env.Store.AddLogs(context.Background(), run.ID, []store.LogEntry{later}); err != nil {
		t.Fatal(err)
	}

	out := runWalk(t, env, walk, run)
	if !walk.Reconstructed {
		t.Error("the bank did not rebuild the hop to the relay")
	}
	if out.arrested || out.fine > 0 || out.seized != "" {
		t.Errorf("a later visit's line carried the walk on: %+v", out)
	}
	if walk.State != store.InvestigationStalled {
		t.Errorf("the walk ended %s, want it stalled at the cleared relay", walk.State)
	}
}

// TestAFineIsProportionateAndCapped keeps a first penalty from ending a run:
// a flat amount for what was done plus a share of what the player has, never
// more than the ceiling.
func TestAFineIsProportionateAndCapped(t *testing.T) {
	env, _ := testEnv(t)
	for _, c := range []struct {
		severity int
		balance  int64
		want     int64
	}{
		{0, 0, FineFlat},              // never nothing
		{1, 100, FineFlat + 30},       // flat plus three tenths
		{2, 1000, 2*FineFlat + 300},   //
		{3, 10000, 3*FineFlat + 3000}, //
		{5, 1000000, FineCap},         // the ceiling holds
		{1, -500, FineFlat},           // a debt is not taxed further
	} {
		if got := env.fine(c.severity, c.balance); got != c.want {
			t.Errorf("severity %d with $%d: fine $%d, want $%d", c.severity, c.balance, got, c.want)
		}
	}
}

// TestANoticedOrganisationTakesLongerToReact pins the start delays: the state
// answers at once, a university takes a term, and nothing watches a practice
// machine.
func TestANoticedOrganisationTakesLongerToReact(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	run, walk := afterTheBreakIn(t, env, accounts[0], walkSetup{
		target: "home-bank", route: []string{"relay-1"}, severity: 1,
	})
	if walk == nil {
		t.Fatal("no walk was opened")
	}
	if want := run.ExposureSeconds + 12; walk.Due != want {
		t.Errorf("a bank starts looking at %d seconds of play, want %d", walk.Due, want)
	}
	if got := env.hopTime("relay-1"); got != 10 {
		t.Errorf("a hop through an ISP takes %d seconds of play, want 10", got)
	}
	if got := env.hopTime("fort-main"); got != 25 {
		t.Errorf("a hop through a company takes %d seconds of play, want 25", got)
	}
	if got := env.hopTime("home-bank"); got != 40 {
		t.Errorf("a hop through a bank takes %d seconds of play, want 40", got)
	}
}

// TestNobodyInvestigatesThePracticeMachine: its own files say nobody watches
// it, so a break-in there with every line left standing is read by nobody,
// whatever the route.
func TestNobodyInvestigatesThePracticeMachine(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)

	say(t, env, p, ctx, "connect 10.0.0.1") // no route: the gateway's own address in the log
	tickFor(env, e, now, Handshake+Tick)
	say(t, env, p, ctx, "run pass_breaker")
	tickFor(env, e, now, 5*time.Second)
	if out := say(t, env, p, ctx, "log"); !strings.Contains(out, "stands") {
		t.Fatalf("the break-in left no line to read:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")

	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil || run == nil {
		t.Fatalf("active run: %+v %v", run, err)
	}
	walks, err := env.Store.InvestigationsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(walks) != 0 {
		t.Errorf("a break-in on the practice machine is being investigated: %+v", walks)
	}
}

// TestAPenaltySaysWhatItIsFor: a fine names the server whose log the walk set
// out from and the relay it followed the trail back to, with the money read
// as money, below nothing included; taking the player's gear names the last
// link before the gateway. That the organisation noticed comes before either.
func TestAPenaltySaysWhatItIsFor(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	_, walk := afterTheBreakIn(t, env, account, walkSetup{
		target: "home-bank", route: []string{"relay-1", "relay-2"}, severity: 2,
	})
	if walk == nil {
		t.Fatal("no walk was opened")
	}
	first, last := env.serverName(walk.Route[0]), env.serverName(walk.Route[1])
	// Two steps of the walk: the first relay, then the last before the gateway.
	for range 2 {
		if err := env.Store.AddExposure(ctx, []int64{account}, 100*InvestigationHop); err != nil {
			t.Fatal(err)
		}
		e.advanceInvestigations(ctx)
	}
	var said []string
	for _, s := range out.all() {
		if d, ok := s.delta.(AlertDelta); ok {
			said = append(said, d.Text)
		}
	}
	noticed := "Home Bank noticed what you did there, "
	fine := "Home Bank followed the lines you left in its log back to " + first +
		": a fine of $430. You have -$330 left."
	gear := "Home Bank followed your trail to " + last +
		", the last link before your gateway: they came for your gear and took "
	if len(said) != 3 || !strings.HasPrefix(said[0], noticed) || said[1] != fine || !strings.HasPrefix(said[2], gear) {
		t.Errorf("the penalties were told as %q,\nwant %q…,\n%q\nand %q…", said, noticed, fine, gear)
	}
}

// TestTheTraceCommandSpeaksOnlyOfTheTrace: `trace` knows the trace on a
// connection and nothing else. With a walk following the player's logs and no
// trace running, it must not say that nobody is looking: only an Informant
// tells of an investigation, and the command says so.
func TestTheTraceCommandSpeaksOnlyOfTheTrace(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	if _, walk := afterTheBreakIn(t, env, p.AccountID, walkSetup{
		target: "home-bank", route: []string{"relay-1"}, severity: 2,
	}); walk == nil {
		t.Fatal("no walk was opened")
	}
	out := say(t, env, p, ctx, "trace")
	if !strings.Contains(out, "No trace on your connection.") {
		t.Errorf("trace with no trace running says:\n%s", out)
	}
	if strings.Contains(strings.ToLower(out), "nobody") {
		t.Errorf("trace says nobody is looking while a walk follows the logs:\n%s", out)
	}
	if !strings.Contains(out, "only an Informant tells you") {
		t.Errorf("trace does not say where news of an investigation comes from:\n%s", out)
	}
}

// TestTheInformantTellsWhoAndHowFar: without the Informant nothing is said of
// a walk until it bites; the first version says whose it is, the second also
// how far back along the route it has come, and a walk that has lost the
// trail is no longer told.
func TestTheInformantTellsWhoAndHowFar(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, walk := afterTheBreakIn(t, env, account, walkSetup{
		target: "home-bank", route: []string{"relay-1", "relay-2"}, severity: 2,
	})
	if walk == nil {
		t.Fatal("no walk was opened")
	}
	views := func() []InvestigationView {
		t.Helper()
		v, err := env.investigationViews(ctx, mustRun(t, env, account))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	install := func(version int) {
		t.Helper()
		if err := env.Store.InstallSoftware(ctx, run.ID, informantTool, version); err != nil {
			t.Fatal(err)
		}
	}

	if v := views(); v != nil {
		t.Errorf("without the Informant the run was told %+v", v)
	}
	if out := say(t, env, p, ctx, "status"); strings.Contains(out, "Informant") {
		t.Errorf("status tells of a walk without the Informant:\n%s", out)
	}

	install(1)
	if v := views(); len(v) != 1 || v[0] != (InvestigationView{By: "Home Bank"}) {
		t.Errorf("the first version tells %+v", v)
	}
	if out := say(t, env, p, ctx, "status"); !strings.Contains(out, "Home Bank is looking into your break-in") {
		t.Errorf("status with the first version:\n%s", out)
	}

	install(2)
	if v := views(); len(v) != 1 || v[0].Reach == nil || *v[0].Reach != (ReachView{Passed: 0, Relays: 2}) {
		t.Errorf("the second version tells %+v", v)
	}
	if _, err := env.StepInvestigation(ctx, walk, mustRun(t, env, account)); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.SaveInvestigation(ctx, *walk); err != nil {
		t.Fatal(err)
	}
	if v := views(); len(v) != 1 || v[0].Reach == nil || v[0].Reach.Passed != 1 {
		t.Errorf("a step on, the second version tells %+v", v)
	}
	if out := say(t, env, p, ctx, "status"); !strings.Contains(out, "Home Bank, back through 1 of 2 relays") {
		t.Errorf("status with the second version:\n%s", out)
	}

	walk.State = store.InvestigationStalled
	if err := env.Store.SaveInvestigation(ctx, *walk); err != nil {
		t.Fatal(err)
	}
	if v := views(); v == nil || len(v) != 0 {
		t.Errorf("a walk that lost the trail is still told: %+v", v)
	}
	if out := say(t, env, p, ctx, "status"); !strings.Contains(out, "nobody is looking into you") {
		t.Errorf("status with no walk left:\n%s", out)
	}
}

// TestAWatchedWalkIsNewsAtEveryStep: a step that costs the player nothing goes
// unannounced, unless the player holds the Informant, who sees every step.
func TestAWatchedWalkIsNewsAtEveryStep(t *testing.T) {
	for _, watched := range []bool{false, true} {
		env, _, accounts := engineEnv(t, "agent")
		out := &recorder{}
		e := NewEngine(env, out, quietLogger())
		ctx := context.Background()
		account := accounts[0]
		// The target's own log was cleared, but what was done there was loud
		// enough to be noticed: the walk opens and loses the trail at once,
		// which costs nothing.
		run, walk := afterTheBreakIn(t, env, account, walkSetup{
			target: "fort-main", route: []string{"relay-1", "relay-2"}, wiped: []string{"fort-main"}, severity: 2,
		})
		if walk == nil {
			t.Fatal("no walk was opened")
		}
		// It was noticed on another walk already, which was news then: this
		// one finds nothing new.
		earlier := *walk
		id, err := env.Store.StartInvestigation(ctx, earlier)
		if err != nil {
			t.Fatal(err)
		}
		earlier.ID, earlier.State, earlier.Noticed = id, store.InvestigationStalled, &run.ExposureSeconds
		if err := env.Store.SaveInvestigation(ctx, earlier); err != nil {
			t.Fatal(err)
		}
		if watched {
			if err := env.Store.InstallSoftware(ctx, run.ID, informantTool, 1); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if err := env.Store.AddExposure(ctx, []int64{account}, 100*InvestigationHop); err != nil {
				t.Fatal(err)
			}
			e.advanceInvestigations(ctx)
		}
		runs, alerts := 0, 0
		for _, s := range out.all() {
			switch s.kind {
			case DeltaRun:
				runs++
			case DeltaAlert:
				alerts++
			}
		}
		if alerts != 0 {
			t.Fatalf("watched=%v: the walk was supposed to cost nothing, and sent %d alerts", watched, alerts)
		}
		if got := runs > 0; got != watched {
			t.Errorf("watched=%v: the run state went out %d times", watched, runs)
		}
	}
}
