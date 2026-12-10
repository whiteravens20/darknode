// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// bookingWorld is the test world with the city police, whose records
// terminal keeps the record of an agent caught at a small offence.
func bookingWorld(t *testing.T) *world.World {
	t.Helper()
	files := testCatalogue()
	files["orgs/police.yaml"] = &fstest.MapFile{Data: []byte(cityPolice)}
	// A works of security 4, the most a small offence is at.
	files["orgs/works.yaml"] = &fstest.MapFile{Data: []byte(`
id: works
name: Riverside Works
type: CORPORATE
location: { x: 85, y: 30 }
servers:
  - id: works-main
    name: Riverside Works
    ip: 172.16.0.20
    security: 4
    files:
      - { path: /data/orders.db, size_mb: 200000, sensitive: true, content: "What was ordered, and by whom." }
`)}
	files["world.yaml"].Data = []byte(strings.Replace(string(files["world.yaml"].Data),
		"epoch: 2049-01-01T00:00:00Z\n", "epoch: 2049-01-01T00:00:00Z\npolice: police-records\n", 1))
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// bookingSetup is an agent online in the world with the police.
func bookingSetup(t *testing.T) (*Env, *Engine, *time.Time, Player) {
	t.Helper()
	env, now, accounts := engineEnvIn(t, bookingWorld(t), "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	return env, e, now, p
}

// bookings are the entries on the agent's own record.
func bookings(t *testing.T, env *Env, p Player) []store.Booking {
	t.Helper()
	b, err := env.Store.Bookings(context.Background(), mustRun(t, env, p.AccountID).ID)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// month is the month of the game's clock now, as a record dates an entry.
func month(env *Env) string { return env.Clock.Now(env.Now()).Format("2006-01") }

// booked is how many entries of the agent's record stand.
func booked(t *testing.T, env *Env, p Player) int {
	t.Helper()
	n, err := env.standingEntries(context.Background(), mustRun(t, env, p.AccountID))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// untilTheTraceIsGone runs the loop until the trace is over, or fails.
func untilTheTraceIsGone(t *testing.T, env *Env, e *Engine, now *time.Time, p Player) {
	t.Helper()
	for range 20000 {
		tickFor(env, e, now, Tick)
		if tr, _ := e.Trace(p.AccountID); tr == nil {
			return
		}
	}
	t.Fatal("the trace never reached the gateway")
}

// TestATraceAtASmallServerBooksTheAgent: the trace from a server of security
// 4 or less that is not the state's reaching the gateway cuts the connection
// and writes an entry on the agent's record — what it was for, where, and
// when — and the run goes on. The agent is told where the record is kept,
// and has its address now. One visit is one entry: the walk the
// administrator's cut opened for it is closed, and never books them again.
func TestATraceAtASmallServerBooksTheAgent(t *testing.T) {
	env, e, now, p := bookingSetup(t)
	ctx := context.Background()
	rec := e.out.(*recorder)
	earn(t, env, p.AccountID, 7)

	say(t, env, p, ctx, "bounce add 203.0.113.50")
	say(t, env, p, ctx, "bounce add 203.0.113.51")
	connectTo(t, env, e, now, p, "172.16.0.9")
	if out := say(t, env, p, ctx, "run proxy_bypass"); !strings.Contains(out, "running against") {
		t.Fatalf("setting ProxyBypass to work:\n%s", out)
	}
	for range 5000 {
		tickFor(env, e, now, Tick)
		if tr, _ := e.Trace(p.AccountID); tr != nil && tr.kicked {
			break
		}
	}
	run := mustRun(t, env, p.AccountID)
	walks, err := env.Store.InvestigationsOfRun(ctx, run.ID)
	if err != nil || len(walks) != 1 || walks[0].State != store.InvestigationRunning {
		t.Fatalf("the administrator's cut opened %+v (%v), want one walk", walks, err)
	}
	untilTheTraceIsGone(t, env, e, now, p)

	if runEnded(t, env, p) {
		t.Fatal("a trace at a small server ended the run")
	}
	got := bookings(t, env, p)
	if len(got) != 1 || got[0].Server != "fort-main" || got[0].Offence != "break-in" || got[0].Month != month(env) {
		t.Fatalf("the record holds %+v, want one break-in at fort-main dated %s", got, month(env))
	}
	if e.Connection(p.AccountID) != nil {
		t.Error("the agent is still connected after the trace reached the gateway")
	}
	if !mustRun(t, env, p.AccountID).Knows("police-records") {
		t.Error("the agent was not given the address of the records terminal that keeps their record")
	}
	for _, want := range []string{
		"The trace from Fort Holdings reached your gateway, and cut your connection.",
		"City Police booked you: " + month(env) + " break-in at Fort Holdings. Your record is kept at City Police, Records (172.16.40.1).",
		"Your reputation falls by 5, to 2, and your standing with the government by 5, to -5.",
		"One entry stands on your record: what you take on pays 15% less, the state's clients will not hire you, and one of the best paid jobs goes to somebody cleaner. Clear it at City Police, Records and on its archive; at three they lock you up.",
	} {
		if !alerted(rec, p.AccountID, want) {
			t.Errorf("the agent was not told %q", want)
		}
	}

	if after := mustRun(t, env, p.AccountID); after.Reputation != 2 || !maps.Equal(after.Factions, map[string]int{"GOVERNMENT": -5}) {
		t.Errorf("after the booking the run has reputation %d and standing %v, want 2 and the government at -5", after.Reputation, after.Factions)
	}

	walks, err = env.Store.InvestigationsOfRun(ctx, run.ID)
	if err != nil || len(walks) != 1 || walks[0].State != store.InvestigationAtGateway {
		t.Errorf("after the booking the walk is %+v (%v), want it closed", walks, err)
	}
	for range 5 {
		if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 100*InvestigationHop); err != nil {
			t.Fatal(err)
		}
		e.advanceInvestigations(ctx)
	}
	if got := bookings(t, env, p); len(got) != 1 {
		t.Errorf("one visit was booked %d times: %+v", len(got), got)
	}
}

// TestAWalkFromASmallServerBooksTheAgent: a walk that follows the log of a
// small server home books the agent for the worst of what was done there,
// instead of arresting them, and the run goes on; every visit answers for
// itself, and the third entry is prison, which the end of the run says.
func TestAWalkFromASmallServerBooksTheAgent(t *testing.T) {
	env, e, now, p := bookingSetup(t)
	ctx := context.Background()
	rec := e.out.(*recorder)
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, "fort-annex"); err != nil {
		t.Fatal(err)
	}
	visit := func() {
		t.Helper()
		rootOn(t, env, p, "fort-annex")
		connectTo(t, env, e, now, p, "172.16.0.10")
		if out := say(t, env, p, ctx, "cp /data/clients.db"); !strings.Contains(out, "coming down") {
			t.Fatalf("taking a copy:\n%s", out)
		}
		untilCopied(t, env, e, now, p)
		say(t, env, p, ctx, "disconnect")
		// The annex reads its log, and with no relay the walk's first step
		// is the gateway.
		if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 100*InvestigationHop); err != nil {
			t.Fatal(err)
		}
		e.advanceInvestigations(ctx)
	}

	visit()
	if runEnded(t, env, p) {
		t.Fatal("a walk from a small server ended the run")
	}
	got := bookings(t, env, p)
	if len(got) != 1 || got[0].Server != "fort-annex" || got[0].Offence != "data theft" {
		t.Fatalf("the record holds %+v, want one data theft at fort-annex", got)
	}
	if !alerted(rec, p.AccountID, "Fort Holdings followed the trail to your gateway.") ||
		!alerted(rec, p.AccountID, "City Police booked you: "+month(env)+" data theft at Fort Holdings.") {
		t.Error("the agent was not told who followed them, and what they were booked for")
	}

	visit()
	if runEnded(t, env, p) || booked(t, env, p) != 2 {
		t.Fatalf("after a second visit the record stands at %d", booked(t, env, p))
	}
	if !alerted(rec, p.AccountID, "2 entries stand on your record: what you take on pays 30% less") ||
		!alerted(rec, p.AccountID, "one more and they lock you up") {
		t.Error("the agent was not told what two entries cost")
	}

	visit()
	if !runEnded(t, env, p) {
		t.Fatal("the third entry did not end the run")
	}
	last, err := env.Store.LastRun(ctx, p.AccountID)
	if err != nil || last == nil || last.Outcome != store.OutcomePrison {
		t.Fatalf("the run ended as %+v (%v), want prison", last, err)
	}
	if !alerted(rec, p.AccountID, "That is entry number 3 on your record. City Police came for you.") {
		t.Error("the agent was not told why the run is over")
	}
	snap, err := env.Snapshot(ctx, p)
	if err != nil || snap.Ended == nil || snap.Ended.Reason != "The police booked you a third time, and locked you up." {
		t.Errorf("the end of the run says %+v (%v)", snap.Ended, err)
	}
}

// TestThePracticeMachineOnlyCutsTheAgentOff: nobody books an agent for the
// practice machine, in a world with police or without: the trace reaching
// the gateway costs the connection, and the run goes on.
func TestThePracticeMachineOnlyCutsTheAgentOff(t *testing.T) {
	for name, w := range map[string]*world.World{"with police": bookingWorld(t), "without": testWorld(t)} {
		t.Run(name, func(t *testing.T) {
			env, now, accounts := engineEnvIn(t, w, "agent")
			e := NewEngine(env, &recorder{}, quietLogger())
			p := Player{AccountID: accounts[0], Username: "agent"}
			e.Join(p.AccountID)
			connectTo(t, env, e, now, p, "10.0.0.1")
			say(t, env, p, context.Background(), "run pass_breaker")
			untilTheTraceIsGone(t, env, e, now, p)
			if runEnded(t, env, p) {
				t.Fatal("the practice machine's trace ended the run")
			}
			if e.Connection(p.AccountID) != nil {
				t.Error("the agent is still connected after the trace reached the gateway")
			}
			if got, err := env.Store.Bookings(context.Background(), mustRun(t, env, p.AccountID).ID); err != nil || len(got) != 0 {
				t.Errorf("the practice machine booked the agent: %+v (%v)", got, err)
			}
			if !alerted(e.out.(*recorder), p.AccountID, "On the practice machine that costs you the connection and nothing more") {
				t.Error("the agent was not told what the practice machine's trace cost")
			}
		})
	}
}

// TestWhatACatchComesTo: the trace reaching the gateway books an agent at a
// server of security 4 or less that is not the state's, and above it, or at
// a server of the state's of any security, ends the run as it always did.
func TestWhatACatchComesTo(t *testing.T) {
	for _, c := range []struct {
		name, server, ip, program string
		ends                      bool
	}{
		{"a works of security 4 books", "works-main", "172.16.0.20", "pass_breaker", false},
		{"a bank of security 5 ends the run", "home-bank", "172.16.0.1", "firewall_bypass", true},
		{"the police archive, security 4, ends the run", "police-archive", "172.16.40.7", "pass_breaker", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			env, e, now, p := bookingSetup(t)
			ctx := context.Background()
			if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, c.server); err != nil {
				t.Fatal(err)
			}
			connectTo(t, env, e, now, p, c.ip)
			if out := say(t, env, p, ctx, "run "+c.program); !strings.Contains(out, "running against") {
				t.Fatalf("setting %s to work:\n%s", c.program, out)
			}
			for range 20000 {
				tickFor(env, e, now, Tick)
				if tr, _ := e.Trace(p.AccountID); tr == nil {
					break
				}
			}
			if !c.ends {
				if runEnded(t, env, p) || len(bookings(t, env, p)) != 1 {
					t.Fatalf("caught at %s the run ended, or the agent was not booked once", c.server)
				}
				return
			}
			last, err := env.Store.LastRun(ctx, p.AccountID)
			if err != nil || last == nil || last.Outcome != store.OutcomeBusted {
				t.Fatalf("caught at %s the run ended as %+v (%v), want busted", c.server, last, err)
			}
		})
	}
}

