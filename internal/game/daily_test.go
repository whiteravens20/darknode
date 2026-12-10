// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// dailyWorld is the test world with Fort Holdings writing a report every day
// of the game's clock.
func dailyWorld(t *testing.T) *world.World {
	t.Helper()
	files := testCatalogue()
	text := string(files["orgs/fort.yaml"].Data)
	old := "    files:\n      - { path: /data/ledger.db, size_mb: 50000, sensitive: true, content: The ledger. }\n"
	if !strings.Contains(text, old) {
		t.Fatal("the test catalogue's Fort Holdings is not as this test expects")
	}
	text = strings.Replace(text, old, `    daily:
      - path: /daily/report-{date}.txt
        size_mb: 50000
        sensitive: true
        content: The report for {date}.
`+old, 1)
	files["orgs/fort.yaml"] = &fstest.MapFile{Data: []byte(text)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// report is the path of Fort's report of a day.
func report(date string) string { return "/daily/report-" + date + ".txt" }

// gameDays moves the shared clock on by days of the game's clock, which are
// twenty-four minutes each, whether anybody plays or not.
func gameDays(now *time.Time, n int) {
	*now = now.Add(time.Duration(n) * 24 * time.Minute)
}

// TestADailyFileIsWrittenEveryDayAndKeptForAWeek: an owner writes its file of
// the day every day of the game's clock and keeps each for a week, so seven
// stand at once, the same for every run.
func TestADailyFileIsWrittenEveryDayAndKeptForAWeek(t *testing.T) {
	env, now, accounts := engineEnvIn(t, dailyWorld(t), "agent", "other")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	onTarget(t, env, e, now, p.AccountID, "fort-main")

	// The clock starts at the epoch, on the first of January 2049.
	out := say(t, env, p, ctx, "ls")
	for _, date := range []string{"2048-12-26", "2048-12-29", "2049-01-01"} {
		if !strings.Contains(out, report(date)) {
			t.Errorf("on the 1st of January the report of %s is not there:\n%s", date, out)
		}
	}
	for _, date := range []string{"2048-12-25", "2049-01-02"} {
		if strings.Contains(out, report(date)) {
			t.Errorf("on the 1st of January the report of %s is there:\n%s", date, out)
		}
	}
	if out := say(t, env, p, ctx, "cat "+report("2049-01-01")); !strings.Contains(out, "The report for 2049-01-01.") {
		t.Errorf("today's report reads:\n%s", out)
	}

	// A day later, the oldest is gone and the new one is there.
	gameDays(now, 1)
	out = say(t, env, p, ctx, "ls")
	if !strings.Contains(out, report("2049-01-02")) || strings.Contains(out, report("2048-12-26")) {
		t.Errorf("on the 2nd of January the reports are:\n%s", out)
	}

	// Every run sees the same files.
	other, err := env.Store.AccountByUsername(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	fort, _ := env.World.ServerByID("fort-main")
	theirs, err := env.filesOnServer(ctx, mustRun(t, env, other.ID), fort)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range theirs {
		seen[f.Path] = true
	}
	for _, date := range []string{"2048-12-27", "2049-01-02"} {
		if !seen[report(date)] {
			t.Errorf("another run does not see the report of %s: %v", date, seen)
		}
	}
}

// TestTodaysDailyFileIsOfferedAsWork: what an owner wrote today is new work —
// with nothing else left to take, the board offers today's file, and never
// one of an earlier day.
func TestTodaysDailyFileIsOfferedAsWork(t *testing.T) {
	env, now, accounts := engineEnvIn(t, dailyWorld(t), "agent")
	ctx := context.Background()
	run := mustRun(t, env, accounts[0])
	for _, s := range env.World.Servers {
		for _, f := range s.Files {
			if f.Sensitive && !f.Encrypted {
				if err := env.Store.DeleteFile(ctx, run.ID, s.ID, f.Path, env.Now()); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	gameDays(now, 3)

	missions, _, err := env.fillBoard(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	offered := false
	for _, m := range missions {
		if m.File == report("2049-01-04") {
			offered = true
		} else if strings.HasPrefix(m.File, "/daily/") {
			t.Errorf("the board offers %s, an earlier day's file", m.File)
		}
	}
	if !offered {
		t.Errorf("today's report is not on the board: %+v", missions)
	}
}

// TestAContractOnAFileNoLongerKeptIsWithdrawn: once its owner no longer keeps
// the file a contract names, the client withdraws it — an offer leaves the
// board, and one the player holds is closed the moment they come to it, with
// nothing held against them, and no longer keeps its target off the board.
// Work done in time is still paid.
func TestAContractOnAFileNoLongerKeptIsWithdrawn(t *testing.T) {
	env, now, accounts := engineEnvIn(t, dailyWorld(t), "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run := mustRun(t, env, account)
	// Nothing else to take, so that Fort's file of the day is the only work
	// the board could offer.
	for _, s := range env.World.Servers {
		for _, f := range s.Files {
			if f.Sensitive && !f.Encrypted {
				if err := env.Store.DeleteFile(ctx, run.ID, s.ID, f.Path, env.Now()); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	contract := func(kind, file string) store.Mission {
		return store.Mission{
			RunID: run.ID, Kind: kind, Target: "fort-main", File: file,
			Client: "Somebody", Difficulty: "TRIVIAL", Reward: 500, ReputationGain: 1,
			State: store.MissionAvailable, CreatedAt: env.Now(),
		}
	}
	if err := env.Store.AddMissions(ctx, []store.Mission{
		contract(MissionSteal, report("2048-12-31")),   // 1: left on the board
		contract(MissionDestroy, report("2048-12-31")), // 2: taken on, not done
		contract(MissionSteal, report("2049-01-01")),   // 3: taken on, the copy taken
		contract(MissionDestroy, report("2049-01-01")), // 4: taken on, destroyed
	}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"2", "3", "4"} {
		say(t, env, p, ctx, "mission accept "+n)
	}
	onTarget(t, env, e, now, account, "fort-main")
	say(t, env, p, ctx, "cp "+report("2049-01-01"))
	untilCopied(t, env, e, now, p)
	say(t, env, p, ctx, "rm "+report("2049-01-01"))

	// A week on, the owner keeps neither file. A day of play has passed too,
	// in which a destroyed file it still kept would have come back.
	gameDays(now, 7)
	play(t, env, account, BackupAfter)
	views := func() map[int]ContractView {
		t.Helper()
		missions, err := env.Store.MissionsOfRun(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		vs, err := env.contractViews(ctx, mustRun(t, env, account), missions, nil)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int]ContractView{}
		for _, v := range vs {
			out[v.Number] = v
		}
		return out
	}
	vs := views()
	if _, shown := vs[1]; shown {
		t.Error("an offer on a file no longer kept is still on the board")
	}
	if got := vs[2].Left; got != "withdrawn by the client" {
		t.Errorf("a contract held on a file no longer kept says %q", got)
	}
	for _, n := range []int{3, 4} {
		if got := vs[n].Left; got == "withdrawn by the client" {
			t.Errorf("contract %d, done in time, says it is withdrawn", n)
		}
	}

	// Dealt again, the board drops the offer and offers work on the server
	// the player still holds three contracts on — whatever it draws there,
	// with the files destroyed at the start back by now.
	missions, _, err := env.fillBoard(ctx, mustRun(t, env, account))
	if err != nil {
		t.Fatal(err)
	}
	if missions[0].State != store.MissionWithdrawn {
		t.Errorf("the offer on a file no longer kept is %s, want withdrawn", missions[0].State)
	}
	offered := false
	for _, m := range missions {
		offered = offered || (m.State == store.MissionAvailable && m.Target == "fort-main")
	}
	if !offered {
		t.Errorf("contracts on files no longer kept still keep Fort off the board: %+v", missions)
	}

	if out := say(t, env, p, ctx, "mission submit 2"); !strings.Contains(out,
		"The client withdrew it: "+report("2048-12-31")+" is not on Fort Holdings any more. Nothing is held against you.") {
		t.Errorf("coming to a contract on a file no longer kept:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission abandon 2"); !strings.Contains(out, "not one of yours") {
		t.Errorf("the withdrawn contract is still held:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission submit 3"); !strings.Contains(out, "Delivered") {
		t.Errorf("handing in a copy taken in time:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission submit 4"); !strings.Contains(out, "Delivered") {
		t.Errorf("handing in a destruction of a file no longer kept:\n%s", out)
	}
	if got := mustRun(t, env, account).Reputation; got != 2 {
		t.Errorf("the reputation is %d, want the 2 the two delivered contracts earned", got)
	}

	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "not on the board") {
		t.Errorf("taking on the withdrawn offer:\n%s", out)
	}
	if missions, err = env.Store.MissionsOfRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if missions[1].State != store.MissionWithdrawn {
		t.Errorf("the contract held on a file no longer kept is %s, want withdrawn", missions[1].State)
	}
}
