// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// traceContract is a contract to trace who broke into Home Bank, written by
// hand: they came through Fort Holdings' annex and Test Relay Three, from
// 198.51.100.77.
func traceContract(run *store.Run, at, moment time.Time) store.Mission {
	return store.Mission{
		RunID: run.ID, Kind: MissionTraceHack, Target: "home-bank", Value: "198.51.100.77",
		Moment: &moment, Route: []string{"fort-annex", "relay-3"},
		Client: "Somebody", Difficulty: "MEDIUM", Reward: 5000, ReputationGain: 4,
		State: store.MissionAvailable, CreatedAt: at,
	}
}

// TestATraceIsDealtFromEasyUp: from the EASY band up the board traces
// visitors from a server of the band, through as many other servers as the
// band asks — 1, 2, then 4 at INSANE — each of the band or below, never a
// public service, the practice machine or a home computer; they came in the
// end from an address no server answers on, a while ago. TRIVIAL deals none.
func TestATraceIsDealtFromEasyUp(t *testing.T) {
	// The key world has a home computer, Ada Byrne's, for the board to keep
	// off the way.
	env, _, accounts := engineEnvIn(t, keyWorld(t), "agent")
	run := mustRun(t, env, accounts[0])
	hops := map[string]int{"EASY": 1, "MEDIUM": 2, "HARD": 3, "INSANE": 4}
	allowed := func(s *world.Server) bool {
		return !s.Type().Public() && s.Type() != world.TypeDarkNodeTest && s.Type() != world.TypeLANHost
	}
	now := env.Clock.Now(env.Now())
	dealt := map[string]int{}
	for seed := range uint64(120) {
		for _, band := range difficulties {
			st := boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}}
			m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 7)), st, band, "")
			if !ok || m.Kind != MissionTraceHack {
				continue
			}
			dealt[band.name]++
			target, _ := env.World.ServerByID(m.Target)
			if target.Security < band.minSecurity || target.Security > band.maxSecurity || !allowed(target) {
				t.Errorf("seed %d: %s traces from %s", seed, band.name, m.Target)
			}
			if len(m.Route) != hops[band.name] {
				t.Errorf("seed %d: %s traces through %v", seed, band.name, m.Route)
			}
			for i, id := range m.Route {
				hop, ok := env.World.ServerByID(id)
				if !ok || id == m.Target || hop.Security > band.maxSecurity || !allowed(hop) || slices.Contains(m.Route[:i], id) {
					t.Errorf("seed %d: %s traces through %v", seed, band.name, m.Route)
				}
			}
			origin, ok := addr(m.Value)
			if _, answers := env.World.ServerByIP(origin); !ok || answers {
				t.Errorf("seed %d: the visitor came from %q", seed, m.Value)
			}
			if m.Moment == nil || m.Moment.After(now.Add(-2*time.Hour)) || m.Moment.Before(now.Add(-48*time.Hour)) {
				t.Errorf("seed %d: the moment is %v, %v before the world's now", seed, m.Moment, now.Sub(*m.Moment))
			}
		}
	}
	if dealt["TRIVIAL"] != 0 || dealt["EASY"] == 0 || dealt["MEDIUM"] == 0 || dealt["INSANE"] == 0 {
		t.Errorf("traces dealt by band: %v", dealt)
	}

	// Kept to the programs, every server on the way is one they open: at
	// INSANE, without a firewall program, only the relays and the staff
	// office are left between the register and the visitor.
	k := kit{reach: map[Layer]int{LayerProxy: 99, LayerPassword: 99, LayerFirewall: 0}}
	kept := 0
	for seed := range uint64(120) {
		st := boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}, kit: &k}
		if m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 7)), st, difficulties[4], ""); ok && m.Kind == MissionTraceHack {
			kept++
			for _, id := range append([]string{m.Target}, m.Route...) {
				if s, _ := env.World.ServerByID(id); !k.opens(s) {
					t.Errorf("seed %d: a kit without a firewall program traces through %s", seed, id)
				}
			}
		}
	}
	if kept == 0 {
		t.Error("a kit without a firewall program was dealt no trace at INSANE")
	}
}