// TestAnEntryNamesTheWorstOfAVisit: a visit is booked for the heaviest of its
// acts, and of acts that weigh the same, for the worse offence; getting in
// alone is a break-in.
func TestAnEntryNamesTheWorstOfAVisit(t *testing.T) {
	line := func(action string, sensitive bool) store.LogEntry {
		return store.LogEntry{Action: action, Severity: severityOf(action, sensitive)}
	}
	for want, lines := range map[string][]store.LogEntry{
		"break-in":            {line(ActionConnect, false), line(ActionRoot, false), line(ActionRead, true)},
		"data theft":          {line(ActionConnect, false), line(ActionCopy, true), line(ActionRead, true)},
		"fraud":               {line(ActionCopy, true), line(ActionSocial, false)},
		"destruction of data": {line(ActionEdit, false), line(ActionDelete, true)},
		"planting evidence":   {line(ActionDelete, true), line(ActionPlant, false)},
		"sabotage":            {line(ActionRead, true), line(ActionKill, false), line(ActionPurge, false), line(ActionShutdown, false)},
	} {
		if got := offenceOf(lines); got != want {
			t.Errorf("%v is booked as %q, want %q", lines, got, want)
		}
	}
	if got := offenceOf(nil); got != "break-in" {
		t.Errorf("a visit with nothing in the log is booked as %q", got)
	}
}

