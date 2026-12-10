// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package store_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/store/storetest"
)

func TestMigrateTwiceIsHarmless(t *testing.T) {
	s := storetest.Open(t)
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatalf("second migration run failed: %v", err)
	}
}

// TestAFileDestroyedBeforeBackupsIsGoneForADayFromThen: a file a run destroyed
// before the database wrote down how much it had played by then is gone for a
// day of play from the migration on — not back at once, and not gone for good.
func TestAFileDestroyedBeforeBackupsIsGoneForADayFromThen(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, storetest.URL(t), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateUpTo(ctx, 17); err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank", Balance: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	// More than a day of play behind it already, so that counting from the
	// start of the run would bring the file back at once.
	if err := s.AddExposure(ctx, []int64{a.ID}, 2000); err != nil {
		t.Fatal(err)
	}
	// As the code before backups wrote a destruction down.
	if err := s.Exec(ctx, `INSERT INTO run_file (run_id, server, path, deleted, deleted_at)
		VALUES ($1, 'fort-main', '/data/ledger.db', true, now())`, run); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	const day = 24 * 60
	gone, err := s.DeletedFiles(ctx, run, "fort-main", day)
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := gone["/data/ledger.db"]; !ok || d.Back {
		t.Errorf("right after the migration the file is %+v (listed %v), want gone", d, ok)
	}
	if err := s.AddExposure(ctx, []int64{a.ID}, day); err != nil {
		t.Fatal(err)
	}
	gone, err = s.DeletedFiles(ctx, run, "fort-main", day)
	if err != nil {
		t.Fatal(err)
	}
	if !gone["/data/ledger.db"].Back {
		t.Error("a day of play after the migration the file is still gone")
	}
}

