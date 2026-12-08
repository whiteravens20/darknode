// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
)

// TestEveryNodeOfTheRouteWritesDownWhereTheTrafficCameFrom is the evidence a
// break-in leaves. Each relay records the node before it, so the lines can be
// walked back one hop at a time; the target records the connection itself.
func TestEveryNodeOfTheRouteWritesDownWhereTheTrafficCameFrom(t *testing.T) {
	env, p, ctx := start(t)
	say(t, env, p, ctx, "bounce add 203.0.113.50")
	say(t, env, p, ctx, "bounce add 203.0.113.51")
	say(t, env, p, ctx, "connect 172.16.0.1")

	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := env.Store.LogsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("a route of two relays and a target left %d line(s), want 3: %+v", len(entries), entries)
	}
	byServer := map[string]store.LogEntry{}
	for _, entry := range entries {
		byServer[entry.Server] = entry
	}
	// The first relay was talked to by the gateway itself, which no log can
	// name; the second was talked to by the first.
	for _, c := range []struct {
		server, action, from string
		hop                  int
	}{
		{"relay-1", ActionRelay, "", 2},
		{"relay-2", ActionRelay, "203.0.113.50", 1},
		{"home-bank", ActionConnect, "203.0.113.51", 0},
	} {
		entry, ok := byServer[c.server]
		if !ok {
			t.Errorf("%s wrote nothing down", c.server)
			continue
		}
		if entry.Action != c.action || entry.SourceIP != c.from || entry.HopIndex != c.hop {
			t.Errorf("%s logged %s from %q at hop %d; want %s from %q at hop %d",
				c.server, entry.Action, entry.SourceIP, entry.HopIndex, c.action, c.from, c.hop)
		}
		if entry.Wiped() {
			t.Errorf("%s's line is already cleared", c.server)
		}
	}

	// A public service is read, not broken into: there is nothing for a line
	// to be evidence of.
	say(t, env, p, ctx, "disconnect")
	say(t, env, p, ctx, "bounce clear")
	say(t, env, p, ctx, "connect 10.10.10.50")
	say(t, env, p, ctx, "cat /pub/about.txt")
	after, err := env.Store.LogsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(entries) {
		t.Errorf("reading the public register left %d new line(s)", len(after)-len(entries))
	}
}

// TestTheLogIsReadAndClearedWithRoot walks what a player does about the
// evidence: it cannot be seen without root, clearing needs the program, and
// the version used is remembered — version one leaves a mark.
func TestTheLogIsReadAndClearedWithRoot(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	target, _ := env.World.ServerByID("practice")
	run, _ := env.Store.ActiveRun(ctx, account)
	breaker, _ := env.World.SoftwareByID("pass_breaker")

	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddLogs(ctx, run.ID, connectionLogs(e.Connection(account), env.Clock.Now(env.Now()))); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())

	if out := say(t, env, p, ctx, "log"); !strings.Contains(out, "Not without root") {
		t.Errorf("the log was shown without root:\n%s", out)
	}

	if _, err := e.StartTool(account, run, breaker, 1); err != nil {
		t.Fatal(err)
	}
	for range 25 {
		*now = now.Add(Tick)
		e.tick(ctx, Tick, env.Now())
	}
	say(t, env, p, ctx, "cat /readme.txt")

	// The connection, the root and the read are all written down.
	out := say(t, env, p, ctx, "log")
	for _, want := range []string{ActionConnect, ActionRoot, ActionRead, "your gateway", "stands"} {
		if !strings.Contains(out, want) {
			t.Errorf("the log lacks %q:\n%s", want, out)
		}
	}

	if out := say(t, env, p, ctx, "log wipe"); !strings.Contains(out, "LogWiper v1 set to work on 3 line(s)") {
		t.Errorf("clearing the log:\n%s", out)
	}
	tickFor(env, e, now, 4*time.Second)
	if out := say(t, env, p, ctx, "log"); !strings.Contains(out, "entry deleted") || strings.Contains(out, "stands") {
		t.Errorf("the log after clearing:\n%s", out)
	}
	if out := say(t, env, p, ctx, "log wipe"); !strings.Contains(out, "Nothing of yours left") {
		t.Errorf("clearing a log twice:\n%s", out)
	}
	if out := say(t, env, p, ctx, "log sideways"); !strings.Contains(out, "Usage") {
		t.Errorf("an invented subcommand:\n%s", out)
	}
}

