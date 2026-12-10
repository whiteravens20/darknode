// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// factionWorld is the test world with factions: Fort Holdings and the Home
// Bank are corporations; the Social Register, the City Police and a
// government office the government's; and a college the universities'. The
// shop sells processors and memory, and a second Decrypter.
func factionWorld(t *testing.T) *world.World {
	t.Helper()
	files := testCatalogue()
	for file, faction := range map[string]string{"orgs/fort.yaml": "CORPORATE", "orgs/bank.yaml": "CORPORATE"} {
		data := string(files[file].Data)
		at := strings.Index(data, "\ntype: ")
		end := at + 1 + strings.Index(data[at+1:], "\n")
		files[file].Data = []byte(data[:end] + "\nfaction: " + faction + data[end:])
	}
	files["orgs/police.yaml"] = &fstest.MapFile{Data: []byte(cityPolice)}
	files["hardware.yaml"] = &fstest.MapFile{Data: []byte(`
cpu:
  - { mhz: 3000, price: 4000 }
  - { mhz: 4000, price: 9000 }
ram:
  - { mb: 8192, price: 6000 }
`)}
	const decrypterV1 = "    versions: [{ version: 1, price: 3000, size_mb: 3, cpu_mhz: 3000, ram_mb: 8192 }]\n"
	sw := string(files["software.yaml"].Data)
	if !strings.Contains(sw, decrypterV1) {
		t.Fatal("the test world's Decrypter is not where the faction world looks for it")
	}
	files["software.yaml"].Data = []byte(strings.Replace(sw, decrypterV1, `    versions:
      - { version: 1, price: 3000, size_mb: 3, cpu_mhz: 3000, ram_mb: 8192 }
      - { version: 2, price: 6000, size_mb: 3, cpu_mhz: 3000, ram_mb: 8192, gives: a second version }
`, 1))
	files["orgs/office.yaml"] = &fstest.MapFile{Data: []byte(`
id: office
name: Test Office
type: GOVERNMENT
faction: GOVERNMENT
location: { x: 60, y: 80 }
servers:
  - id: office-main
    name: Test Office
    ip: 172.16.0.40
    security: 6
`)}
	files["orgs/college.yaml"] = &fstest.MapFile{Data: []byte(`
id: college
name: Test College
type: UNIVERSITY
faction: ACADEMIC
location: { x: 20, y: 30 }
servers:
  - id: college-main
    name: Test College
    ip: 172.16.0.30
    security: 2
`)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// TestWorkMovesHowFactionsSeeTheAgent: a contract done costs the agent with
// the faction of the kind of server it was against, and pleases another,
// and its client's faction thinks better of them; a client of no faction,
// or one who gave no name, moves nothing.
func TestWorkMovesHowFactionsSeeTheAgent(t *testing.T) {
	env := &Env{World: factionWorld(t)}
	for _, c := range []struct {
		target, client string
		want           map[string]int
	}{
		{"fort-main", "Home Bank", map[string]int{"CORPORATE": 2, "UNDERGROUND": 2}},
		{"home-bank", "Test Social Register", map[string]int{"CORPORATE": -2, "GOVERNMENT": 3}},
		{"ssn-register", "Test Carrier", map[string]int{"GOVERNMENT": -5, "UNDERGROUND": 3}},
		{"office-main", "Test College", map[string]int{"GOVERNMENT": -5, "UNDERGROUND": 3, "ACADEMIC": 5}},
		{"police-records", "City Police", map[string]int{"UNDERGROUND": 3}},
		{"college-main", "Fort Holdings", map[string]int{"ACADEMIC": -3, "CORPORATE": 5}},
		{"relay-1", "a client who did not give a name", map[string]int{}},
	} {
		got := env.contractMoves(store.Mission{Target: c.target, Client: c.client})
		if !maps.Equal(got, c.want) {
			t.Errorf("against %s for %s: %v, want %v", c.target, c.client, got, c.want)
		}
	}
}

// TestRelationsFollowTheView: what a faction's view comes to, at the edges
// of each band.
func TestRelationsFollowTheView(t *testing.T) {
	for view, want := range map[int]relation{
		-100: hostile, -21: hostile, -20: neutral, 0: neutral, 20: neutral,
		21: friendly, 50: friendly, 51: allied, 100: allied,
	} {
		if got := relationOf(view); got != want {
			t.Errorf("a view of %d is %s, want %s", view, got, want)
		}
	}
}

// TestAContractDoneMovesTheFactions: handing a contract in moves how the
// factions see the run, says how, and keeps each view within its bounds.
func TestAContractDoneMovesTheFactions(t *testing.T) {
	env, _, accounts := engineEnvIn(t, factionWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	run := mustRun(t, env, p.AccountID)
	trace := traceContract(run, env.Now(), env.Clock.Now(env.Now()).Add(-3*time.Hour))
	trace.Client = "Test Social Register"
	if err := env.Store.AddMissions(ctx, []store.Mission{trace}); err != nil {
		t.Fatal(err)
	}
	// The corporations can hardly think less of the agent.
	favour(t, env, p.AccountID, store.Repute{Factions: map[string]int{"CORPORATE": -99}})
	say(t, env, p, ctx, "mission accept 1")
	out := say(t, env, p, ctx, "mission submit 1 198.51.100.77")
	if !strings.Contains(out, "Delivered. $5,000 paid") || !strings.Contains(out, "Standing: Corporate -1, to -100; Government +3, to 3.") {
		t.Errorf("handing the trace in:\n%s", out)
	}
	if got := mustRun(t, env, p.AccountID).Factions; !maps.Equal(got, map[string]int{"CORPORATE": -100, "GOVERNMENT": 3}) {
		t.Errorf("after the contract the factions see the run as %v", got)
	}
}

// TestAHostileFactionKeepsItsHarderWork: a faction hostile to the agent
// gives them no work from MEDIUM up — kept from the board, refused when
// asked for, and said on the board — while its work below MEDIUM stays, the
// way back; once it is no longer hostile, its offers are back.
func TestAHostileFactionKeepsItsHarderWork(t *testing.T) {
	env, _, accounts := engineEnvIn(t, factionWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	run := mustRun(t, env, p.AccountID)
	offer := func(client, band string, reward int64) store.Mission {
		return store.Mission{
			RunID: run.ID, Kind: MissionSteal, Target: "fort-annex", File: "/data/clients.db",
			Client: client, Difficulty: band, Reward: reward, ReputationGain: 1,
			State: store.MissionAvailable, CreatedAt: env.Now(),
		}
	}
	if err := env.Store.AddMissions(ctx, []store.Mission{
		offer("Test Office", "MEDIUM", 7000),
		offer("Test Office", "EASY", 2000),
		offer("Home Bank", "HARD", 9000),
		offer("Test College", "MEDIUM", 4000),
	}); err != nil {
		t.Fatal(err)
	}
	favour(t, env, p.AccountID, store.Repute{Factions: map[string]int{"GOVERNMENT": -25}})
	shown := func() []int {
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
		var out []int
		for _, v := range views {
			if v.Number <= 4 {
				out = append(out, v.Number)
			}
		}
		return out
	}
	if got := shown(); !slices.Equal(got, []int{2, 3, 4}) {
		t.Fatalf("with the government hostile the board shows %v, want #2, #3 and #4", got)
	}
	if v, err := env.RunState(ctx, p); err != nil || v.FactionKept != 1 {
		t.Errorf("the panel is told of %+v offers kept by a faction (%v), want 1", v.FactionKept, err)
	}
	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "Test Office gives you no work from MEDIUM up while Government is hostile to you.") {
		t.Errorf("taking on the hostile faction's MEDIUM work:\n%s", out)
	}
	if out := say(t, env, p, ctx, "missions"); !strings.Contains(out,
		"Government is hostile to you: it gives you no work from MEDIUM up (1 offer kept from you), and its work below that is the way back.") {
		t.Errorf("the board does not say what the hostile faction keeps:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission accept 2"); !strings.Contains(out, "on delivery") {
		t.Errorf("taking on the hostile faction's EASY work:\n%s", out)
	}

	// Back to neutral: the work is offered again, and nothing is said.
	favour(t, env, p.AccountID, store.Repute{Factions: map[string]int{"GOVERNMENT": 5}})
	if got := shown(); !slices.Equal(got, []int{1, 3, 4, 2}) {
		t.Errorf("with the government neutral the board shows %v, want #1, #3, #4 on offer and #2 taken", got)
	}
	if out := say(t, env, p, ctx, "missions"); strings.Contains(out, "hostile") {
		t.Errorf("the board still speaks of a hostile faction:\n%s", out)
	}
}

// TestAHostileFactionAndTheRecordKeepOffersOfTheirOwn: a hostile faction's
// offers are kept first; an entry on the record then keeps the state's
// offers, and the best paid from MEDIUM up of what is left, so that an entry
// always costs an offer of its own.
func TestAHostileFactionAndTheRecordKeepOffersOfTheirOwn(t *testing.T) {
	env := &Env{World: factionWorld(t)}
	run := &store.Run{Factions: map[string]int{"CORPORATE": -21, "GOVERNMENT": -20}}
	offer := func(client, band string, reward int64) store.Mission {
		return store.Mission{Client: client, Difficulty: band, Reward: reward, State: store.MissionAvailable}
	}
	missions := []store.Mission{
		offer("Home Bank", "INSANE", 25000),
		offer("Home Bank", "EASY", 2000),
		offer("Test Office", "MEDIUM", 6000),
		offer("Test College", "HARD", 9000),
		offer("a client who did not give a name", "MEDIUM", 5000),
		{Client: "Home Bank", Difficulty: "HARD", Reward: 12000, State: store.MissionAccepted},
	}
	for entries, want := range map[int][]hold{
		0: {heldByFaction, offered, offered, offered, offered, offered},
		1: {heldByFaction, offered, heldByRecord, heldByRecord, offered, offered},
		2: {heldByFaction, offered, heldByRecord, heldByRecord, heldByRecord, offered},
	} {
		if got := env.holds(run, missions, entries); !slices.Equal(got, want) {
			t.Errorf("with %d entries: %v, want %v", entries, got, want)
		}
	}
}

// TestAHostileAgentIsDealtWorkTheyCanTake: when everything on the board is
// kept from an agent by a hostile faction, the board deals them the way back:
// work below MEDIUM, from a client of that faction.
func TestAHostileAgentIsDealtWorkTheyCanTake(t *testing.T) {
	env, _, accounts := engineEnvIn(t, factionWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	run := mustRun(t, env, p.AccountID)
	favour(t, env, p.AccountID, store.Repute{Reputation: 8, Factions: map[string]int{"GOVERNMENT": -30}})
	var full []store.Mission
	for range MaxAvailable {
		full = append(full, store.Mission{
			RunID: run.ID, Kind: MissionSteal, Target: "fort-annex", File: "/data/clients.db", Client: "Test Office",
			Difficulty: "MEDIUM", Reward: 5000, ReputationRequired: 3, State: store.MissionAvailable, CreatedAt: env.Now(),
		})
	}
	if err := env.Store.AddMissions(ctx, full); err != nil {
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
		t.Fatalf("the board offers %+v, want the one contract dealt for an agent the government is hostile to", views)
	}
	if m := missions[views[0].Number-1]; highBand(m.Difficulty) || env.clientFaction(m.Client) != world.FactionGovernment {
		t.Errorf("the contract dealt is %s work for %s, want the government's work below MEDIUM", m.Difficulty, m.Client)
	}
}

// TestAWayBackOnOfferIsEnough: a hostile faction's work below MEDIUM already
// on offer is the way back, and the board deals nothing more for it.
func TestAWayBackOnOfferIsEnough(t *testing.T) {
	env, _, accounts := engineEnvIn(t, factionWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	run := mustRun(t, env, p.AccountID)
	favour(t, env, p.AccountID, store.Repute{Reputation: 8, Factions: map[string]int{"GOVERNMENT": -30}})
	board := []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-annex", File: "/data/clients.db", Client: "Test Office",
		Difficulty: "EASY", Reward: 2000, ReputationRequired: 3, State: store.MissionAvailable, CreatedAt: env.Now(),
	}}
	for range MaxAvailable - 1 {
		board = append(board, store.Mission{
			RunID: run.ID, Kind: MissionSteal, Target: "fort-annex", File: "/data/clients.db", Client: "Test Office",
			Difficulty: "MEDIUM", Reward: 5000, ReputationRequired: 3, State: store.MissionAvailable, CreatedAt: env.Now(),
		})
	}
	if err := env.Store.AddMissions(ctx, board); err != nil {
		t.Fatal(err)
	}
	before, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "missions")
	if after, err := env.Store.MissionsOfRun(ctx, run.ID); err != nil || len(after) != len(before) {
		t.Errorf("with the way back on offer the board went from %d contracts to %d (%v)", len(before), len(after), err)
	}
}

// TestTheStatesWayBackStartsWithACleanRecord: with an entry standing on the
// agent's record the state offers them nothing, so no way back into a
// hostile government's favour is dealt: a board the record keeps whole from
// them gets the one clean contract, and nothing for the state.
func TestTheStatesWayBackStartsWithACleanRecord(t *testing.T) {
	env, _, _, p := bookingSetup(t)
	ctx := context.Background()
	favour(t, env, p.AccountID, store.Repute{Reputation: 8, Factions: map[string]int{"GOVERNMENT": -30}})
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
	if _, _, err := env.book(ctx, run, fort, 0); err != nil {
		t.Fatal(err)
	}
	before, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "missions")
	after, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("the board went from %d contracts to %d, want the one clean contract dealt", len(before), len(after))
	}
	if m := after[len(after)-1]; env.stateClient(m.Client) || highBand(m.Difficulty) {
		t.Errorf("the contract dealt is %s work for %s", m.Difficulty, m.Client)
	}
}

// TestTheWayBackIsTheHostileFactionsWork: the way back dealt for hostile
// universities is work for a university, however few of them there are.
func TestTheWayBackIsTheHostileFactionsWork(t *testing.T) {
	env, _, accounts := engineEnvIn(t, factionWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	run := mustRun(t, env, p.AccountID)
	favour(t, env, p.AccountID, store.Repute{Reputation: 8, Factions: map[string]int{"ACADEMIC": -30}})
	var full []store.Mission
	for range MaxAvailable {
		full = append(full, store.Mission{
			RunID: run.ID, Kind: MissionSteal, Target: "fort-annex", File: "/data/clients.db", Client: "Test College",
			Difficulty: "MEDIUM", Reward: 5000, ReputationRequired: 3, State: store.MissionAvailable, CreatedAt: env.Now(),
		})
	}
	if err := env.Store.AddMissions(ctx, full); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "missions")
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m := missions[len(missions)-1]; m.Client != "Test College" || highBand(m.Difficulty) {
		t.Errorf("the way back dealt is %s work for %s, want the college's below MEDIUM", m.Difficulty, m.Client)
	}
}

// TestTheRecordCountsWhatItKeepsAlone: with a hostile faction and an entry
// on the record, the record's part of the panel counts the offers the record
// keeps, not the ones the faction does.
func TestTheRecordCountsWhatItKeepsAlone(t *testing.T) {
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
		offer("Test Social Register", "MEDIUM", 9000),
		offer("City Police", "EASY", 2000),
		offer("Home Bank", "MEDIUM", 7000),
		offer("Home Bank", "TRIVIAL", 800),
	}); err != nil {
		t.Fatal(err)
	}
	fort, _ := env.World.ServerByID("fort-main")
	if _, _, err := env.book(ctx, run, fort, 0); err != nil {
		t.Fatal(err)
	}
	favour(t, env, p.AccountID, store.Repute{Factions: map[string]int{"GOVERNMENT": -25}})
	run = mustRun(t, env, p.AccountID)
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := env.holds(run, missions, 1)[:4]; !slices.Equal(got, []hold{heldByFaction, heldByRecord, heldByRecord, offered}) {
		t.Fatalf("the offers are held %v", got)
	}
	v, err := env.ownRecordView(ctx, run, missions)
	if err != nil || v == nil || v.Kept != 2 {
		t.Errorf("the record's part of the panel is %+v (%v), want 2 offers kept by it", v, err)
	}
}