// TestTheAgentsOwnRecordIsClearedLikeAnybodys: the records terminal lists
// the agent's entries under their name. Cleared there, the record still
// counts against them until it is cleared on the archive too before the
// night's restore; then nothing stands. An entry written after a clearing is
// not covered by it, and destroying both lists takes the agent's entries
// with everybody else's.
func TestTheAgentsOwnRecordIsClearedLikeAnybodys(t *testing.T) {
	env, e, now, p := bookingSetup(t)
	ctx := context.Background()
	fort, _ := env.World.ServerByID("fort-main")
	if _, _, err := env.book(ctx, mustRun(t, env, p.AccountID), fort, 0); err != nil {
		t.Fatal(err)
	}
	entry := month(env) + " break-in at Fort Holdings"
	rootOn(t, env, p, "police-records", "police-archive")
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, "police-archive"); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "172.16.40.1")

	out := say(t, env, p, ctx, "cat /records/criminal.db")
	if row := rowOf(out, entry); !strings.HasPrefix(row, "agent") || !strings.HasSuffix(row, "on file") {
		t.Fatalf("the records list the agent as %q:\n%s", row, out)
	}
	if out := say(t, env, p, ctx, "record clear Agent"); !strings.Contains(out, "Your record is cleared here.") ||
		!strings.Contains(out, "until it is gone from both, it counts against you") {
		t.Fatalf("clearing the agent's record on the terminal:\n%s", out)
	}
	if booked(t, env, p) != 1 {
		t.Error("cleared on the terminal alone, the record no longer counts")
	}
	if row := rowOf(say(t, env, p, ctx, "cat /records/criminal.db"), entry); !strings.Contains(row, "cleared, back from the backup in") {
		t.Errorf("after the clearing the terminal lists %q", row)
	}

	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.7")
	if out := say(t, env, p, ctx, "record clear agent"); !strings.Contains(out, "Your record is cleared, here and on its backup: nothing stands against you now.") {
		t.Fatalf("clearing the agent's record on the archive:\n%s", out)
	}
	if booked(t, env, p) != 0 {
		t.Error("cleared on the terminal and the archive, the record still counts")
	}
	if out := say(t, env, p, ctx, "record clear agent"); !strings.Contains(out, "Your record is cleared here already.") {
		t.Errorf("clearing a cleared record again:\n%s", out)
	}

	// A new entry is not covered by the clearings made before it.
	*now = now.Add(time.Second)
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 60); err != nil {
		t.Fatal(err)
	}
	if _, n, err := env.book(ctx, mustRun(t, env, p.AccountID), fort, 0); err != nil || n != 1 {
		t.Fatalf("a new entry after the clearings leaves %d standing (%v), want 1", n, err)
	}
	view, err := env.recordsView(ctx, mustRun(t, env, p.AccountID), env.World.Police)
	if err != nil {
		t.Fatal(err)
	}
	var mine []RecordView
	for _, r := range view.List {
		if r.Person == "agent" {
			mine = append(mine, r)
		}
	}
	if len(mine) != 2 || !mine[0].Cleared || mine[1].Cleared || mine[1].Entries[0] != entry {
		t.Errorf("the panel lists the agent's record as %+v", mine)
	}

	// Cleared on the terminal alone, the new entry still counts: the
	// archive's clearing was made before it, and covers only the old one.
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.1")
	if out := say(t, env, p, ctx, "record clear agent"); !strings.Contains(out, "Your record is cleared here.") {
		t.Fatalf("clearing the new entry on the terminal:\n%s", out)
	}
	if booked(t, env, p) != 1 {
		t.Error("an archive cleared before the entry was written counts as cleared for it")
	}
	// Destroying the archive's list takes the agent's copy with everybody's.
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.7")
	if out := say(t, env, p, ctx, "rm /backup/criminal.db"); !strings.Contains(out, "is gone") {
		t.Fatalf("destroying the archive's list:\n%s", out)
	}
	if booked(t, env, p) != 0 {
		t.Error("with the archive's list destroyed after the terminal was cleared, the record still counts")
	}
	// And the terminal's.
	*now = now.Add(time.Second)
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 60); err != nil {
		t.Fatal(err)
	}
	if _, n, err := env.book(ctx, mustRun(t, env, p.AccountID), fort, 0); err != nil || n != 1 {
		t.Fatalf("a third entry leaves %d standing (%v), want 1", n, err)
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.1")
	if out := say(t, env, p, ctx, "rm /records/criminal.db"); !strings.Contains(out, "is gone") {
		t.Fatalf("destroying the terminal's list:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.7")
	if out := say(t, env, p, ctx, "record clear agent"); !strings.Contains(out, "Your record is cleared, here and on its backup") {
		t.Errorf("with the terminal's list destroyed, clearing the archive:\n%s", out)
	}
	if booked(t, env, p) != 0 {
		t.Error("with the terminal's list destroyed and the archive cleared, the record still counts")
	}
}

// TestAWalkThatBooksTheAgentStopsTheVisitsTrace: one visit is one entry the
// other way round too. A walk an administrator's cut opened that reaches the
// gateway first books the agent, and the trace of that visit, still coming
// down the route, stops.
func TestAWalkThatBooksTheAgentStopsTheVisitsTrace(t *testing.T) {
	env, e, now, p := bookingSetup(t)
	ctx := context.Background()
	say(t, env, p, ctx, "bounce add 203.0.113.50")
	say(t, env, p, ctx, "bounce add 203.0.113.51")
	connectTo(t, env, e, now, p, "172.16.0.9")
	say(t, env, p, ctx, "run proxy_bypass")
	for range 5000 {
		tickFor(env, e, now, Tick)
		if tr, _ := e.Trace(p.AccountID); tr != nil && tr.kicked {
			break
		}
	}
	for range 10 {
		if len(bookings(t, env, p)) > 0 {
			break
		}
		if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 100*InvestigationHop); err != nil {
			t.Fatal(err)
		}
		e.advanceInvestigations(ctx)
	}
	if got := bookings(t, env, p); len(got) != 1 {
		t.Fatalf("the walk left %+v on the record, want one entry", got)
	}
	if tr, _ := e.Trace(p.AccountID); tr != nil {
		t.Error("the trace of a visit the walk booked the agent for is still coming")
	}
	tickFor(env, e, now, 3*time.Minute)
	if got := bookings(t, env, p); len(got) != 1 || runEnded(t, env, p) {
		t.Errorf("one visit left %d entries", len(got))
	}
}

