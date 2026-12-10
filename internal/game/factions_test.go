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