// TestATracedVisitorLeavesLinesOnTheWay: the target's log holds what the
// visitor did at the moment, from the first server on their way; each server
// on the way, a line just before the one on the next, from the one after it,
// the last from the visitor's own line; and other visitors' lines from
// home lines, well away from the moment. The lines are the same every time.
func TestATracedVisitorLeavesLinesOnTheWay(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	run := mustRun(t, env, accounts[0])
	created := env.Clock.Now(env.Now())
	moment := created.Add(-3 * time.Hour).Truncate(time.Second)
	m := traceContract(run, env.Now(), moment)
	lines := func(id string) []world.LogLine {
		s, _ := env.World.ServerByID(id)
		return env.traceLines(run, []store.Mission{m}, s)
	}
	bank := lines("home-bank")
	if len(bank) != 3 || bank[0].When != moment || bank[0].Action != ActionConnect ||
		bank[1].Action != ActionRoot || bank[2].Action != ActionCopy {
		t.Fatalf("Home Bank's log holds %+v", bank)
	}
	for _, l := range bank {
		if l.From.String() != ipOf(t, env, "fort-annex") || l.When.Before(moment) || l.When.After(moment.Add(8*time.Minute)) {
			t.Errorf("Home Bank's log holds %+v", l)
		}
	}
	next := moment
	for i, hop := range []struct{ id, from string }{{"fort-annex", ipOf(t, env, "relay-3")}, {"relay-3", "198.51.100.77"}} {
		var visitor []world.LogLine
		for _, l := range lines(hop.id) {
			gap := next.Sub(l.When)
			if gap > 0 && gap <= traceRelay*time.Second {
				visitor = append(visitor, l)
				continue
			}
			if d := l.When.Sub(moment); d > -traceNoise && d < traceNoise {
				t.Errorf("%s holds a line of somebody else's %v from the moment", hop.id, d)
			}
			if l.When.After(created) {
				t.Errorf("%s holds a line written %v after the contract came", hop.id, l.When.Sub(created))
			}
			if _, answers := env.World.ServerByIP(l.From); answers {
				t.Errorf("%s holds a line of somebody else's from a server: %+v", hop.id, l)
			}
		}
		if len(visitor) != 1 || visitor[0].Action != ActionRelay || visitor[0].From.String() != hop.from {
			t.Fatalf("hop %d, %s: the visitor's lines are %+v", i+1, hop.id, visitor)
		}
		if others := len(lines(hop.id)) - 1; others < 2 || others > 3 {
			t.Errorf("%s holds %d lines of other visitors", hop.id, others)
		}
		next = visitor[0].When
	}
	if again := lines("relay-3"); !slices.Equal(again, lines("relay-3")) {
		t.Error("the lines change from one reading to the next")
	}

	// Over many contracts, no other visitor's line comes within the distance
	// of the moment, nor after the contract came; and they come after the
	// visitor as well as before, so that the visitor's line is not simply the
	// last.
	relay, _ := env.World.ServerByID("relay-3")
	after := 0
	for k := range 300 {
		at := moment.Add(-time.Duration(k) * 7 * time.Minute)
		c := traceContract(run, env.Now(), at)
		for _, l := range env.traceLines(run, []store.Mission{c}, relay) {
			gap := at.Sub(l.When)
			if gap > 0 && gap <= time.Duration(len(c.Route)*traceRelay)*time.Second && l.Action == ActionRelay {
				continue // the visitor's own
			}
			if d := l.When.Sub(at); (d > -traceNoise && d < traceNoise) || l.When.After(created) {
				t.Fatalf("contract %d: somebody else's line %v from the moment, %v after the contract came", k, d, l.When.Sub(created))
			}
			if l.When.After(at) {
				after++
			}
		}
	}
	if after == 0 {
		t.Error("no other visitor came after a traced one")
	}

	// A contract's line never takes a second already written on the server,
	// by an earlier contract or by the catalogue: each keeps its place.
	bankServer, _ := env.World.ServerByID("home-bank")
	thrice := env.traceLines(run, []store.Mission{m, m, m}, bankServer)
	if len(thrice) != 9 || thrice[3].When != moment.Add(time.Second) || thrice[6].When != moment.Add(2*time.Second) {
		t.Errorf("three contracts at one moment wrote %+v", thrice)
	}
	w := editorWorld(t)
	fort, _ := w.ServerByID("fort-main")
	env.World = w
	written := time.Date(2048, 12, 28, 3, 12, 0, 0, time.UTC) // a line of the catalogue's
	c := traceContract(run, env.Now(), written)
	c.Target, c.Route = "fort-main", []string{"relay-1"}
	if got := env.traceLines(run, []store.Mission{c}, fort); len(got) == 0 || got[0].When != written.Add(time.Second) {
		t.Errorf("a contract wrote over the catalogue's line: %+v", got)
	}
}