// TestARecordKeepsWorkFromTheAgent: with an entry standing, the board keeps
// from the agent every offer a client of the state's makes and the best
// paid one from MEDIUM up, says so, and refuses them; the rest pay 15% less,
// agreed when taken on. Cleared for good, the record keeps nothing back, and
// what was taken on still pays what was agreed.
func TestARecordKeepsWorkFromTheAgent(t *testing.T) {
	env, _, _, p := bookingSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	offer := func(client, band string, reward int64) store.Mission {
		return store.Mission{
			RunID: run.ID, Kind: MissionSteal, Target: "fort-annex", File: "/data/clients.db",
			Client: client, Difficulty: band, Reward: reward, ReputationGain: 1,
			State: store.MissionAvailable, CreatedAt: env.Now(),
		}
	}
	if err := env.Store.AddMissions(ctx, []store.Mission{
		offer("City Police", "EASY", 2000),
		offer("Home Bank", "MEDIUM", 7000),
		offer("Home Bank", "MEDIUM", 4000),
		offer("Home Bank", "TRIVIAL", 800),
	}); err != nil {
		t.Fatal(err)
	}
	fort, _ := env.World.ServerByID("fort-main")
	if _, _, err := env.book(ctx, run, fort, 0); err != nil {
		t.Fatal(err)
	}
	shown := func() map[int]int64 {
		t.Helper()
		run := mustRun(t, env, p.AccountID)
		missions, err := env.Store.MissionsOfRun(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		views, err := env.contractViews(ctx, run, missions, nil)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int]int64{}
		for _, v := range views {
			out[v.Number] = v.Reward
		}
		return out
	}
	if got := shown(); len(got) != 2 || got[3] != 3400 || got[4] != 680 {
		t.Fatalf("with an entry standing the board shows %v, want #3 for $3,400 and #4 for $680", got)
	}
	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "That contract is not offered to you while City Police hold a record on you.") {
		t.Errorf("taking on the state's offer:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission accept 2"); !strings.Contains(out, "not offered to you") {
		t.Errorf("taking on the best paid offer from MEDIUM up:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission accept 3"); !strings.Contains(out, "$3,400 on delivery") {
		t.Fatalf("taking on an offer with an entry standing:\n%s", out)
	}
	out := say(t, env, p, ctx, "missions")
	if !strings.Contains(out, "City Police hold one entry on you:") || !strings.Contains(out, "kept from you, and what you take on pays 15% less.") {
		t.Errorf("the board does not say what the record costs:\n%s", out)
	}

	// Cleared for good, on the archive and on the terminal.
	if err := env.Store.ClearRecords(ctx, run.ID, "police-archive", []string{"agent"}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.ClearRecords(ctx, run.ID, "police-records", []string{"agent"}); err != nil {
		t.Fatal(err)
	}
	got := shown()
	if got[1] != 2000 || got[2] != 7000 || got[3] != 3400 || got[4] != 800 {
		t.Errorf("with the record cleared the board shows %v, want #1 $2,000, #2 $7,000, #4 $800, and #3 still at the $3,400 agreed", got)
	}
	if out := say(t, env, p, ctx, "missions"); strings.Contains(out, "hold one entry on you") {
		t.Errorf("the board still speaks of a record cleared:\n%s", out)
	}
}

// TestABookedAgentIsDealtWorkTheyCanTake: when everything on the board is kept
// from an agent with a record, the one contract the board deals them so that
// they have something to do is one it does not keep from them: below MEDIUM,
// from a client who is not the state's.
func TestABookedAgentIsDealtWorkTheyCanTake(t *testing.T) {
	env, _, _, p := bookingSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	// A name that carries MEDIUM work.
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-annex", File: "/data/clients.db", Client: "Home Bank",
		Difficulty: "TRIVIAL", Reward: 500, State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AcceptMission(ctx, run.ID, 1, 0, env.Now(), 500); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.CompleteMission(ctx, run.ID, 1, 500, store.Repute{Reputation: 8}); err != nil {
		t.Fatal(err)
	}
	var full []store.Mission
	for range MaxAvailable {
		full = append(full, store.Mission{
			RunID: run.ID, Kind: MissionSteal, Target: "fort-annex", File: "/data/clients.db", Client: "City Police",
			Difficulty: "EASY", Reward: 2000, ReputationRequired: 3, State: store.MissionAvailable, CreatedAt: env.Now(),
		})
	}
	if err := env.Store.AddMissions(ctx, full); err != nil {
		t.Fatal(err)
	}
	fort, _ := env.World.ServerByID("fort-main")
	if _, _, err := env.book(ctx, mustRun(t, env, p.AccountID), fort, 0); err != nil {
		t.Fatal(err)
	}

	say(t, env, p, ctx, "missions")
	run = mustRun(t, env, p.AccountID)
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	views, err := env.contractViews(ctx, run, missions, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 {
		t.Fatalf("the board offers %+v, want the one contract dealt for an agent with a record", views)
	}
	m := missions[views[0].Number-1]
	if env.stateClient(m.Client) || highBand(m.Difficulty) {
		t.Errorf("the contract dealt is %s work for %s", m.Difficulty, m.Client)
	}
	if !slices.ContainsFunc(missions, func(x store.Mission) bool { return x.ID == m.ID && x.State == store.MissionAvailable }) {
		t.Errorf("the contract dealt is not on offer: %+v", m)
	}
}

// TestABookingDealsTheBoardAgain: when an entry the loop writes keeps every
// offer on the board from the agent, the board is dealt again there and then,
// and gives them one they can take on, with nothing typed.
func TestABookingDealsTheBoardAgain(t *testing.T) {
	env, e, _, p := bookingSetup(t)
	ctx := context.Background()
	earn(t, env, p.AccountID, 8)
	run := mustRun(t, env, p.AccountID)
	var full []store.Mission
	for range MaxAvailable {
		full = append(full, store.Mission{
			RunID: run.ID, Kind: MissionSteal, Target: "fort-annex", File: "/data/clients.db", Client: "City Police",
			Difficulty: "EASY", Reward: 2000, ReputationRequired: 3, State: store.MissionAvailable, CreatedAt: env.Now(),
		})
	}
	if err := env.Store.AddMissions(ctx, full); err != nil {
		t.Fatal(err)
	}
	fort, _ := env.World.ServerByID("fort-main")
	booking, n, err := env.book(ctx, run, fort, 0)
	if err != nil {
		t.Fatal(err)
	}
	e.booked(ctx, p.AccountID, run, booking, n)

	run = mustRun(t, env, p.AccountID)
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	views, err := env.contractViews(ctx, run, missions, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 {
		t.Fatalf("after the booking the board offers %+v, want the one contract dealt for an agent with a record", views)
	}
}

// TestAWalkAnswersForItsOwnVisitAlone: a walk books the agent for what was
// done up to the moment it began, and leaves the trace of a later visit
// coming.
func TestAWalkAnswersForItsOwnVisitAlone(t *testing.T) {
	env, e, now, p := bookingSetup(t)
	ctx := context.Background()
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, "fort-annex"); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "fort-annex")
	// The first visit takes a copy, and its walk begins when it ends.
	connectTo(t, env, e, now, p, "172.16.0.10")
	say(t, env, p, ctx, "cp /data/clients.db")
	untilCopied(t, env, e, now, p)
	say(t, env, p, ctx, "disconnect")
	// The second destroys a file, and is still on when the first one's walk
	// arrives.
	connectTo(t, env, e, now, p, "172.16.0.10")
	if out := say(t, env, p, ctx, "rm /pub/notice.txt"); !strings.Contains(out, "is gone") {
		t.Fatalf("destroying the notice:\n%s", out)
	}
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Fatal("the second visit started no trace")
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 100*InvestigationHop); err != nil {
		t.Fatal(err)
	}
	e.advanceInvestigations(ctx)
	if got := bookings(t, env, p); len(got) != 1 || got[0].Offence != "data theft" {
		t.Fatalf("the first visit's walk booked %+v, want one data theft", got)
	}
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Error("the first visit's walk stopped the second visit's trace")
	}
	if e.Connection(p.AccountID) == nil {
		t.Error("the first visit's walk cut the second visit's connection")
	}
}