// TestTheGovernmentPacesItsOwnServers: on the state's own servers, how the
// government sees the agent sets how fast a trace runs — faster when it is
// hostile, slower when it is friendly, slower still when allied — and how
// soon a break-in there is noticed; elsewhere, and while it is neutral,
// nothing changes.
func TestTheGovernmentPacesItsOwnServers(t *testing.T) {
	w := factionWorld(t)
	ssn, _ := w.ServerByID("ssn-register")
	fort, _ := w.ServerByID("fort-main")
	for view, want := range map[int]struct {
		pace  float64
		start int64
	}{
		-21: {1.3, 8}, -20: {1, 12}, 20: {1, 12}, 21: {0.8, 14}, 51: {0.6, 17},
	} {
		run := &store.Run{Factions: map[string]int{"GOVERNMENT": view}}
		if got := statePace(run, ssn); got != want.pace {
			t.Errorf("with the government at %d a trace on the register runs at %v, want %v", view, got, want.pace)
		}
		if got := stateStart(run, ssn, 12); got != want.start {
			t.Errorf("with the government at %d the register notices after %d, want %d", view, got, want.start)
		}
		if got := statePace(run, fort); got != 1 {
			t.Errorf("with the government at %d a trace at a corporation runs at %v", view, got)
		}
		if got := stateStart(run, fort, 40); got != 40 {
			t.Errorf("with the government at %d a corporation notices after %d", view, got)
		}
	}
}

