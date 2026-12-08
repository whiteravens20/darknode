// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"strings"
	"testing"

	"github.com/whiteravens20/darknode/internal/store"
)

// play adds online time to an account's run, as the loop writes it down.
func play(t *testing.T, env *Env, account int64, seconds int64) {
	t.Helper()
	if err := env.Store.AddExposure(context.Background(), []int64{account}, seconds); err != nil {
		t.Fatal(err)
	}
}

// TestADestroyedFileComesBackADayOfPlayLater: the owner puts what the run
// destroyed back from a backup a day of play later, with nothing said — the
// file is simply there again, and work can be offered on it again — and a
// contract to destroy it is done only while it is gone.
func TestADestroyedFileComesBackADayOfPlayLater(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run := mustRun(t, env, account)
	const ledger = "/data/ledger.db"
	var contracts []store.Mission
	for range 2 {
		contracts = append(contracts, store.Mission{
			RunID: run.ID, Kind: MissionDestroy, Target: "fort-main", File: ledger,
			Client: "Somebody", Difficulty: "TRIVIAL", Reward: 700, ReputationGain: 1,
			State: store.MissionAvailable, CreatedAt: env.Now(),
		})
	}
	if err := env.Store.AddMissions(ctx, contracts); err != nil {
		t.Fatal(err)
	}
	gone := func() bool {
		t.Helper()
		files, err := env.Store.GoneFiles(ctx, run.ID, BackupAfter)
		if err != nil {
			t.Fatal(err)
		}
		return files["fort-main\x00"+ledger]
	}

	say(t, env, p, ctx, "mission accept 1")
	say(t, env, p, ctx, "mission accept 2")
	onTarget(t, env, e, now, account, "fort-main")
	if out := say(t, env, p, ctx, "rm "+ledger); !strings.Contains(out, "is gone") {
		t.Fatalf("destroying the file:\n%s", out)
	}

	// A day of play is twenty-four minutes at the keyboard. A minute short of
	// it, the file is still gone.
	play(t, env, account, 23*60)
	if out := say(t, env, p, ctx, "ls"); strings.Contains(out, ledger) {
		t.Errorf("the file is back before a day of play:\n%s", out)
	}
	if !gone() {
		t.Error("the board may offer work on the file while it is gone")
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered") {
		t.Errorf("handing the destruction in while the file is gone:\n%s", out)
	}

	// A day of play after it was destroyed, it is back as it was.
	play(t, env, account, 60)
	if out := say(t, env, p, ctx, "ls"); !strings.Contains(out, ledger) {
		t.Errorf("the file is not back a day of play later:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cat "+ledger); !strings.Contains(out, "The ledger.") {
		t.Errorf("the file back from the backup reads:\n%s", out)
	}
	if gone() {
		t.Error("the board still keeps work off the file that is back")
	}
	if out := say(t, env, p, ctx, "mission submit 2"); !strings.Contains(out, ledger+" is back: its owner put it back from a backup.") {
		t.Errorf("handing a destruction in after the file came back:\n%s", out)
	}

	// Destroyed again, it is gone for another day.
	say(t, env, p, ctx, "rm "+ledger)
	play(t, env, account, 23*60)
	if out := say(t, env, p, ctx, "mission submit 2"); !strings.Contains(out, "Delivered") {
		t.Errorf("handing in the second destruction:\n%s", out)
	}
}

// TestDestroyedEvidenceStaysDestroyed: what the run planted is in nobody's
// backup, so evidence it destroyed does not come back with the files.
func TestDestroyedEvidenceStaysDestroyed(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	frameOn(t, env, mustRun(t, env, account).ID, "payments.csv")
	say(t, env, p, ctx, "mission accept 1")
	onTarget(t, env, e, now, account, register)
	if out := say(t, env, p, ctx, "plant payments.csv /home/aclerk"); !strings.Contains(out, "payments.csv is in /home/aclerk now") {
		t.Fatalf("planting the evidence:\n%s", out)
	}
	if out := say(t, env, p, ctx, "rm /home/aclerk/payments.csv"); !strings.Contains(out, "is gone") {
		t.Fatalf("destroying the evidence:\n%s", out)
	}
	play(t, env, account, 2*BackupAfter)
	if out := say(t, env, p, ctx, "ls"); strings.Contains(out, "payments.csv") {
		t.Errorf("destroyed evidence came back with the backups:\n%s", out)
	}
}