// TestWithoutPoliceACatchEndsTheRun: a world with no police has nobody to
// book an agent, and a catch at a small server ends the run as it always did.
func TestWithoutPoliceACatchEndsTheRun(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	ctx := context.Background()
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, "fort-annex"); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "172.16.0.10")
	if out := say(t, env, p, ctx, "run firewall_bypass"); !strings.Contains(out, "running against") {
		t.Fatalf("setting FirewallBypass to work:\n%s", out)
	}
	for range 20000 {
		tickFor(env, e, now, Tick)
		if runEnded(t, env, p) {
			break
		}
	}
	last, err := env.Store.LastRun(ctx, p.AccountID)
	if err != nil || last == nil || last.Outcome != store.OutcomeBusted {
		t.Fatalf("without police the catch ended the run as %+v (%v), want busted", last, err)
	}
}

// TestACleanDrawNamesNoClientOfTheStates: the contract dealt to an agent with
// a record so that they have work names a client who still hires them.
func TestACleanDrawNamesNoClientOfTheStates(t *testing.T) {
	env := &Env{World: bookingWorld(t)}
	fort, _ := env.World.ServerByID("fort-main")
	state := 0
	for seed := range uint64(200) {
		if c, _ := env.client(rand.New(rand.NewPCG(seed, 1)), boardState{clean: true}, fort); env.stateClient(c) {
			t.Fatalf("seed %d: a clean draw names %s", seed, c)
		}
		if c, _ := env.client(rand.New(rand.NewPCG(seed, 1)), boardState{}, fort); env.stateClient(c) {
			state++
		}
	}
	if state == 0 {
		t.Error("no draw at all names a client of the state's, so this shows nothing")
	}
}