// TestAHostileGovernmentTracesFasterAndLooksSooner: a trace armed on the
// state's own server against an agent the government is hostile to runs 1.3
// times as fast as against one it is neutral to, and the break-in is looked
// into after 70% of the time.
func TestAHostileGovernmentTracesFasterAndLooksSooner(t *testing.T) {
	env, now, accounts := engineEnvIn(t, factionWorld(t), "calm", "wanted")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	favour(t, env, accounts[1], store.Repute{Factions: map[string]int{"GOVERNMENT": -25}})
	ssn, _ := env.World.ServerByID("ssn-register")
	rates := make([]float64, 2)
	for i, account := range accounts {
		p := Player{AccountID: account, Username: []string{"calm", "wanted"}[i]}
		run := mustRun(t, env, account)
		if err := env.Store.LearnServer(ctx, run.ID, ssn.ID); err != nil {
			t.Fatal(err)
		}
		e.Join(account)
		connectTo(t, env, e, now, p, ssn.IP.String())
		e.ArmTrace(account, mustRun(t, env, account))
		if tr, _ := e.Trace(account); tr == nil {
			t.Fatalf("%s: no trace armed", p.Username)
		}
		tr, _ := e.Trace(account)
		rates[i] = tr.rate

		if err := env.Store.AddLogs(ctx, run.ID, []store.LogEntry{{
			Server: ssn.ID, WorldTime: env.Clock.Now(env.Now()), Action: ActionCopy, Severity: 2,
		}}); err != nil {
			t.Fatal(err)
		}
		if opened, err := env.OpenInvestigation(ctx, mustRun(t, env, account), ssn, nil); err != nil || !opened {
			t.Fatalf("%s: no investigation (%v)", p.Username, err)
		}
	}
	if want := rates[0] * 1.3; rates[1] != want {
		t.Errorf("the hostile government's trace runs at %v, want %v", rates[1], want)
	}
	for i, want := range []int64{12, 8} {
		run := mustRun(t, env, accounts[i])
		walks, err := env.Store.InvestigationsOfRun(ctx, run.ID)
		if err != nil || len(walks) != 1 {
			t.Fatalf("walks: %+v (%v)", walks, err)
		}
		if got := walks[0].Due - run.ExposureSeconds; got != want {
			t.Errorf("run %d is looked into after %d, want %d", i, got, want)
		}
	}
}