// TestAWipedLineLooksAsItsVersionLeftIt: what the player sees of a cleared
// line is what the LogWiper that cleared it left behind — the first a line
// marked deleted, the second nothing at all, the third an ordinary entry of
// the machine's own — and never which version did it.
func TestAWipedLineLooksAsItsVersionLeftIt(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	ctx := context.Background()
	run := mustRun(t, env, accounts[0])
	target, _ := env.World.ServerByID("practice")
	at := env.Clock.Now(env.Now())
	var lines []store.LogEntry
	for i, action := range []string{ActionConnect, ActionRoot, ActionRead, ActionCopy} {
		lines = append(lines, store.LogEntry{Server: target.ID, WorldTime: at.Add(time.Duration(i) * time.Minute), Action: action})
	}
	if err := env.Store.AddLogs(ctx, run.ID, lines); err != nil {
		t.Fatal(err)
	}
	// The oldest first: CONNECT with the first version, ROOT with the second,
	// READ with the third; COPY stands.
	for version := 1; version <= 3; version++ {
		if ok, err := env.Store.WipeOneLog(ctx, run.ID, target.ID, version); err != nil || !ok {
			t.Fatalf("wiping a line with v%d: %v %v", version, ok, err)
		}
	}
	view, err := env.logOn(ctx, run, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(view) != 3 {
		t.Fatalf("the log shows %d lines, want three: %+v", len(view), view)
	}
	if v := view[0]; v.State != LineDeleted || v.Action != "" || v.From != "" {
		t.Errorf("the line the first version cleared shows as %+v", v)
	}
	if v := view[1]; v.State != LineOrdinary || v.Action == ActionRead || v.Action == "" {
		t.Errorf("the line the third version cleared shows as %+v", v)
	}
	if v := view[2]; v.State != LineStands || v.Action != ActionCopy {
		t.Errorf("the line still standing shows as %+v", v)
	}
	for range 10 {
		again, err := env.logOn(ctx, run, target)
		if err != nil {
			t.Fatal(err)
		}
		if again[1] != view[1] {
			t.Fatalf("the ordinary entry changed between two looks: %+v, then %+v", view[1], again[1])
		}
	}
	if ok, err := env.Store.WipeOneLog(ctx, run.ID, target.ID, 1); err != nil || !ok {
		t.Fatalf("wiping the last line: %v %v", ok, err)
	}
	if ok, err := env.Store.WipeOneLog(ctx, run.ID, target.ID, 1); err != nil || ok {
		t.Errorf("a wipe with nothing standing reported %v %v", ok, err)
	}
}

// TestClearingAHopTheTraceHasNotReachedBreaksTheTrail is the one way out of a
// trace that is already coming, and the whole reason to work a relay out in
// advance: the line it would have followed back is gone, so it stops.
func TestClearingAHopTheTraceHasNotReachedBreaksTheTrail(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	relay, _ := env.World.ServerByID("relay-1")
	target, _ := env.World.ServerByID("home-bank")
	run, _ := env.Store.ActiveRun(ctx, account)

	// The run holds root on the relay from earlier work, and the player is
	// on the target through it.
	if err := env.Store.GrantRoot(ctx, run.ID, relay.ID, env.Now()); err != nil {
		t.Fatal(err)
	}
	if run, err := env.Store.ActiveRun(ctx, account); err != nil {
		t.Fatal(err)
	} else if err := e.AddRelay(account, relay, run.Gateway.NICCount); err != nil {
		t.Fatal(err)
	}
	run, _ = env.Store.ActiveRun(ctx, account)
	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddLogs(ctx, run.ID, connectionLogs(e.Connection(account), env.Clock.Now(env.Now()))); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	e.ArmTrace(account, run)

	tr, _ := e.Trace(account)
	if tr == nil {
		t.Fatal("no trace to break")
	}
	if at := tr.at(); at != 0 {
		t.Fatalf("the trace starts on hop %d, want the target", at)
	}

	// Clearing the log of the hop it already stands on changes nothing: it
	// has read that one.
	if e.BreakTrail(account, target.ID) {
		t.Error("clearing the target's log stopped a trace that had read it")
	}
	// The relay it has not reached is another matter.
	if !e.BreakTrail(account, relay.ID) {
		t.Fatal("clearing the relay's log did not break the trail")
	}
	if tr, _ := e.Trace(account); tr != nil {
		t.Error("the trace is still coming after the trail was broken")
	}

	// And through the command, as a player does it: off the target, route
	// cleared — a server cannot be a relay of its own route — and onto the
	// relay, where the run already holds root.
	say(t, env, p, ctx, "disconnect")
	e.ClearRoute(account)
	run, _ = env.Store.ActiveRun(ctx, account)
	if _, err := e.Connect(account, relay, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	if out := say(t, env, p, ctx, "log wipe"); !strings.Contains(out, "LogWiper v1 set to work on") {
		t.Errorf("clearing the relay's log as a player:\n%s", out)
	}
}

// wipeSetup is a run on the practice machine with root and lines of its own
// in the log, the oldest first, and a recorder for what the loop says.
func wipeSetup(t *testing.T, lines int) (*Env, *Engine, *time.Time, Player, *store.Run, *recorder) {
	t.Helper()
	env, now, accounts := engineEnv(t, "agent")
	rec := &recorder{}
	e := NewEngine(env, rec, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.GrantRoot(ctx, run.ID, "practice", env.Now()); err != nil {
		t.Fatal(err)
	}
	var entries []store.LogEntry
	for i := range lines {
		entries = append(entries, store.LogEntry{Server: "practice", WorldTime: env.Clock.Now(env.Now()).Add(time.Duration(i) * time.Minute), Action: ActionRead})
	}
	if err := env.Store.AddLogs(ctx, run.ID, entries); err != nil {
		t.Fatal(err)
	}
	e.Join(p.AccountID)
	say(t, env, p, ctx, "connect 10.0.0.1")
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	return env, e, now, p, mustRun(t, env, p.AccountID), rec
}

// standing counts the run's lines still standing on the practice machine.
func standing(t *testing.T, env *Env, run *store.Run) int {
	t.Helper()
	entries, err := env.Store.LogsOn(context.Background(), run.ID, "practice")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, entry := range entries {
		if !entry.Wiped() {
			n++
		}
	}
	return n
}

// TestLogWiperClearsALineASecond: the LogWiper clears the run's lines one at
// a time, a second each on the starting gateway, half as fast beside another
// program, and no faster in a newer version; leaving before it is done
// leaves what it cleared cleared and the rest standing.
func TestLogWiperClearsALineASecond(t *testing.T) {
	env, e, now, p, run, rec := wipeSetup(t, 2)
	ctx := context.Background()
	lines := standing(t, env, run) // the two, and the connection itself
	if out := say(t, env, p, ctx, "log wipe"); !strings.Contains(out, fmt.Sprintf("set to work on %d line(s) of yours here — about %d.0 s.", lines, lines)) {
		t.Errorf("setting the LogWiper to work:\n%s", out)
	}
	if out := say(t, env, p, ctx, "log wipe"); !strings.Contains(out, "already at work") {
		t.Errorf("setting it to work twice:\n%s", out)
	}
	for second := 1; second <= lines; second++ {
		tickFor(env, e, now, time.Second)
		if got, want := standing(t, env, run), lines-second; got != want {
			t.Fatalf("after %d s, %d line(s) stand, want %d", second, got, want)
		}
	}
	if !alerted(rec, p.AccountID, fmt.Sprintf("LogWiper v1 finished: %d line(s) of yours cleared from the log of Practice Machine.", lines)) {
		t.Error("the LogWiper finished without saying so")
	}
	if !alerted(rec, p.AccountID, "leaves a mark where it was") {
		t.Error("the first version did not say what it leaves behind")
	}

	// Beside another program at work it takes twice as long, and the second
	// version is no faster.
	env, e, now, p, run, rec = wipeSetup(t, 3)
	if err := env.Store.InstallSoftware(ctx, run.ID, logWiper, 2); err != nil {
		t.Fatal(err)
	}
	lines = standing(t, env, run)
	e.mu.Lock()
	e.live[p.AccountID].conn.tools = append(e.live[p.AccountID].conn.tools, &running{Software: "pass_breaker", Name: "PassBreaker", Version: 1, work: 1e9})
	e.mu.Unlock()
	if out := say(t, env, p, ctx, "log wipe"); !strings.Contains(out, fmt.Sprintf("LogWiper v2 set to work on %d line(s) of yours here — about %d.0 s.", lines, 2*lines)) {
		t.Errorf("setting the second version to work beside another program:\n%s", out)
	}
	tickFor(env, e, now, 2*time.Second)
	if got, want := standing(t, env, run), lines-1; got != want {
		t.Errorf("after 2 s beside another program, %d line(s) stand, want %d", got, want)
	}
	// A second before the last line is due, it still stands.
	tickFor(env, e, now, time.Duration(2*lines-3)*time.Second)
	if got := standing(t, env, run); got != 1 {
		t.Errorf("a second before the end, %d line(s) stand, want the last one", got)
	}
	// Cut short, it leaves the rest standing and says nothing of finishing.
	say(t, env, p, ctx, "disconnect")
	tickFor(env, e, now, 10*time.Second)
	if got := standing(t, env, run); got != 1 {
		t.Errorf("after leaving, %d line(s) stand, want the one left standing", got)
	}
	if alerted(rec, p.AccountID, "finished") {
		t.Error("a LogWiper cut short by leaving said it finished")
	}
}

// TestTheTrailBreaksWhenTheLastLineGoes: the LogWiper breaks a trail it is
// clearing ahead of only once the hop's log holds nothing of the run's.
func TestTheTrailBreaksWhenTheLastLineGoes(t *testing.T) {
	env, e, now, p, run, _ := wipeSetup(t, 2)
	ctx := context.Background()
	// A trace stands on the gateway's side of the practice machine: the
	// machine is a hop it has not reached.
	e.mu.Lock()
	e.live[p.AccountID].trace = &trace{
		hops:  []hop{{id: "elsewhere", name: "Elsewhere", cost: 100}, {id: "practice", name: "Practice Machine", cost: 100}},
		total: 200, rate: 0.001, admin: false,
	}
	e.mu.Unlock()
	lines := standing(t, env, run)
	say(t, env, p, ctx, "log wipe")
	tickFor(env, e, now, time.Duration(lines-1)*time.Second)
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Fatal("the trail broke with a line still standing")
	}
	tickFor(env, e, now, time.Second+Tick)
	if tr, _ := e.Trace(p.AccountID); tr != nil {
		t.Error("the last line went and the trail did not break")
	}
}

// alerted reports whether the loop told the player something with this in it.
func alerted(rec *recorder, account int64, text string) bool {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, s := range rec.sent {
		if a, ok := s.delta.(AlertDelta); ok && s.account == account && strings.Contains(a.Text, text) {
			return true
		}
	}
	return false
}