// TestThePanelShowsTheAgentsOwnRecord: the run's state carries the agent's
// record once they are booked — where it is kept, each entry and where it
// stands on the terminal, and what the entries that stand cost — and keeps
// the entries cleared for good, which cost nothing.
func TestThePanelShowsTheAgentsOwnRecord(t *testing.T) {
	env, _, _, p := bookingSetup(t)
	ctx := context.Background()
	record := func() *OwnRecordView {
		t.Helper()
		v, err := env.RunState(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return v.Record
	}
	if r := record(); r != nil {
		t.Fatalf("before any booking the record is %+v", r)
	}
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-annex", File: "/data/clients.db", Client: "City Police",
		Difficulty: "EASY", Reward: 2000, State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	fort, _ := env.World.ServerByID("fort-main")
	if _, _, err := env.book(ctx, run, fort, 0); err != nil {
		t.Fatal(err)
	}
	want := OwnRecordView{
		Keeper: "City Police, Records", Org: "City Police", Address: "172.16.40.1",
		Entries:  []OwnEntryView{{Text: month(env) + " break-in at Fort Holdings"}},
		Standing: 1, Prison: 3, Cut: 15, Kept: 1,
	}
	if r := record(); r == nil || !reflect.DeepEqual(*r, want) {
		t.Fatalf("with one entry the panel shows %+v, want %+v", r, want)
	}
	if err := env.Store.ClearRecords(ctx, run.ID, "police-records", []string{"agent"}); err != nil {
		t.Fatal(err)
	}
	if r := record(); r == nil || r.Standing != 1 || !r.Entries[0].Cleared || r.Entries[0].Back == "" {
		t.Errorf("cleared on the terminal alone the panel shows %+v", r)
	}
	if err := env.Store.ClearRecords(ctx, run.ID, "police-archive", []string{"agent"}); err != nil {
		t.Fatal(err)
	}
	if r := record(); r == nil || r.Standing != 0 || r.Cut != 0 || r.Kept != 0 || !r.Entries[0].Cleared || r.Entries[0].Back != "" {
		t.Errorf("cleared for good the panel shows %+v", r)
	}
}