// TestTheFactionsSetThePrices: hostile corporations make the shop dearer by
// a tenth, rounded up, whatever pays; friendly and allied ones take a tenth
// and a fifth off what is paid clean; friendly and allied universities take
// a fifth off their research paid clean, the better of the two discounts
// counting; and an ally of the universities is given one research program,
// once.
func TestTheFactionsSetThePrices(t *testing.T) {
	for _, c := range []struct {
		name                string
		corporate, academic int
		taken, research     bool
		list                int64
		want                store.Price
		clean               int64
	}{
		{"neutral", 0, 0, false, false, 3000, store.Price{List: 3000}, 0},
		{"friendly corporations", 21, 0, false, false, 3000, store.Price{List: 3000, CleanOff: 10}, 2700},
		{"allied corporations", 51, 0, false, false, 3000, store.Price{List: 3000, CleanOff: 20}, 2400},
		{"hostile corporations", -21, 0, false, false, 3001, store.Price{List: 3302}, 0},
		{"friendly universities, research", 0, 21, false, true, 3000, store.Price{List: 3000, CleanOff: 20}, 2400},
		{"friendly universities, not research", 0, 21, false, false, 3000, store.Price{List: 3000}, 0},
		{"friendly with both, research", 21, 21, false, true, 3000, store.Price{List: 3000, CleanOff: 20}, 2400},
		{"allied universities, research", 0, 51, false, true, 3000, store.Price{List: 3000, CleanOff: 20, Gift: true}, 2400},
		{"allied universities, research past the next version", 0, 51, false, true, 3000, store.Price{List: 3000, CleanOff: 20}, 2400},
		{"allied universities, the gift taken", 0, 51, true, true, 3000, store.Price{List: 3000, CleanOff: 20}, 2400},
		{"hostile corporations, friendly universities, research", -21, 21, false, true, 3000, store.Price{List: 3300, CleanOff: 20}, 2640},
	} {
		run := &store.Run{Factions: map[string]int{"CORPORATE": c.corporate, "ACADEMIC": c.academic}, GiftTaken: c.taken}
		got := priceOf(run, c.list, c.research, !strings.HasSuffix(c.name, "past the next version"))
		if got.Price != c.want || got.Clean != c.clean {
			t.Errorf("%s: %+v, clean %d, want %+v, clean %d", c.name, got.Price, got.Clean, c.want, c.clean)
		}
	}
}