func TestLaunchedAtIsStable(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	first, err := s.LaunchedAt(ctx)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.LaunchedAt(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Equal(second) {
		t.Fatalf("launch time moved from %v to %v", first, second)
	}
}

// watch is the bank's watch on dirty money spent, as the game sets it.
var watch = store.Watch{Unit: 5000, Limit: 3, Percent: 30, Cap: 20000}

func newAccount(name string) store.NewAccount {
	return store.NewAccount{
		Username:       name,
		PasswordHash:   "hash",
		RecoveryMACs:   [][]byte{[]byte("code-1"), []byte("code-2")},
		SessionHash:    []byte("session-" + name),
		SessionStarted: time.Now(),
		SessionExpires: time.Now().Add(time.Hour),
	}
}

func TestUsernamesAreCaseInsensitive(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	if _, err := s.CreateAccount(ctx, newAccount("Zero_Cool")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAccount(ctx, newAccount("zero_cool")); !errors.Is(err, store.ErrUsernameTaken) {
		t.Fatalf("a name differing only in case was accepted: %v", err)
	}
	a, err := s.AccountByUsername(ctx, "ZERO_COOL")
	if err != nil || a.Username != "Zero_Cool" {
		t.Fatalf("lookup ignoring case: %+v %v", a, err)
	}
}

func TestInviteIsUsedOnce(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	if err := s.CreateInvites(ctx, [][]byte{[]byte("invite-1")}); err != nil {
		t.Fatal(err)
	}
	first := newAccount("first")
	first.InviteMAC = []byte("invite-1")
	if _, err := s.CreateAccount(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := newAccount("second")
	second.InviteMAC = []byte("invite-1")
	if _, err := s.CreateAccount(ctx, second); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("a used invite was accepted: %v", err)
	}
	if _, err := s.AccountByUsername(ctx, "second"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the refused registration left an account behind: %v", err)
	}
}

func TestRecoverUsesCodeOnceAndEndsSessions(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionByToken(ctx, []byte("session-player"), time.Now()); err != nil {
		t.Fatalf("the first session was not created: %v", err)
	}
	newSession := []byte("after-recovery")
	if err := s.Recover(ctx, a.ID, []byte("code-1"), "new-hash", newSession, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionByToken(ctx, []byte("session-player"), time.Now()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the old session survived the recovery: %v", err)
	}
	if _, err := s.SessionByToken(ctx, newSession, time.Now()); err != nil {
		t.Fatalf("the new session is missing: %v", err)
	}
	if err := s.Recover(ctx, a.ID, []byte("code-1"), "again", []byte("x"), time.Now(), time.Now().Add(time.Hour)); !errors.Is(err, store.ErrCodeInvalid) {
		t.Fatalf("a used code was accepted again: %v", err)
	}
	got, _ := s.AccountByUsername(ctx, "player")
	if got.PasswordHash != "new-hash" {
		t.Fatalf("password hash = %q", got.PasswordHash)
	}
	if left, _ := s.RecoveryCodesLeft(ctx, a.ID); left != 1 {
		t.Fatalf("codes left = %d, want 1", left)
	}
}

func TestExpiredSessionIsNotFound(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(ctx, a.ID, []byte("old"), time.Now().Add(-time.Hour), time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionByToken(ctx, []byte("old"), time.Now()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an expired session was returned: %v", err)
	}
	n, err := s.DeleteExpiredSessions(ctx, time.Now())
	if err != nil || n != 1 {
		t.Fatalf("deleted %d expired sessions, err %v", n, err)
	}
}

// TestSessionAgeFollowsTheServerClock pins what the store must not do: decide
// a session's age by the database's own clock. The dates here are far from
// today's on purpose, so a return to now() fails the test on any day.
func TestSessionAgeFollowsTheServerClock(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	long := time.Date(2001, 1, 1, 12, 0, 0, 0, time.UTC)
	token := []byte("by-the-clock")
	if err := s.CreateSession(ctx, a.ID, token, long, long.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionByToken(ctx, token, long.Add(time.Minute)); err != nil {
		t.Fatalf("a session the clock says is current was not found: %v", err)
	}
	if _, err := s.SessionByToken(ctx, token, long.Add(2*time.Hour)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a session past its expiry was returned: %v", err)
	}

	// Being used moves the expiry, and records when, by the same clock.
	if err := s.TouchSession(ctx, token, long.Add(time.Minute), long.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	sess, err := s.SessionByToken(ctx, token, long.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("the session was not found after being used: %v", err)
	}
	if !sess.CreatedAt.Equal(long) || !sess.LastSeenAt.Equal(long.Add(time.Minute)) {
		t.Fatalf("created %v, last seen %v", sess.CreatedAt, sess.LastSeenAt)
	}

	// So does the sweeper.
	if n, err := s.DeleteExpiredSessions(ctx, long.Add(2*time.Hour)); err != nil || n != 0 {
		t.Fatalf("deleted %d sessions that had not expired, err %v", n, err)
	}
	if n, err := s.DeleteExpiredSessions(ctx, long.Add(4*time.Hour)); err != nil || n != 1 {
		t.Fatalf("deleted %d expired sessions, err %v", n, err)
	}
}

func TestOneActiveRunPerAccount(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	if r, err := s.ActiveRun(ctx, a.ID); err != nil || r != nil {
		t.Fatalf("a new account has a run: %+v %v", r, err)
	}
	n := store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank",
		Balance:   100,
		Software:  []store.Installed{{Software: "pass_breaker", Version: 1}},
		Known:     []string{"home-bank", "test-1"},
	}
	if _, err := s.CreateRun(ctx, n); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRun(ctx, n); !errors.Is(err, store.ErrRunActive) {
		t.Fatalf("a second active run was created: %v", err)
	}
	r, err := s.ActiveRun(ctx, a.ID)
	if err != nil || r == nil {
		t.Fatalf("active run: %+v %v", r, err)
	}
	if r.Gateway.CPUMHz != 2000 || len(r.Accounts) != 1 || r.Accounts[0].Clean != 100 || !r.Accounts[0].Primary {
		t.Fatalf("run state: %+v", r)
	}
	if len(r.Software) != 1 || len(r.Known) != 2 || r.Known[0].Server != "home-bank" {
		t.Fatalf("software %v, known %v", r.Software, r.Known)
	}
	if r.Known[0].Probed {
		t.Error("a server the run has only heard of is marked as probed")
	}
	if !r.Knows("test-1") || r.Knows("never-heard-of") {
		t.Error("Knows does not answer for the addresses the run has")
	}

	// Probing is what makes a server's type and defences visible, so the flag
	// has to survive the round trip; an address the run does not have cannot
	// be probed at all.
	switch probed, err := s.MarkProbed(ctx, r.ID, "test-1"); {
	case err != nil:
		t.Fatal(err)
	case !probed:
		t.Fatal("MarkProbed did not find a server the run knows")
	}
	if probed, err := s.MarkProbed(ctx, r.ID, "never-heard-of"); err != nil {
		t.Fatal(err)
	} else if probed {
		t.Error("MarkProbed accepted a server the run does not know")
	}
	r, err = s.ActiveRun(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range r.Known {
		if (k.Server == "test-1") != k.Probed {
			t.Errorf("after probing test-1, %s has probed=%v", k.Server, k.Probed)
		}
	}
	if err := s.AddExposure(ctx, []int64{a.ID}, 5); err != nil {
		t.Fatal(err)
	}
	r, _ = s.ActiveRun(ctx, a.ID)
	if r.ExposureSeconds != 5 {
		t.Fatalf("exposure = %d, want 5", r.ExposureSeconds)
	}
}

// TestARunEndsOnceAndSaysWhy: the reason the first ending gives is the one
// kept, and how the last run ended, with what it came to, can be read until
// another run starts.
func TestARunEndsOnceAndSaysWhy(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	if r, err := s.LastRun(ctx, a.ID); err != nil || r != nil {
		t.Fatalf("an account that never played has a last run: %+v %v", r, err)
	}
	n := store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank",
		Balance:   100,
	}
	run, err := s.CreateRun(ctx, n)
	if err != nil {
		t.Fatal(err)
	}

	// One contract done and one left on the board: only the one done counts.
	contract := store.Mission{
		RunID: run, Kind: "STEAL_FILE", Target: "test-1", Client: "Somebody", Difficulty: "TRIVIAL",
		ReputationGain: 2, State: store.MissionAvailable, CreatedAt: time.Now(),
	}
	done, left := contract, contract
	done.File, done.Reward = "/data/ledger.db", 900
	left.File, left.Reward = "/data/payroll.db", 400
	if err := s.AddMissions(ctx, []store.Mission{done, left}); err != nil {
		t.Fatal(err)
	}
	missions, err := s.MissionsOfRun(ctx, run)
	if err != nil || len(missions) != 2 {
		t.Fatalf("missions: %+v %v", missions, err)
	}
	for _, m := range missions {
		if m.File != done.File {
			continue
		}
		if err := s.AcceptMission(ctx, run, m.ID, 0, time.Now(), m.Reward); err != nil {
			t.Fatal(err)
		}
		if err := s.CompleteMission(ctx, run, m.ID, m.Reward, store.Repute{Reputation: m.ReputationGain}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddExposure(ctx, []int64{a.ID}, 75); err != nil {
		t.Fatal(err)
	}
	if r, err := s.LastRun(ctx, a.ID); err != nil || r != nil {
		t.Fatalf("an account in the middle of a run has a last run: %+v %v", r, err)
	}

	ended := time.Date(2049, 6, 1, 12, 30, 0, 0, time.UTC)
	if err := s.EndRun(ctx, run, ended, store.OutcomeArrest); err != nil {
		t.Fatal(err)
	}
	// A run ends once: a second ending, later and for another reason,
	// changes nothing.
	if err := s.EndRun(ctx, run, ended.Add(time.Hour), store.OutcomeDebt); err != nil {
		t.Fatal(err)
	}
	r, err := s.LastRun(ctx, a.ID)
	if err != nil || r == nil {
		t.Fatalf("last run: %+v %v", r, err)
	}
	if r.Outcome != store.OutcomeArrest || !r.EndedAt.Equal(ended) {
		t.Errorf("the run ended as %q at %v, want %q at %v", r.Outcome, r.EndedAt, store.OutcomeArrest, ended)
	}
	if r.Contracts != 1 || r.Paid != 900 || r.Reputation != 2 || r.ExposureSeconds != 75 {
		t.Errorf("the run came to %+v, want one contract paid $900, reputation 2, 75 s online", r)
	}

	// A new run takes the old one's place.
	if _, err := s.CreateRun(ctx, n); err != nil {
		t.Fatal(err)
	}
	if r, err := s.LastRun(ctx, a.ID); err != nil || r != nil {
		t.Errorf("with a new run under way, the last one is still there to read: %+v %v", r, err)
	}
}

// TestARunThatEndedWithoutAReasonKeepsNone is a run that ended before the
// reason was written down: what it came to can still be read, and no reason
// is made up for it.
func TestARunThatEndedWithoutAReasonKeepsNone(t *testing.T) {
	ctx := context.Background()
	url := storetest.URL(t)
	s, err := store.Open(ctx, url, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank",
		Balance:   100,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Ended the way every run ended before there was a reason to give.
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "UPDATE run SET active = false, ended_at = now() WHERE id = $1", run); err != nil {
		t.Fatal(err)
	}
	// And a run under way cannot carry a reason for an ending it has not had.
	if _, err := conn.Exec(ctx, "UPDATE run SET active = true, ended_at = NULL, outcome = 'DEBT' WHERE id = $1",
		run); err == nil {
		t.Error("an active run was given a reason for ending")
	}

	r, err := s.LastRun(ctx, a.ID)
	if err != nil || r == nil {
		t.Fatalf("last run: %+v %v", r, err)
	}
	if r.Outcome != "" {
		t.Errorf("a run that ended without a reason has one: %q", r.Outcome)
	}
}

// TestAContractMovesOnlyFromTheStateItIsIn is what keeps a contract from
// being paid twice: each change names the state it starts from, so the second
// of two identical requests finds the contract moved on and changes nothing,
// the money included.
func TestAContractMovesOnlyFromTheStateItIsIn(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	start := func(name string) (int64, int64) {
		a, err := s.CreateAccount(ctx, newAccount(name))
		if err != nil {
			t.Fatal(err)
		}
		run, err := s.CreateRun(ctx, store.NewRun{
			AccountID: a.ID,
			Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
			Bank:      "home-bank",
			Balance:   100,
		})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID, run
	}
	account, run := start("player")
	_, other := start("somebody-else")
	if err := s.AddMissions(ctx, []store.Mission{{
		RunID: run, Kind: "STEAL_FILE", Target: "test-1", File: "/data/ledger.db", Client: "Somebody",
		Difficulty: "TRIVIAL", Reward: 900, ReputationGain: 2, State: store.MissionAvailable, CreatedAt: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	missions, err := s.MissionsOfRun(ctx, run)
	if err != nil || len(missions) != 1 {
		t.Fatalf("missions: %+v %v", missions, err)
	}
	id := missions[0].ID
	moved := func(err error, what string) {
		t.Helper()
		if !errors.Is(err, store.ErrMissionMoved) {
			t.Errorf("%s: got %v, want ErrMissionMoved", what, err)
		}
	}

	moved(s.CompleteMission(ctx, run, id, 900, store.Repute{Reputation: 2}), "paying for a contract still on the board")
	moved(s.AcceptMission(ctx, other, id, 0, time.Now(), 900), "another run taking the contract")
	if err := s.AcceptMission(ctx, run, id, 10, time.Now(), 765); err != nil {
		t.Fatal(err)
	}
	// What it pays is what was agreed when it was taken on.
	if missions, err := s.MissionsOfRun(ctx, run); err != nil || missions[0].Reward != 765 {
		t.Errorf("the contract taken on pays %+v, want the $765 agreed (%v)", missions, err)
	}
	moved(s.AcceptMission(ctx, run, id, 10, time.Now(), 900), "taking the contract a second time")
	if err := s.CompleteMission(ctx, run, id, 900, store.Repute{Reputation: 2}); err != nil {
		t.Fatal(err)
	}
	moved(s.CompleteMission(ctx, run, id, 900, store.Repute{Reputation: 2}), "paying for the contract a second time")
	moved(s.FailMission(ctx, run, id, store.Repute{}), "dropping a contract that is done")

	r, err := s.ActiveRun(ctx, account)
	if err != nil || r == nil {
		t.Fatalf("active run: %+v %v", r, err)
	}
	if r.Accounts[0].Clean != 100+900 || r.Reputation != 2 {
		t.Errorf("after one payout the run has $%d and reputation %d, want $1000 and 2",
			r.Accounts[0].Clean, r.Reputation)
	}
	missions, err = s.MissionsOfRun(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if m := missions[0]; m.State != store.MissionDone || m.AcceptedAtExposure == nil || *m.AcceptedAtExposure != 10 {
		t.Errorf("the contract ended as %s, accepted at %v", m.State, m.AcceptedAtExposure)
	}
}

// TestAFieldKeepsTheLastValueWritten: what a run writes into a record stands
// beside the catalogue, the later value in place of the earlier, and never in
// another run.
func TestAFieldKeepsTheLastValueWritten(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	start := func(name string) int64 {
		a, err := s.CreateAccount(ctx, newAccount(name))
		if err != nil {
			t.Fatal(err)
		}
		run, err := s.CreateRun(ctx, store.NewRun{
			AccountID: a.ID,
			Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
			Bank:      "home-bank",
			Balance:   100,
		})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	run, other := start("player"), start("somebody-else")
	first := time.Date(2049, 6, 1, 12, 0, 0, 0, time.UTC)
	for i, value := range []string{"suspended", "deceased"} {
		if err := s.EditField(ctx, run, store.FieldEdit{
			Server: "registry", Path: "/records/one.rec", Field: "status", Value: value,
			EditedAt: first.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	edits, err := s.FieldEdits(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(edits) != 1 || edits[0].Value != "deceased" || !edits[0].EditedAt.Equal(first.Add(time.Minute)) {
		t.Errorf("the run's edits are %+v, want the second value alone", edits)
	}
	if edits, err := s.FieldEdits(ctx, other); err != nil || len(edits) != 0 {
		t.Errorf("another run sees %+v (%v)", edits, err)
	}
}

// TestAContractToChangeDataKeepsWhatItWants: the field of the record and the
// value wanted there come back with the contract.
func TestAContractToChangeDataKeepsWhatItWants(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank",
		Balance:   100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddMissions(ctx, []store.Mission{{
		RunID: run, Kind: "CHANGE_DATA", Target: "registry", File: "/records/one.rec",
		Field: "status", Value: "deceased", Client: "Somebody", Difficulty: "TRIVIAL",
		Reward: 500, ReputationGain: 1, State: store.MissionAvailable, CreatedAt: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	missions, err := s.MissionsOfRun(ctx, run)
	if err != nil || len(missions) != 1 || missions[0].Field != "status" || missions[0].Value != "deceased" {
		t.Errorf("the contract came back as %+v (%v)", missions, err)
	}
}

// TestPlantedEvidenceStaysWithItsRun: a contract to frame somebody keeps the
// person and the evidence, and what the run planted comes back in the order
// it was planted, to that run alone — the same path twice included, as a path
// can hold evidence again once what stood there is gone.
func TestPlantedEvidenceStaysWithItsRun(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	start := func(name string) int64 {
		a, err := s.CreateAccount(ctx, newAccount(name))
		if err != nil {
			t.Fatal(err)
		}
		run, err := s.CreateRun(ctx, store.NewRun{
			AccountID: a.ID,
			Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
			Bank:      "home-bank",
			Balance:   100,
		})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	run, other := start("player"), start("somebody-else")
	if err := s.AddMissions(ctx, []store.Mission{{
		RunID: run, Kind: "FRAME_SOMEONE", Target: "bank", Person: "Ann Teller", Evidence: "count.xls",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 500, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	missions, err := s.MissionsOfRun(ctx, run)
	if err != nil || len(missions) != 1 || missions[0].Person != "Ann Teller" || missions[0].Evidence != "count.xls" {
		t.Fatalf("the contract came back as %+v (%v)", missions, err)
	}
	first := time.Date(2049, 6, 1, 12, 0, 0, 0, time.UTC)
	for i, path := range []string{"/home/bob/count.xls", "/home/ann/count.xls", "/home/bob/count.xls"} {
		if err := s.Plant(ctx, run, store.Planted{
			MissionID: missions[0].ID, Server: "bank", Path: path, Evidence: "count.xls",
			PlantedAt: first.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	planted, err := s.PlantedEvidence(ctx, run)
	if err != nil || len(planted) != 3 || planted[1].Path != "/home/ann/count.xls" ||
		!planted[2].PlantedAt.Equal(first.Add(2*time.Minute)) || planted[0].MissionID != missions[0].ID {
		t.Errorf("the run planted %+v (%v)", planted, err)
	}
	if planted, err := s.PlantedEvidence(ctx, other); err != nil || len(planted) != 0 {
		t.Errorf("another run sees %+v (%v)", planted, err)
	}
}

// TestAnotherCopyIsPaidOnlyForAContractHeld: a copy of the evidence is paid
// for with money the player has, and only while the contract is held;
// a contract moved meanwhile costs nothing.
func TestAnotherCopyIsPaidOnlyForAContractHeld(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank",
		Balance:   100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddMissions(ctx, []store.Mission{{
		RunID: run, Kind: "FRAME_SOMEONE", Target: "bank", Person: "Ann Teller", Evidence: "count.xls",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 800, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: time.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	missions, err := s.MissionsOfRun(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	id := missions[0].ID
	if missions[0].EvidenceCopies != 1 {
		t.Errorf("a new contract comes with %d copies", missions[0].EvidenceCopies)
	}
	if err := s.AcceptMission(ctx, run, id, 0, time.Now(), missions[0].Reward); err != nil {
		t.Fatal(err)
	}
	clean := func() int64 {
		t.Helper()
		r, err := s.ActiveRun(ctx, a.ID)
		if err != nil || r == nil {
			t.Fatalf("no run (%v)", err)
		}
		for _, acc := range r.Accounts {
			if acc.Primary {
				return acc.Clean
			}
		}
		t.Fatal("no primary account")
		return 0
	}
	copies := func() int {
		t.Helper()
		missions, err := s.MissionsOfRun(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		return missions[0].EvidenceCopies
	}

	if paid, _, err := s.AnotherCopy(ctx, run, id, 200, watch); err != nil || paid || clean() != 100 || copies() != 1 {
		t.Errorf("without the money: paid %v (%v), $%d left, %d copies", paid, err, clean(), copies())
	}
	if paid, _, err := s.AnotherCopy(ctx, run, id, 60, watch); err != nil || !paid || clean() != 40 || copies() != 2 {
		t.Errorf("with the money: paid %v (%v), $%d left, %d copies", paid, err, clean(), copies())
	}
	if err := s.FailMission(ctx, run, id, store.Repute{}); err != nil {
		t.Fatal(err)
	}
	if paid, _, err := s.AnotherCopy(ctx, run, id, 10, watch); !errors.Is(err, store.ErrMissionMoved) || paid || clean() != 40 || copies() != 2 {
		t.Errorf("for a contract dropped: paid %v (%v), $%d left, %d copies", paid, err, clean(), copies())
	}
}

// TestRootIsWonAtTheTimePlayed: root keeps the online time it was won at, and
// winning it again starts it over; a root that ran out within the last window
// of play is found as just lapsed, and one long gone is not.
func TestRootIsWonAtTheTimePlayed(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank",
		Balance:   100,
	})
	if err != nil {
		t.Fatal(err)
	}
	held := func() int64 {
		t.Helper()
		r, err := s.ActiveRun(ctx, a.ID)
		if err != nil || r == nil || len(r.Root) != 1 || r.Root[0].Server != "relay" {
			t.Fatalf("the run holds %+v (%v)", r, err)
		}
		return r.Root[0].OpenedExposure
	}
	if err := s.GrantRoot(ctx, run, "relay", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := held(); got != 0 {
		t.Errorf("root won at the start was won at %d", got)
	}
	if err := s.AddExposure(ctx, []int64{a.ID}, 500); err != nil {
		t.Fatal(err)
	}
	if err := s.GrantRoot(ctx, run, "relay", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := held(); got != 500 {
		t.Errorf("root won again was won at %d, want 500", got)
	}
	for _, step := range []struct {
		played int64
		want   bool
	}{{90, false}, {20, true}, {90, false}} {
		if err := s.AddExposure(ctx, []int64{a.ID}, step.played); err != nil {
			t.Fatal(err)
		}
		lapsed, err := s.RootsLapsing(ctx, []int64{a.ID}, 100, 15)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(lapsed) == 1; got != step.want {
			t.Errorf("after %d more seconds, lapsing %v, want %v", step.played, lapsed, step.want)
		}
	}
}

// TestAPurchaseMadeManyTimesAtOnceIsPaidForOnce calls the store's purchases
// from sixteen goroutines at once, with nothing above them taking turns: each
// is charged once and delivered once, and the rest find it owned.
func TestAPurchaseMadeManyTimesAtOnceIsPaidForOnce(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank",
		Balance:   50000,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Many rounds, as a missing lock shows only when two buyers meet inside
	// the same few milliseconds.
	type round struct {
		what string
		buy  func() (store.Purchase, error)
	}
	var rounds []round
	for _, p := range []struct {
		id      string
		version int
	}{{"log_wiper", 2}, {"log_wiper", 3}, {"pass_breaker", 2}, {"informant", 1}, {"informant", 2}} {
		rounds = append(rounds, round{p.id, func() (store.Purchase, error) {
			got, _, err := s.BuySoftware(ctx, run, p.id, p.version, store.Price{List: 1000}, watch)
			return got, err
		}})
	}
	for _, mhz := range []int{3000, 4000, 6000, 10000} {
		rounds = append(rounds, round{"a processor", func() (store.Purchase, error) {
			got, _, err := s.BuyCPU(ctx, run, mhz, store.Price{List: 1000}, watch)
			return got, err
		}})
	}
	for _, mb := range []int{8192, 16384} {
		rounds = append(rounds, round{"memory", func() (store.Purchase, error) {
			got, _, err := s.BuyRAM(ctx, run, mb, store.Price{List: 1000}, watch)
			return got, err
		}})
	}
	for _, c := range rounds {
		got := make([]store.Purchase, 16)
		errs := make([]error, 16)
		var wg sync.WaitGroup
		begin := make(chan struct{})
		for i := range got {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-begin
				got[i], errs[i] = c.buy()
			}()
		}
		close(begin)
		wg.Wait()
		bought := 0
		for i := range got {
			if errs[i] != nil {
				t.Fatalf("%s: %v", c.what, errs[i])
			}
			if got[i] == store.Bought {
				bought++
			} else if got[i] != store.AlreadyOwned {
				t.Errorf("%s: a purchase came out %d", c.what, got[i])
			}
		}
		if bought != 1 {
			t.Errorf("%s was bought %d times", c.what, bought)
		}
	}
	r, err := s.ActiveRun(ctx, a.ID)
	if err != nil || r == nil {
		t.Fatalf("no run (%v)", err)
	}
	if r.Accounts[0].Clean != 50000-11*1000 || r.Gateway.CPUMHz != 10000 || r.Gateway.RAMMB != 16384 {
		t.Errorf("after eleven purchases of $1,000: $%d, %d MHz and %d MB", r.Accounts[0].Clean, r.Gateway.CPUMHz, r.Gateway.RAMMB)
	}
}

// payingRun is a run of a new player's whose own account holds clean and
// dirty money, and a way to read that account as it stands.
func payingRun(t *testing.T, s *store.Store, name string, clean, dirty int64) (int64, func() store.BankAccount) {
	t.Helper()
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount(name))
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank",
		Balance:   clean,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Credit(ctx, run, 0, dirty); err != nil {
		t.Fatal(err)
	}
	return run, func() store.BankAccount {
		t.Helper()
		r, err := s.ActiveRun(ctx, a.ID)
		if err != nil || r == nil {
			t.Fatalf("no run (%v)", err)
		}
		return r.Accounts[0]
	}
}

// TestDirtyMoneyIsWatched: a payment takes clean money first and dirty only
// for what the clean cannot pay, a debt included; each payment with dirty
// money in it adds a point for every $5,000 of it and for any part of one;
// heat past 3 costs 30% of the dirty money spent since it last started from
// nothing, at most $20,000, dirty money first and then clean, and it starts
// again.
func TestDirtyMoneyIsWatched(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	run, own := payingRun(t, s, "player", 1000, 100000)
	version := 0
	buy := func(price int64) store.Paid {
		t.Helper()
		version++
		got, paid, err := s.BuySoftware(ctx, run, "log_wiper", version, store.Price{List: price}, watch)
		if err != nil || got != store.Bought {
			t.Fatalf("$%d: %v (%v)", price, got, err)
		}
		return paid
	}
	same := func(what string, got, want store.Paid) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
		if a := own(); a.Clean != want.LeftClean || a.Dirty != want.LeftDirty || a.Heat != want.Heat {
			t.Errorf("%s: the account holds $%d clean and $%d dirty at heat %d", what, a.Clean, a.Dirty, a.Heat)
		}
	}
	same("clean money enough", buy(800), store.Paid{Clean: 800, LeftClean: 200, LeftDirty: 100000})
	same("clean money short", buy(5000), store.Paid{Clean: 200, Dirty: 4800, Heat: 1, LeftDirty: 95200})
	same("a unit and a dollar", buy(5001), store.Paid{Dirty: 5001, Heat: 3, LeftDirty: 90199})
	same("past the limit", buy(1), store.Paid{Dirty: 1, Fine: 2940, LeftDirty: 87258})
	for i := range 3 {
		same("after the fine", buy(1), store.Paid{Dirty: 1, Heat: i + 1, LeftDirty: 87257 - int64(i)})
	}
	same("past the limit again", buy(1), store.Paid{Dirty: 1, Fine: 1, LeftDirty: 87253})
	same("past the limit by far", buy(70000), store.Paid{Dirty: 70000, Fine: 20000, LeftClean: -2747})

	// Owing money, dirty money still pays.
	if err := s.Credit(ctx, run, 0, 1000); err != nil {
		t.Fatal(err)
	}
	same("in debt", buy(600), store.Paid{Dirty: 600, Heat: 1, LeftClean: -2747, LeftDirty: 400})
	if got, paid, err := s.BuySoftware(ctx, run, "log_wiper", 99, store.Price{List: 401}, watch); err != nil || got != store.TooDear || paid != (store.Paid{}) {
		t.Errorf("more than the dirty money: %v %+v (%v)", got, paid, err)
	}
	if a := own(); a.Clean != -2747 || a.Dirty != 400 || a.Heat != 1 {
		t.Errorf("a purchase refused took money: %+v", a)
	}
}

// TestPaymentsAtOnceAreWatchedOnce: ten payments of $5,000 dirty made at
// once are each seen by the bank, and the two times its attention goes past
// the limit are each fined once.
func TestPaymentsAtOnceAreWatchedOnce(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	run, own := payingRun(t, s, "player", 0, 100000)
	var wg sync.WaitGroup
	begin := make(chan struct{})
	for v := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-begin
			if got, _, err := s.BuySoftware(ctx, run, "log_wiper", v+1, store.Price{List: 5000}, watch); err != nil || got != store.Bought {
				t.Errorf("version %d: %v (%v)", v+1, got, err)
			}
		}()
	}
	close(begin)
	wg.Wait()
	if a := own(); a.Clean != 0 || a.Dirty != 100000-10*5000-2*6000 || a.Heat != 2 {
		t.Errorf("after ten payments of $5,000 dirty the account holds $%d clean and $%d dirty at heat %d", a.Clean, a.Dirty, a.Heat)
	}
}

// TestLaunderingsAtOnceTakeTheDirtyMoneyOnce: ten launderings of $1,000
// started at once from $5,000 of dirty money start five, and the dirty money
// never falls below nothing.
func TestLaunderingsAtOnceTakeTheDirtyMoneyOnce(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	run, own := payingRun(t, s, "player", 0, 5000)
	started := make([]bool, 10)
	var wg sync.WaitGroup
	begin := make(chan struct{})
	for i := range started {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-begin
			_, ok, err := s.StartLaundering(ctx, store.Laundering{RunID: run, Amount: 1000, Fee: 200, Due: 360, StartedAt: time.Now()})
			if err != nil {
				t.Error(err)
			}
			started[i] = ok
		}()
	}
	close(begin)
	wg.Wait()
	n := 0
	for _, ok := range started {
		if ok {
			n++
		}
	}
	list, err := s.Launderings(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if a := own(); n != 5 || len(list) != 5 || a.Dirty != 0 {
		t.Errorf("ten launderings of $1,000 from $5,000 started %d (%d listed), leaving $%d dirty", n, len(list), a.Dirty)
	}
}

// TestALaunderingIsPaidOnce: a laundering paid back from ten places at once
// pays its money once.
func TestALaunderingIsPaidOnce(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	run, own := payingRun(t, s, "player", 0, 1000)
	id, ok, err := s.StartLaundering(ctx, store.Laundering{RunID: run, Amount: 1000, Fee: 200, Due: 0, StartedAt: time.Now()})
	if err != nil || !ok {
		t.Fatalf("started %v (%v)", ok, err)
	}
	paid := make([]bool, 10)
	var wg sync.WaitGroup
	begin := make(chan struct{})
	for i := range paid {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-begin
			ok, err := s.PayLaundering(ctx, id, time.Now())
			if err != nil {
				t.Error(err)
			}
			paid[i] = ok
		}()
	}
	close(begin)
	wg.Wait()
	n := 0
	for _, ok := range paid {
		if ok {
			n++
		}
	}
	if a := own(); n != 1 || a.Clean != 800 {
		t.Errorf("paid back %d times, leaving $%d clean", n, a.Clean)
	}
	if due, err := s.DueLaunderings(ctx); err != nil || len(due) != 0 {
		t.Errorf("a laundering paid is still due: %+v (%v)", due, err)
	}
}

// TestALaunderingIsSeenOnceByTheRunsOwnWalk: a walk sees a run's launderings
// still in progress, each once, and adds the weight for each; a walk of
// another run sees nothing and marks nothing, and a laundering of a run that
// is over is never paid.
func TestALaunderingIsSeenOnceByTheRunsOwnWalk(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	run, _ := payingRun(t, s, "player", 0, 2000)
	other, _ := payingRun(t, s, "another", 0, 0)
	start := func(r int64) int64 {
		t.Helper()
		id, err := s.StartInvestigation(ctx, store.Investigation{
			RunID: r, Target: "home-bank", Route: []string{"home-bank"}, Severity: 1,
			State: store.InvestigationRunning, StartedAt: time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	walk, elsewhere := start(run), start(other)
	var ids []int64
	for range 2 {
		id, ok, err := s.StartLaundering(ctx, store.Laundering{RunID: run, Amount: 1000, Fee: 200, StartedAt: time.Now()})
		if err != nil || !ok {
			t.Fatalf("started %v (%v)", ok, err)
		}
		ids = append(ids, id)
	}
	if n, err := s.NoticeLaunderings(ctx, run, elsewhere, 2); err == nil || n != 0 {
		t.Errorf("another run's walk saw %d launderings (%v)", n, err)
	}
	if paid, err := s.PayLaundering(ctx, ids[0], time.Now()); err != nil || !paid {
		t.Fatalf("paid %v (%v)", paid, err)
	}
	severity := func() int {
		t.Helper()
		walks, err := s.InvestigationsOfRun(ctx, run)
		if err != nil || len(walks) != 1 {
			t.Fatalf("walks %+v (%v)", walks, err)
		}
		return walks[0].Severity
	}
	for i, want := range []int{1, 0} {
		if n, err := s.NoticeLaunderings(ctx, run, walk, 2); err != nil || n != want {
			t.Errorf("look %d saw %d launderings (%v), want %d", i+1, n, err, want)
		}
	}
	if got := severity(); got != 3 {
		t.Errorf("the walk weighs %d, want 3", got)
	}
	if err := s.EndRun(ctx, run, time.Now(), store.OutcomeArrest); err != nil {
		t.Fatal(err)
	}
	if due, err := s.DueLaunderings(ctx); err != nil || len(due) != 0 {
		t.Errorf("a laundering of a run that is over is due: %+v (%v)", due, err)
	}
}

// TestACopyTakenAgainTakesItsNewSize: a copy taken again replaces the one on
// the gateway, its size included: a file that grew since takes its new room.
func TestACopyTakenAgainTakesItsNewSize(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("agent"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100_000, StorageMB: 2_000_000, NICCount: 2, Security: 1},
		Bank:      "home-bank", Balance: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{4, 50_000} {
		if err := s.CopyToGateway(ctx, run, store.GatewayFile{Server: "fort-main", Path: "/data/ledger.db", SizeMB: size, CopiedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	files, err := s.GatewayFiles(ctx, run)
	if err != nil || len(files) != 1 || files[0].SizeMB != 50_000 {
		t.Errorf("the copy taken again is %+v (%v), want one of 50,000 MB", files, err)
	}
}

// TestEveryGatewayMovesToTerabytes: the files worth taking grew to
// terabytes, and every run's gateway moves to the one a new run starts with:
// a 2 TB disk and a 100 Gbps modem, whatever it had before.
func TestEveryGatewayMovesToTerabytes(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, storetest.URL(t), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateUpTo(ctx, 29); err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAccount(ctx, newAccount("agent"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 3000, RAMMB: 8192, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank", Balance: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	run, err := s.ActiveRun(ctx, a.ID)
	if err != nil || run == nil {
		t.Fatal(err)
	}
	if g := run.Gateway; g.StorageMB != 2_000_000 || g.ModemMbps != 100_000 || g.CPUMHz != 3000 || g.RAMMB != 8192 {
		t.Errorf("after the move the gateway is %+v, want 2 TB, 100 Gbps and its own processor and memory", g)
	}
}

// TestHowTheWorldRegardsARun: a new run stands at nothing with every
// faction; a change moves reputation, never below nothing, and each faction
// it names, never past ±100; failing a contract takes the change with it,
// and a contract failed twice at once costs the run once; a booking makes
// its change with the entry.
func TestHowTheWorldRegardsARun(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, newAccount("player"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100, StorageMB: 256000, NICCount: 2, Security: 1},
		Bank:      "home-bank", Balance: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	regard := func() (int, map[string]int) {
		t.Helper()
		r, err := s.ActiveRun(ctx, a.ID)
		if err != nil || r == nil {
			t.Fatalf("no run (%v)", err)
		}
		return r.Reputation, r.Factions
	}
	if rep, factions := regard(); rep != 0 || len(factions) != 0 {
		t.Fatalf("a new run has reputation %d and factions %v, want nothing", rep, factions)
	}

	var ids []int64
	for i := range 4 {
		if err := s.AddMissions(ctx, []store.Mission{{
			RunID: run, Kind: "STEAL_FILE", Target: "test-1", File: fmt.Sprintf("/data/f%d.db", i), Client: "Somebody",
			Difficulty: "EASY", Reward: 900, ReputationGain: 2, State: store.MissionAvailable, CreatedAt: time.Now(),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	missions, err := s.MissionsOfRun(ctx, run)
	if err != nil || len(missions) != 4 {
		t.Fatalf("missions: %+v %v", missions, err)
	}
	for _, m := range missions {
		if err := s.AcceptMission(ctx, run, m.ID, 0, time.Now(), m.Reward); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}

	if err := s.CompleteMission(ctx, run, ids[0], 900, store.Repute{Reputation: 3,
		Factions: map[string]int{"CORPORATE": 90, "GOVERNMENT": -95, "UNDERGROUND": 0}}); err != nil {
		t.Fatal(err)
	}
	if rep, factions := regard(); rep != 3 || !maps.Equal(factions, map[string]int{"CORPORATE": 90, "GOVERNMENT": -95}) {
		t.Errorf("after a contract done: reputation %d, factions %v", rep, factions)
	}
	if err := s.CompleteMission(ctx, run, ids[1], 900, store.Repute{Reputation: 4,
		Factions: map[string]int{"CORPORATE": 15, "GOVERNMENT": -15, "ACADEMIC": 7}}); err != nil {
		t.Fatal(err)
	}
	if rep, factions := regard(); rep != 7 || !maps.Equal(factions, map[string]int{"CORPORATE": 100, "GOVERNMENT": -100, "ACADEMIC": 7}) {
		t.Errorf("past the edges: reputation %d, factions %v, want 7 and ±100", rep, factions)
	}

	// Two failings of one contract at once: one goes through, and the run
	// pays for it once.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = s.FailMission(ctx, run, ids[2], store.Repute{Reputation: -2, Factions: map[string]int{"ACADEMIC": -3}})
		}()
	}
	wg.Wait()
	through, refused := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			through++
		case errors.Is(err, store.ErrMissionMoved):
			refused++
		}
	}
	if through != 1 || refused != 1 {
		t.Errorf("two failings at once came to %v and %v, want one through and one moved", errs[0], errs[1])
	}
	if rep, factions := regard(); rep != 5 || factions["ACADEMIC"] != 4 {
		t.Errorf("after one failing: reputation %d, academic %d, want 5 and 4", rep, factions["ACADEMIC"])
	}

	// Reputation never falls below nothing.
	if err := s.FailMission(ctx, run, ids[3], store.Repute{Reputation: -9}); err != nil {
		t.Fatal(err)
	}
	if rep, _ := regard(); rep != 0 {
		t.Errorf("reputation fell to %d, want it held at nothing", rep)
	}

	if err := s.Book(ctx, run, store.Booking{Server: "test-1", Offence: "BREAK_IN", Month: "2059-01"},
		store.Repute{Reputation: -5, Factions: map[string]int{"GOVERNMENT": -5, "UNDERGROUND": 2}}); err != nil {
		t.Fatal(err)
	}
	if b, err := s.Bookings(ctx, run); err != nil || len(b) != 1 {
		t.Errorf("bookings: %+v (%v)", b, err)
	}
	if rep, factions := regard(); rep != 0 || factions["GOVERNMENT"] != -100 || factions["UNDERGROUND"] != 2 {
		t.Errorf("after a booking: reputation %d, factions %v", rep, factions)
	}
}

// TestACleanDiscountCoversMoreOfThePrice: a discount on clean money makes
// each clean dollar cover more of the list price; with clean money enough
// only the discounted price is taken, and what the clean money does not
// cover dirty money pays at the list price. A debt pays nothing, and a price
// of nothing adds no heat.
func TestACleanDiscountCoversMoreOfThePrice(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	off := store.Price{List: 1000, CleanOff: 20}
	for i, c := range []struct {
		name         string
		clean, dirty int64
		price        store.Price
		want         store.Paid
	}{
		{"clean money enough", 1000, 0, off, store.Paid{Clean: 800, LeftClean: 200}},
		{"clean money exactly enough", 800, 0, off, store.Paid{Clean: 800}},
		{"a dollar short", 799, 10000, off, store.Paid{Clean: 799, Dirty: 2, Heat: 1, LeftDirty: 9998}},
		{"clean money short", 400, 10000, off, store.Paid{Clean: 400, Dirty: 500, Heat: 1, LeftDirty: 9500}},
		{"no clean money", 0, 10000, off, store.Paid{Dirty: 1000, Heat: 1, LeftDirty: 9000}},
		{"in debt", -500, 10000, off, store.Paid{Dirty: 1000, Heat: 1, LeftClean: -500, LeftDirty: 9000}},
		{"no discount", 400, 10000, store.Price{List: 1000}, store.Paid{Clean: 400, Dirty: 600, Heat: 1, LeftDirty: 9400}},
		{"nothing to pay", 0, 10000, store.Price{}, store.Paid{LeftDirty: 10000}},
	} {
		run, own := payingRun(t, s, fmt.Sprintf("player%d", i), max(c.clean, 0), c.dirty)
		if c.clean < 0 {
			if err := s.Credit(ctx, run, c.clean, 0); err != nil {
				t.Fatal(err)
			}
		}
		got, paid, err := s.BuySoftware(ctx, run, "log_wiper", 1, c.price, watch)
		if err != nil || got != store.Bought || paid != c.want {
			t.Errorf("%s: %v %+v (%v), want %+v", c.name, got, paid, err, c.want)
		}
		if a := own(); a.Clean != c.want.LeftClean || a.Dirty != c.want.LeftDirty || a.Heat != c.want.Heat {
			t.Errorf("%s: the account holds %+v", c.name, a)
		}
	}
	// Not enough of either: nothing is taken.
	run, own := payingRun(t, s, "short", 400, 499)
	if got, paid, err := s.BuySoftware(ctx, run, "log_wiper", 1, off, watch); err != nil || got != store.TooDear || paid != (store.Paid{}) {
		t.Errorf("short of both: %v %+v (%v)", got, paid, err)
	}
	if a := own(); a.Clean != 400 || a.Dirty != 499 {
		t.Errorf("a purchase refused took money: %+v", a)
	}
}

// TestTheUniversitiesGiveOneProgram: the gift is given once a run: the first
// program asked for with it comes free and says so, the next is paid for, and
// a gift asked for many times at once is given once.
func TestTheUniversitiesGiveOneProgram(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	run, own := payingRun(t, s, "player", 5000, 0)
	gift := store.Price{List: 3000, CleanOff: 20, Gift: true}
	if got, paid, err := s.BuySoftware(ctx, run, "log_wiper", 2, gift, watch); err != nil || got != store.Bought ||
		paid != (store.Paid{Gift: true, LeftClean: 5000}) {
		t.Errorf("the gift: %v %+v (%v)", got, paid, err)
	}
	if got, paid, err := s.BuySoftware(ctx, run, "log_wiper", 3, gift, watch); err != nil || got != store.Bought ||
		paid != (store.Paid{Clean: 2400, LeftClean: 2600}) {
		t.Errorf("after the gift: %v %+v (%v)", got, paid, err)
	}
	if a := own(); a.Clean != 2600 {
		t.Errorf("the account holds %+v", a)
	}

	other, _ := payingRun(t, s, "many", 100000, 0)
	var wg sync.WaitGroup
	var gifts atomic.Int32
	begin := make(chan struct{})
	for v := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-begin
			got, paid, err := s.BuySoftware(ctx, other, "log_wiper", v+1, gift, watch)
			if err != nil || got != store.Bought {
				t.Errorf("version %d: %v (%v)", v+1, got, err)
			}
			if paid.Gift {
				gifts.Add(1)
			}
		}()
	}
	close(begin)
	wg.Wait()
	if n := gifts.Load(); n != 1 {
		t.Errorf("ten purchases at once had %d gifts, want one", n)
	}
}

// TestEveryRunStartsNeutral: runs from before factions stand at nothing with
// every faction, and have not had the universities' gift.
func TestEveryRunStartsNeutral(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, storetest.URL(t), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.MigrateUpTo(ctx, 30); err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAccount(ctx, newAccount("agent"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRun(ctx, store.NewRun{
		AccountID: a.ID,
		Gateway:   store.Gateway{CPUMHz: 3000, RAMMB: 8192, ModemMbps: 100000, StorageMB: 2000000, NICCount: 2, Security: 1},
		Bank:      "home-bank", Balance: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	run, err := s.ActiveRun(ctx, a.ID)
	if err != nil || run == nil {
		t.Fatal(err)
	}
	if len(run.Factions) != 0 || run.GiftTaken {
		t.Errorf("a run from before factions stands at %v, gift taken %v", run.Factions, run.GiftTaken)
	}
}
