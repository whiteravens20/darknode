// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"os"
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