// TestAnAllyOfTheUniversitiesIsGivenResearch: the shop lists the next
// version of a research program free for an ally of the universities, and
// only that one, and gives it, once; after that the research is a fifth
// cheaper paid clean, and the shop and the panel say so.
func TestAnAllyOfTheUniversitiesIsGivenResearch(t *testing.T) {
	env, _, accounts := engineEnvIn(t, factionWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	favour(t, env, p.AccountID, store.Repute{Factions: map[string]int{"ACADEMIC": 55}})
	holding(t, env, p, 10000, 0)

	out := say(t, env, p, ctx, "shop")
	if !strings.Contains(out, "v1 free, as the one gift") || !strings.Contains(out, "v2 $6,000 ($4,800 clean)") ||
		!strings.Contains(out, "Free: the universities give an ally one research program, once.") {
		t.Errorf("the shop before the gift:\n%s", out)
	}
	if v := shopItem(t, env, p, "decrypter"); len(v.ForSale) != 2 || !v.ForSale[0].Free || v.ForSale[1].Free {
		t.Errorf("the panel sells the Decrypter as %+v, want the first version alone free", v.ForSale)
	}
	if out := say(t, env, p, ctx, "shop buy decrypter"); !strings.Contains(out,
		"Decrypter v1 installed, free: the universities give an ally one research program, once. $10,000 left.") {
		t.Errorf("taking the gift:\n%s", out)
	}
	if !mustRun(t, env, p.AccountID).GiftTaken {
		t.Error("the run has not had the gift")
	}
	if v := shopItem(t, env, p, "decrypter"); len(v.ForSale) != 1 || v.ForSale[0] != (PriceView{
		Version: 2, Price: 6000, Clean: 4800, About: "a second version · needs a 3.0 GHz processor and 8 GB of memory",
	}) {
		t.Errorf("the panel sells the second Decrypter as %+v", v.ForSale)
	}
	if out := say(t, env, p, ctx, "shop"); !strings.Contains(out, "v2 $6,000 ($4,800 clean)") || !strings.Contains(out, "20% off paid clean: Academic is allied.") ||
		strings.Contains(out, "gift") {
		t.Errorf("the shop after the gift:\n%s", out)
	}
	out = say(t, env, p, ctx, "shop buy decrypter")
	if !strings.Contains(out, "Decrypter v2 installed. $5,200 left.") || !strings.Contains(out, "20% off paid clean: Academic is allied.") {
		t.Errorf("buying the second Decrypter:\n%s", out)
	}
}

// TestFriendlyCorporationsDiscountCleanMoneyAlone: what clean money pays for
// is a tenth cheaper with friendly corporations; dirty money pays the list
// price for the rest.
func TestFriendlyCorporationsDiscountCleanMoneyAlone(t *testing.T) {
	env, _, accounts := engineEnvIn(t, factionWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	favour(t, env, p.AccountID, store.Repute{Factions: map[string]int{"CORPORATE": 30}})
	holding(t, env, p, 1000, 10000)

	out := say(t, env, p, ctx, "shop buy pass_breaker")
	if !strings.Contains(out, "PassBreaker v2 installed.") || !strings.Contains(out, "10% off paid clean: Corporate is friendly.") {
		t.Errorf("buying with both:\n%s", out)
	}
	if own := ownAccount(mustRun(t, env, p.AccountID)); own.Clean != 0 || own.Dirty != 10000-1889 {
		t.Errorf("after paying $1,000 clean for $1,111 of the price and the rest dirty, the account holds %+v", own)
	}
	// With no clean money nothing is taken off, and nothing is said of it.
	out = say(t, env, p, ctx, "shop buy informant")
	if !strings.Contains(out, "Informant v1 installed.") || strings.Contains(out, "off paid clean") {
		t.Errorf("buying with dirty money alone:\n%s", out)
	}
	if own := ownAccount(mustRun(t, env, p.AccountID)); own.Dirty != 10000-1889-2500 {
		t.Errorf("after paying $2,500 dirty the account holds %+v", own)
	}
}

// TestHostileCorporationsMakeTheShopDearer: with the corporations hostile a
// part costs a tenth more, whatever pays, and the shop says why.
func TestHostileCorporationsMakeTheShopDearer(t *testing.T) {
	env, _, accounts := engineEnvIn(t, factionWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	favour(t, env, p.AccountID, store.Repute{Factions: map[string]int{"CORPORATE": -30}})
	holding(t, env, p, 4399, 0)

	if out := say(t, env, p, ctx, "shop buy cpu"); !strings.Contains(out, "A 3.0 GHz processor costs $4,400 and you have $4,399.") {
		t.Errorf("short of the dearer price:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop"); !strings.Contains(out, "3.0 GHz $4,400") || !strings.Contains(out, "10% more: Corporate is hostile to you.") {
		t.Errorf("the shop with the corporations hostile:\n%s", out)
	}
	if v := env.upgradeViews(mustRun(t, env, p.AccountID)).CPU; len(v) == 0 || v[0] != (PartView{Size: 3000, Price: 4400}) {
		t.Errorf("the panel sells processors as %+v", v)
	}
	holding(t, env, p, 4400, 0)
	out := say(t, env, p, ctx, "shop buy cpu")
	if !strings.Contains(out, "A 3.0 GHz processor is in your gateway. $0 left.") || !strings.Contains(out, "10% more: Corporate is hostile to you.") {
		t.Errorf("buying at the dearer price:\n%s", out)
	}
}

// shopItem is a program as the panel's shop shows it to the player.
func shopItem(t *testing.T, env *Env, p Player, id string) ShopItemView {
	t.Helper()
	for _, v := range env.shopViews(mustRun(t, env, p.AccountID)) {
		if v.ID == id {
			return v
		}
	}
	t.Fatalf("the shop does not sell %s", id)
	return ShopItemView{}
}

// TestWhatEachFactionDoes: what a faction does to the agent, as `factions`
// and the panel say it, for every faction and what it comes to.
func TestWhatEachFactionDoes(t *testing.T) {
	for _, c := range []struct {
		faction world.Faction
		view    int
		taken   bool
		want    string
	}{
		{world.FactionCorporate, 0, false, ""},
		{world.FactionCorporate, -21, false, "no work from MEDIUM up; the shop 10% dearer"},
		{world.FactionCorporate, 21, false, "10% off in the shop, paid clean"},
		{world.FactionCorporate, 51, false, "20% off in the shop, paid clean"},
		{world.FactionGovernment, -21, false, "no work from MEDIUM up; on its servers a trace runs 30% faster, and a break-in is noticed sooner"},
		{world.FactionGovernment, 21, false, "on its servers a trace runs 20% slower, and a break-in is noticed later"},
		{world.FactionGovernment, 51, false, "on its servers a trace runs 40% slower, and a break-in is noticed later"},
		{world.FactionUnderground, -21, false, "no work from MEDIUM up"},
		{world.FactionUnderground, 51, false, ""},
		{world.FactionAcademic, -21, false, "no work from MEDIUM up"},
		{world.FactionAcademic, 21, false, "20% off Decrypter and AddressProbe, paid clean"},
		{world.FactionAcademic, 51, false, "20% off Decrypter and AddressProbe, paid clean; the next version of one of them free, once"},
		{world.FactionAcademic, 51, true, "20% off Decrypter and AddressProbe, paid clean"},
	} {
		run := &store.Run{Factions: map[string]int{string(c.faction): c.view}, GiftTaken: c.taken}
		if got := does(run, c.faction, relationOf(c.view)); got != c.want {
			t.Errorf("%s at %d: %q, want %q", c.faction, c.view, got, c.want)
		}
	}
}

// TestTheFactionsCommandSaysWhereTheAgentStands: `factions` lists the four
// factions, each with its standing, what it comes to and what it does, and
// the panel is given the same.
func TestTheFactionsCommandSaysWhereTheAgentStands(t *testing.T) {
	env, _, accounts := engineEnvIn(t, factionWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	favour(t, env, p.AccountID, store.Repute{Factions: map[string]int{"CORPORATE": 12, "GOVERNMENT": -25, "ACADEMIC": 55}})

	out := say(t, env, p, ctx, "factions")
	lines := strings.Split(out, "\n")
	for i, want := range [][]string{
		{"FACTION", "STANDING", "WHAT IT DOES"},
		{"Corporate", "+12", "neutral", "—"},
		{"Government", "-25", "hostile", "no work from MEDIUM up; on its servers a trace runs 30% faster"},
		{"Underground", " 0", "neutral", "—"},
		{"Academic", "+55", "allied", "the next version of one of them free, once"},
	} {
		for _, part := range want {
			if i >= len(lines) || !strings.Contains(lines[i], part) {
				t.Errorf("line %d does not say %q:\n%s", i, part, out)
			}
		}
	}
	if !strings.Contains(out, "Hostile below -20, friendly above 20, allied above 50.") {
		t.Errorf("`factions` does not say the bands:\n%s", out)
	}

	v, err := env.RunState(ctx, p)
	if err != nil || v == nil {
		t.Fatalf("run state: %v", err)
	}
	if len(v.Factions) != 4 || v.Factions[1] != (FactionView{
		Name: "Government", Standing: -25, Relation: "hostile",
		Does: "no work from MEDIUM up; on its servers a trace runs 30% faster, and a break-in is noticed sooner",
	}) || v.Factions[2] != (FactionView{Name: "Underground", Relation: "neutral"}) {
		t.Errorf("the panel is given %+v", v.Factions)
	}
}

// TestTheGiftIsForTheNextVersion: a version past the next one, bought
// first, is paid for, and the gift is still there for the next.
func TestTheGiftIsForTheNextVersion(t *testing.T) {
	env, _, accounts := engineEnvIn(t, factionWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	favour(t, env, p.AccountID, store.Repute{Factions: map[string]int{"ACADEMIC": 55}})
	holding(t, env, p, 10000, 0)
	if out := say(t, env, p, ctx, "shop buy decrypter 2"); !strings.Contains(out, "Decrypter v2 installed. $5,200 left.") {
		t.Errorf("buying the second Decrypter first:\n%s", out)
	}
	if mustRun(t, env, p.AccountID).GiftTaken {
		t.Error("a version past the next one took the gift")
	}
}
