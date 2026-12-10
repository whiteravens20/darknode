// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"maps"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// factionWorld is the test world with factions: Fort Holdings and the Home
// Bank are corporations; the Social Register, the City Police and a
// government office the government's; and a college the universities'.
func factionWorld(t *testing.T) *world.World {
	t.Helper()
	files := testCatalogue()
	for file, faction := range map[string]string{
		"orgs/fort.yaml": "CORPORATE", "orgs/bank.yaml": "CORPORATE", "orgs/ssn.yaml": "GOVERNMENT",
	} {
		data := string(files[file].Data)
		at := strings.Index(data, "\ntype: ")
		end := at + 1 + strings.Index(data[at+1:], "\n")
		files[file].Data = []byte(data[:end] + "\nfaction: " + faction + data[end:])
	}
	files["orgs/police.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(cityPolice,
		"type: CRIMINAL_DATABASE\n", "type: CRIMINAL_DATABASE\nfaction: GOVERNMENT\n", 1))}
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