// TestAHomeLineIsNoServer: the address a traced visitor came from in the end,
// like any other visitor's own line, is one no server answers on.
func TestAHomeLineIsNoServer(t *testing.T) {
	env, _, _ := engineEnv(t, "agent")
	dice := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		if ip := env.homeLine(dice); slices.ContainsFunc(env.World.Servers, func(s *world.Server) bool { return s.IP == ip }) {
			t.Fatalf("a home line at %s, where a server answers", ip)
		}
	}
}

// TestTracesAreDealtBesideOtherWork: where a band holds nothing but a bank's
// accounts, or a key to deliver, and the server that may be traced from or
// taken down, every kind of that work is dealt.
func TestTracesAreDealtBesideOtherWork(t *testing.T) {
	deal := func(w *world.World, keep ...string) map[string]int {
		t.Helper()
		env, _, accounts := engineEnvIn(t, w, "agent")
		run := mustRun(t, env, accounts[0])
		kinds := map[string]int{}
		for seed := range uint64(80) {
			st := boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}}
			for _, s := range w.Servers {
				st.taken[s.ID] = !slices.Contains(keep, s.ID)
			}
			if m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 3)), st, difficulties[1], ""); ok {
				kinds[m.Kind]++
			}
		}
		return kinds
	}
	// Savings Bank in the EASY band, nothing sensitive on it.
	banked := bankWorldWith(t, func(s string) string {
		return strings.Replace(strings.Replace(s, "security: 2", "security: 3", 1), "sensitive: true, ", "", 1)
	})
	if kinds := deal(banked, "savings-main"); len(kinds) != 3 || kinds[MissionBankHack] == 0 || kinds[MissionTraceHack] == 0 ||
		kinds[MissionShutdown] == 0 {
		t.Errorf("a band of a bank, a trace and a shutdown dealt %v", kinds)
	}
	// Ada Byrne's computer in the EASY band, and the annex with nothing
	// sensitive on it.
	files := keyFiles(t)
	files["orgs/home.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(string(files["orgs/home.yaml"].Data), "security: 1", "security: 3", 1))}
	files["orgs/fort.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(string(files["orgs/fort.yaml"].Data),
		`{ path: /data/clients.db, size_mb: 200000, sensitive: true,`, `{ path: /data/clients.db, size_mb: 200000,`, 1))}
	keyed, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	if kinds := deal(keyed, "home-pc", "fort-annex"); len(kinds) != 3 || kinds[MissionDeliverKey] == 0 || kinds[MissionTraceHack] == 0 ||
		kinds[MissionShutdown] == 0 {
		t.Errorf("a band of a key, a trace and a shutdown dealt %v", kinds)
	}
}

