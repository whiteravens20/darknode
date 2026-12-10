// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// thinKitWorld is the test world for an agent whose programs do little: they
// start with PassBreaker and FileCopier alone, the first PassBreaker reaches
// only security 1, and the second, which reaches every server, wants more
// memory than a new gateway has. Of the first band's servers with something
// to take, the practice machine is then the only one they can work on: a
// kiosk of security 2 is beyond the first PassBreaker, and Fort Holdings has
// a proxy and a firewall in the way.
func thinKitWorld(t *testing.T, alsoWithout ...string) *world.World {
	t.Helper()
	files := testCatalogue()
	replace := func(name, old, new string) {
		t.Helper()
		text := string(files[name].Data)
		if !strings.Contains(text, old) {
			t.Fatalf("the test catalogue's %s is not as this test expects", name)
		}
		files[name] = &fstest.MapFile{Data: []byte(strings.Replace(text, old, new, 1))}
	}
	for _, id := range append([]string{"firewall_bypass", "proxy_bypass", "file_shredder"}, alsoWithout...) {
		replace("world.yaml", "    - { id: "+id+", version: 1 }\n", "")
	}
	replace("software.yaml",
		"      - { version: 1, price: 1000, size_mb: 2, cpu_mhz: 0, ram_mb: 0 }\n      - { version: 2, price: 3000, size_mb: 3, cpu_mhz: 0, ram_mb: 0, gives: a second version }\n",
		"      - { version: 1, price: 1000, size_mb: 2, cpu_mhz: 0, ram_mb: 0, reach: 1 }\n      - { version: 2, price: 3000, size_mb: 3, cpu_mhz: 0, ram_mb: 8192 }\n")
	files["orgs/kiosk.yaml"] = &fstest.MapFile{Data: []byte(`
id: kiosk
name: Corner Kiosk
type: CORPORATE
location: { x: 92, y: 8 }
servers:
  - id: kiosk
    name: Corner Kiosk
    ip: 172.16.0.20
    security: 2
    files:
      - { path: /data/cards.db, size_mb: 50000, sensitive: true, content: The loyalty cards. }
`)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// offer is an offer on the board, written by hand, that a new agent's name
// is enough for.
func offer(run *store.Run, now *store.Mission, kind, target, file string) store.Mission {
	return store.Mission{
		RunID: run.ID, Kind: kind, Target: target, File: file,
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 500, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: now.CreatedAt,
	}
}

// TestTheBoardOffersWorkTheProgramsCanDo: a board full of work the player's
// name allows and their programs cannot do — the way in shut by a layer they
// have nothing for, a security beyond their version, a file they have no
// program to destroy — gets one contract they can do. A version the gateway
// cannot run counts for nothing, and an offer they cannot do does not keep
// its server from one they can.
func TestTheBoardOffersWorkTheProgramsCanDo(t *testing.T) {
	env, _, accounts := engineEnvIn(t, thinKitWorld(t), "one", "two", "three", "four", "five")
	ctx := context.Background()
	for _, account := range accounts {
		run := mustRun(t, env, account)
		if err := env.Store.InstallSoftware(ctx, run.ID, "pass_breaker", 2); err != nil {
			t.Fatal(err)
		}
		at := &store.Mission{CreatedAt: env.Now()}
		if err := env.Store.AddMissions(ctx, []store.Mission{
			offer(run, at, MissionSteal, "fort-main", "/data/ledger.db"),
			offer(run, at, MissionDestroy, "fort-main", "/data/ledger.db"),
			offer(run, at, MissionSteal, "kiosk", "/data/cards.db"),
			offer(run, at, MissionDestroy, "kiosk", "/data/cards.db"),
			offer(run, at, MissionDestroy, "practice", "/notes/plans.txt"),
			offer(run, at, MissionSteal, "fort-annex", "/data/clients.db"),
		}); err != nil {
			t.Fatal(err)
		}

		missions, _, err := env.fillBoard(ctx, mustRun(t, env, account))
		if err != nil {
			t.Fatal(err)
		}
		if len(missions) != MaxAvailable+1 {
			t.Fatalf("run %d: the board holds %d contracts, want the %d it had and one more", run.ID, len(missions), MaxAvailable)
		}
		if m := missions[MaxAvailable]; m.Target != "practice" || m.Kind != MissionSteal || m.File != "/notes/plans.txt" {
			t.Errorf("run %d: the contract dealt to a thin kit is %s %s on %s", run.ID, m.Kind, m.File, m.Target)
		}
	}
}

// TestABoardWithWorkToDoGetsNoMore: the safety net is for a board with
// nothing to do on it, and one offer that can be done is enough.
func TestABoardWithWorkToDoGetsNoMore(t *testing.T) {
	env, _, accounts := engineEnvIn(t, thinKitWorld(t), "agent")
	ctx := context.Background()
	run := mustRun(t, env, accounts[0])
	at := &store.Mission{CreatedAt: env.Now()}
	if err := env.Store.AddMissions(ctx, []store.Mission{
		offer(run, at, MissionSteal, "fort-main", "/data/ledger.db"),
		offer(run, at, MissionDestroy, "fort-main", "/data/ledger.db"),
		offer(run, at, MissionSteal, "kiosk", "/data/cards.db"),
		offer(run, at, MissionDestroy, "kiosk", "/data/cards.db"),
		offer(run, at, MissionSteal, "practice", "/notes/plans.txt"),
		offer(run, at, MissionSteal, "fort-annex", "/data/clients.db"),
	}); err != nil {
		t.Fatal(err)
	}
	missions, _, err := env.fillBoard(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) != MaxAvailable {
		t.Errorf("a full board with work to do on it was dealt %d more", len(missions)-MaxAvailable)
	}
}

// TestTheSafetyNetDealsNothingThatCannotBeDone: with nothing the programs can
// do anywhere the player may work, the safety net deals nothing rather than
// work that cannot be done — not a file there is no program to take or
// destroy, and not a server where the player already holds a contract.
func TestTheSafetyNetDealsNothingThatCannotBeDone(t *testing.T) {
	ctx := context.Background()
	unworkable := func(run *store.Run, at *store.Mission) []store.Mission {
		return []store.Mission{
			offer(run, at, MissionSteal, "fort-main", "/data/ledger.db"),
			offer(run, at, MissionDestroy, "fort-main", "/data/ledger.db"),
			offer(run, at, MissionSteal, "kiosk", "/data/cards.db"),
			offer(run, at, MissionDestroy, "kiosk", "/data/cards.db"),
			offer(run, at, MissionDestroy, "practice", "/notes/plans.txt"),
			offer(run, at, MissionSteal, "fort-annex", "/data/clients.db"),
		}
	}
	t.Run("no program to take or destroy a file", func(t *testing.T) {
		env, _, accounts := engineEnvIn(t, thinKitWorld(t, "file_copier"), "agent")
		run := mustRun(t, env, accounts[0])
		if err := env.Store.AddMissions(ctx, unworkable(run, &store.Mission{CreatedAt: env.Now()})); err != nil {
			t.Fatal(err)
		}
		missions, _, err := env.fillBoard(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(missions) - MaxAvailable; n != 0 {
			t.Errorf("a kit that can take and destroy nothing was dealt %d contract(s): %+v", n, missions[MaxAvailable:])
		}
	})
	t.Run("the one server held already", func(t *testing.T) {
		env, _, accounts := engineEnvIn(t, thinKitWorld(t), "agent")
		run := mustRun(t, env, accounts[0])
		at := &store.Mission{CreatedAt: env.Now()}
		if err := env.Store.AddMissions(ctx, append([]store.Mission{offer(run, at, MissionSteal, "practice", "/readme.txt")}, unworkable(run, at)...)); err != nil {
			t.Fatal(err)
		}
		if err := env.Store.AcceptMission(ctx, run.ID, 1, 0, env.Now(), 500); err != nil {
			t.Fatal(err)
		}
		missions, _, err := env.fillBoard(ctx, mustRun(t, env, accounts[0]))
		if err != nil {
			t.Fatal(err)
		}
		if n := len(missions) - 1 - MaxAvailable; n != 0 {
			t.Errorf("a second contract on the server held was dealt: %+v", missions[1+MaxAvailable:])
		}
	})
}

// TestTheSafetyNetDealsTheHardestWorkWithinReach: what the safety net deals is
// from the hardest band the player's name carries that has work their
// programs can do.
func TestTheSafetyNetDealsTheHardestWorkWithinReach(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	ctx := context.Background()
	run := mustRun(t, env, accounts[0])
	// A name of 3, earned on a contract done by hand.
	earned := offer(run, &store.Mission{CreatedAt: env.Now()}, MissionSteal, "practice", "/notes/plans.txt")
	if err := env.Store.AddMissions(ctx, []store.Mission{earned}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AcceptMission(ctx, run.ID, 1, 0, env.Now(), 500); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.CompleteMission(ctx, run.ID, 1, 500, store.Repute{Reputation: 3}); err != nil {
		t.Fatal(err)
	}
	// A full board of work far beyond that name.
	var beyond []store.Mission
	for range MaxAvailable {
		m := offer(run, &store.Mission{CreatedAt: env.Now()}, MissionSteal, register, "/pub/notice.txt")
		m.ReputationRequired = 25
		beyond = append(beyond, m)
	}
	if err := env.Store.AddMissions(ctx, beyond); err != nil {
		t.Fatal(err)
	}

	missions, _, err := env.fillBoard(ctx, mustRun(t, env, accounts[0]))
	if err != nil {
		t.Fatal(err)
	}
	m := missions[len(missions)-1]
	if m.Difficulty != "EASY" || m.Target != "fort-annex" {
		t.Errorf("a name of 3 was dealt %s %s on %s, want the EASY work on Fort Holdings, Annex", m.Difficulty, m.Kind, m.Target)
	}
}
