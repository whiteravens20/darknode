// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/whiteravens20/darknode/internal/world"
)

// TestTheShippedFirstBoardShowsEveryKind: in the world that ships, a new
// agent's first board leads with one contract of every kind of work, the one
// to frame somebody naming the manager of the agent's own branch — the
// handbook and the browser tests count on it.
func TestTheShippedFirstBoardShowsEveryKind(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	env, _, accounts := engineEnvIn(t, w, "one", "two", "three", "four", "five")
	ctx := context.Background()
	for _, account := range accounts {
		if _, err := env.Execute(ctx, Player{AccountID: account, Username: "agent"}, "missions"); err != nil {
			t.Fatal(err)
		}
		run := mustRun(t, env, account)
		missions, err := env.Store.MissionsOfRun(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(missions) < 4 {
			t.Fatalf("run %d: the first board holds %d contracts", run.ID, len(missions))
		}
		for i, want := range []string{MissionSteal, MissionDestroy, MissionChange, MissionFrame} {
			if m := missions[i]; m.Kind != want || m.ReputationRequired != 0 {
				t.Errorf("run %d: contract %d is %s, needing %d, want %s a new agent can take",
					run.ID, i+1, m.Kind, m.ReputationRequired, want)
			}
		}
		if m := missions[3]; m.Target != "meridian-branch" || m.Person != "Edwin Marr" || m.Evidence != "cash-count.xls" {
			t.Errorf("run %d: the frame is %s with %s on %s", run.ID, m.Person, m.Evidence, m.Target)
		}
	}
}

// TestEveryShippedProgramIsSetToWork: every program the shop sells opens a
// layer, is used by a command that exists, or is one of those that work by
// themselves — so `run` never tells a player that a program needing a
// command works by itself.
func TestEveryShippedProgramIsSetToWork(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	byItself := map[string]bool{traceTool: true, informantTool: true}
	names := map[string]bool{}
	for _, c := range commands {
		names[c.name] = true
	}
	for _, sw := range w.Software {
		_, opens := toolLayer[sw.ID]
		line, used := toolCommand[sw.ID]
		switch {
		case opens && used:
			t.Errorf("%s both opens a layer and is used by `%s`", sw.ID, line)
		case used && !names[strings.Fields(line)[0]]:
			t.Errorf("%s is used by `%s`, which is no command", sw.ID, line)
		case !opens && !used && !byItself[sw.ID]:
			t.Errorf("%s opens no layer, no command uses it, and it is not one that works by itself", sw.ID)
		}
	}
}

// TestEveryShippedLayerHasAProgramThatReachesIt: in the world that ships,
// every layer of every server is opened by some version the shop sells, so no
// server is out of reach for good; and every server of the first two bands —
// security four and below — falls to the first version of each program.
func TestEveryShippedLayerHasAProgramThatReachesIt(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	opener := map[Layer]string{}
	for id, layer := range toolLayer {
		opener[layer] = id
	}
	for _, s := range w.Servers {
		if s.Type().Public() {
			continue
		}
		layers := []Layer{LayerPassword}
		if s.Proxy {
			layers = append(layers, LayerProxy)
		}
		if s.Firewall {
			layers = append(layers, LayerFirewall)
		}
		if s.Monitor {
			layers = append(layers, LayerMonitor)
		}
		for _, layer := range layers {
			sw, ok := w.SoftwareByID(opener[layer])
			if !ok {
				t.Fatalf("the shop sells nothing that opens the %s layer", layer)
			}
			last := sw.Versions[len(sw.Versions)-1]
			if !last.Reaches(s.Security) {
				t.Errorf("%s (security %d): no version of %s reaches its %s layer", s.ID, s.Security, sw.Name, layer)
			}
			if first := sw.Versions[0]; s.Security <= 4 && !first.Reaches(s.Security) {
				t.Errorf("%s (security %d): %s v1 does not reach its %s layer", s.ID, s.Security, sw.Name, layer)
			}
		}
	}
}