// TestATraceIsFollowedThroughTheLogs: the visitor is followed from the
// target's log, server by server, each log noting the next server's address;
// the contract is handed in with the address they came from in the end, and
// only with that one, which pays.
func TestATraceIsFollowedThroughTheLogs(t *testing.T) {
	env, e, now, p := traceSetup(t)
	ctx := context.Background()
	moment := env.Clock.Now(env.Now()).Add(-5 * time.Hour).Truncate(time.Second)
	run := mustRun(t, env, p.AccountID)
	// On Home Bank with root, before the contract comes.
	rootOn(t, env, p, "home-bank", "fort-annex", "relay-3")
	connectTo(t, env, e, now, p, "172.16.0.1")
	if err := env.Store.AddMissions(ctx, []store.Mission{traceContract(run, env.Now(), moment)}); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out,
		"Taken on: trace who broke in at "+FormatWorldTime(moment)+" on Home Bank at 172.16.0.1, for Somebody.") ||
		!strings.Contains(out, "Its log says where they came from. Follow them back to an address no server answers on, and hand that in: `mission submit 1 <address>`. A wrong one loses the contract.") {
		t.Fatalf("taking it on:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out,
		"Hand it in with the address they came from in the end: `mission submit 1 <address>`.") {
		t.Errorf("handing it in without an address:\n%s", out)
	}
	// The panel is told it is a trace, and nothing of where it ends.
	if v, err := env.RunState(ctx, p); err != nil || len(v.Contracts) == 0 {
		t.Fatalf("no contracts in the panel (%v)", err)
	} else {
		shown, _ := json.Marshal(v.Contracts)
		if !slices.ContainsFunc(v.Contracts, func(c ContractView) bool { return c.Number == 1 && c.Kind == MissionTraceHack }) ||
			strings.Contains(string(shown), "198.51.100.77") {
			t.Errorf("the panel is given %s", shown)
		}
	}
	if out := say(t, env, p, ctx, "mission submit 1 nowhere"); !strings.Contains(out, `"nowhere" is not an address.`) {
		t.Errorf("handing it in with something that is not an address:\n%s", out)
	}

	out := say(t, env, p, ctx, "log")
	if !strings.Contains(out, "CONNECT") || !strings.Contains(out, "172.16.0.10") ||
		strings.Count(out, "You note the address of Fort Holdings, Annex: 172.16.0.10, from its log.") != 1 {
		t.Fatalf("Home Bank's log:\n%s", out)
	}
	if !mustRun(t, env, p.AccountID).Knows("fort-annex") {
		t.Fatal("the annex's address was not noted")
	}
	if out := say(t, env, p, ctx, "log"); strings.Contains(out, "You note") {
		t.Errorf("an address noted twice:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.0.10")
	// Other contracts on the board may trace other visitors through the
	// same servers: the time tells this one's line.
	v, err := env.RunState(ctx, p)
	if err != nil || v.Target == nil {
		t.Fatalf("no log on the annex: %+v (%v)", v, err)
	}
	visitor := slices.DeleteFunc(slices.Clone(v.Target.Log), func(l LogLineView) bool {
		gap := moment.Sub(l.When)
		return l.Yours || gap <= 0 || gap > traceRelay*time.Second
	})
	if len(visitor) != 1 || visitor[0].From != "203.0.113.52" || visitor[0].Action != ActionRelay {
		t.Errorf("the annex's log has the visitor's lines %+v", visitor)
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "203.0.113.52")
	if out := say(t, env, p, ctx, "log"); !strings.Contains(out, "198.51.100.77") || strings.Contains(out, "You note") {
		t.Errorf("Test Relay Three's log:\n%s", out)
	}
	// The panel reads the same lines.
	if v, err := env.RunState(ctx, p); err != nil || v.Target == nil ||
		!slices.ContainsFunc(v.Target.Log, func(l LogLineView) bool { return l.From == "198.51.100.77" && !l.Yours }) {
		t.Errorf("the panel is not given the visitor's line: %+v (%v)", v.Target, err)
	}
	if out := say(t, env, p, ctx, "mission submit 1 198.51.100.77"); !strings.Contains(out, "Delivered. $5,000 paid") {
		t.Errorf("handing in the right address:\n%s", out)
	}
}

// TestAWrongAddressLosesTheTrace: one wrong address and the client takes the
// contract back, paying nothing; an address handed in with any other
// contract is refused, and costs it nothing.
func TestAWrongAddressLosesTheTrace(t *testing.T) {
	env, _, _, p := traceSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	steal := store.Mission{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-main", File: "/data/ledger.db",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 400, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}
	if err := env.Store.AddMissions(ctx, []store.Mission{traceContract(run, env.Now(), env.Clock.Now(env.Now()).Add(-3*time.Hour)), steal}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	say(t, env, p, ctx, "mission accept 2")
	if out := say(t, env, p, ctx, "mission abandon 1 198.51.100.77"); !strings.Contains(out, "Usage: mission accept <#>, mission submit <#> [<address>]") {
		t.Errorf("an address with dropping a contract:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission submit 2 198.51.100.77"); !strings.Contains(out,
		"Only a contract to trace somebody is handed in with an address: `mission submit 2`.") {
		t.Errorf("an address with a theft:\n%s", out)
	}
	before := balance(mustRun(t, env, p.AccountID))
	// The steal is done, and earns the run a name to lose.
	if err := env.Store.CompleteMission(ctx, run.ID, mustMission(t, env, run.ID, 1).ID, 0, store.Repute{Reputation: 6}); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission submit 1 198.51.100.78"); !strings.Contains(out,
		"Nobody came from 198.51.100.78 that night. The client takes the contract back. Your reputation falls by 4, to 2.") {
		t.Errorf("handing in a wrong address:\n%s", out)
	}
	if got := mustRun(t, env, p.AccountID).Reputation; got != 2 {
		t.Errorf("after a wrong address the reputation is %d, want 2", got)
	}
	missions, _ := env.Store.MissionsOfRun(ctx, run.ID)
	if missions[0].State != store.MissionFailed || missions[1].State != store.MissionDone {
		t.Errorf("after a wrong address the contracts are %s and %s", missions[0].State, missions[1].State)
	}
	if out := say(t, env, p, ctx, "mission submit 1 198.51.100.77"); !strings.Contains(out, "That contract is not one of yours.") {
		t.Errorf("the right address after a wrong one:\n%s", out)
	}
	if got := balance(mustRun(t, env, p.AccountID)); got != before {
		t.Errorf("a lost trace paid $%d", got-before)
	}
}

// TestRootNotesWhatTheLogNames: winning root makes the log the player's to
// read, and the servers its lines came from are noted at once; coming back
// with root held notes them too.
func TestRootNotesWhatTheLogNames(t *testing.T) {
	env, e, now, p := traceSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	// Somebody broke into Test Relay Three, coming from the annex.
	m := traceContract(run, env.Now(), env.Clock.Now(env.Now()).Add(-4*time.Hour))
	m.Target, m.Route = "relay-3", []string{"fort-annex"}
	if err := env.Store.AddMissions(ctx, []store.Mission{m}); err != nil {
		t.Fatal(err)
	}
	relay, _ := env.World.ServerByID("relay-3")
	breaker, _ := env.World.SoftwareByID("pass_breaker")
	if _, err := e.Connect(p.AccountID, relay, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	if _, err := e.StartTool(p.AccountID, run, breaker, 1); err != nil {
		t.Fatal(err)
	}
	tickFor(env, e, now, 5*time.Second)
	if !e.Connection(p.AccountID).Root {
		t.Fatal("no root after the program had had its time")
	}
	if !alerted(e.out.(*recorder), p.AccountID, "You note the address of Fort Holdings, Annex: 172.16.0.10, from its log.") ||
		!mustRun(t, env, p.AccountID).Knows("fort-annex") {
		t.Error("root won did not note the annex's address")
	}

	// With root held, coming back notes what the log names as well.
	m.Target, m.Route, m.Value = "fort-main", []string{"ssn-register"}, "198.51.100.79"
	if err := env.Store.AddMissions(ctx, []store.Mission{m}); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "fort-main")
	say(t, env, p, ctx, "disconnect")
	if out := say(t, env, p, ctx, "connect 172.16.0.9"); !strings.Contains(out, "You note the address of Test Social Register: 192.0.2.80, from its log.") {
		t.Errorf("coming back with root held:\n%s", out)
	}
}

// TestATraceIsWithdrawnWithItsWay: a contract whose way runs through a
// server the catalogue no longer has is withdrawn by its client.
func TestATraceIsWithdrawnWithItsWay(t *testing.T) {
	env, _, _, p := traceSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.AddMissions(ctx, []store.Mission{traceContract(run, env.Now(), env.Clock.Now(env.Now()).Add(-3*time.Hour))}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	files := testCatalogue()
	fort := string(files["orgs/fort.yaml"].Data)
	cut := strings.Index(fort, "  - id: fort-annex")
	if cut < 0 {
		t.Fatal("the test catalogue's Fort Holdings has no annex")
	}
	files["orgs/fort.yaml"] = &fstest.MapFile{Data: []byte(fort[:cut])}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	env.World = w
	if out := say(t, env, p, ctx, "mission submit 1 198.51.100.77"); !strings.Contains(out,
		"The client withdrew it: the way the visitor came is not there any more.") {
		t.Errorf("handing in a trace whose way is gone:\n%s", out)
	}
}

// TestTraceWorkAsksForTheWholeWay: the safety net counts a trace as work the
// player can do only with the programs to open every server on the way.
func TestTraceWorkAsksForTheWholeWay(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	run := mustRun(t, env, accounts[0])
	// Somebody broke into Test Relay One, which a password program opens,
	// coming through the annex, which has a firewall.
	offer := traceContract(run, env.Now(), env.Clock.Now(env.Now()).Add(-3*time.Hour))
	offer.Target = "relay-1"
	k := kit{reach: map[Layer]int{LayerFirewall: 99, LayerPassword: 99}}
	if !env.workable(run, k, offer) {
		t.Error("a kit that opens every server on the way is not enough for the trace")
	}
	k.reach[LayerFirewall] = 0
	if env.workable(run, k, offer) {
		t.Error("a trace is workable without the programs for a server on the way")
	}
}

// traceSetup is an agent in the test world with the engine running.
func traceSetup(t *testing.T) (*Env, *Engine, *time.Time, Player) {
	t.Helper()
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	return env, e, now, p
}

// mustMission is the run's contract at an index, in the order they are
// numbered.
func mustMission(t *testing.T, env *Env, runID int64, i int) store.Mission {
	t.Helper()
	missions, err := env.Store.MissionsOfRun(context.Background(), runID)
	if err != nil || len(missions) <= i {
		t.Fatalf("no contract %d: %+v (%v)", i, missions, err)
	}
	return missions[i]
}
