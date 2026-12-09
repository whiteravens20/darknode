// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/whiteravens20/darknode/internal/store"
)

// frameOn writes contracts to frame Ann Clerk on the test register, one for
// each piece of evidence given, numbered from 1.
func frameOn(t *testing.T, env *Env, runID int64, evidence ...string) {
	t.Helper()
	var missions []store.Mission
	for _, ev := range evidence {
		missions = append(missions, store.Mission{
			RunID: runID, Kind: MissionFrame, Target: register, Person: "Ann Clerk", Evidence: ev,
			Client: "Somebody", Difficulty: "TRIVIAL", Reward: 800, ReputationGain: 1,
			State: store.MissionAvailable, CreatedAt: env.Now(),
		})
	}
	if err := env.Store.AddMissions(context.Background(), missions); err != nil {
		t.Fatal(err)
	}
}

// TestEvidenceIsPlantedWithRoot walks `plant`: the evidence comes with the
// contract and waits on the gateway; it is planted with root, anywhere the
// player likes, once; it is then a file of the server like any other that
// cannot be taken back; and planting is the heaviest act in the log.
func TestEvidenceIsPlantedWithRoot(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	frameOn(t, env, run.ID, "payments.csv")

	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "Taken on: frame Ann Clerk on Test Social Register") ||
		!strings.Contains(out, "The client sent payments.csv to your gateway") || strings.Contains(out, "/home/aclerk") {
		t.Errorf("taking the contract on:\n%s", out)
	}
	if out := say(t, env, p, ctx, "status"); !strings.Contains(out, "payments.csv (evidence)") {
		t.Errorf("status shows the gateway as:\n%s", out)
	}

	// Evidence is meant for one machine.
	onTarget(t, env, e, now, account, "fort-main")
	if out := say(t, env, p, ctx, "plant payments.csv /tmp"); !strings.Contains(out, "payments.csv is meant for Test Social Register") {
		t.Errorf("planting on the wrong machine:\n%s", out)
	}
	if _, err := e.Disconnect(account); err != nil {
		t.Fatal(err)
	}

	// Without root nothing is planted.
	target, _ := env.World.ServerByID(register)
	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	if out := say(t, env, p, ctx, "plant payments.csv /home/bkeeper"); !strings.Contains(out, "Not without root") {
		t.Errorf("planting without root:\n%s", out)
	}
	if _, err := e.Disconnect(account); err != nil {
		t.Fatal(err)
	}
	onTarget(t, env, e, now, account, register)

	for line, want := range map[string]string{
		"plant payments.csv":                  "Usage",
		"plant letters.txt /home/aclerk":      "no evidence called",
		"plant payments.csv home/bkeeper":     "a whole path from /",
		"plant payments.csv /home/../home":    "a whole path from /",
		"plant rota.txt /home/aclerk":         "no evidence called",
		"plant payments.csv /home/aclerk/../": "a whole path from /",
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%q answered:\n%s\nwant %q", line, out, want)
		}
	}

	// Planted among the wrong person's files, the evidence is used all the
	// same: the plant says nothing of whose files they are.
	r, err := env.Execute(ctx, p, "plant payments.csv /home/bkeeper")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Changed || !strings.Contains(text(r), "payments.csv is in /home/bkeeper now") || strings.Contains(text(r), "Ann Clerk") {
		t.Errorf("the plant answered %v:\n%s", r.Changed, text(r))
	}
	if tr, _ := e.Trace(account); tr == nil {
		t.Error("planting evidence started no trace")
	}
	if out := say(t, env, p, ctx, "plant payments.csv /home/aclerk"); !strings.Contains(out, "no evidence called") {
		t.Errorf("planting the same evidence twice:\n%s", out)
	}
	if out := say(t, env, p, ctx, "status"); strings.Contains(out, "payments.csv") {
		t.Errorf("planted evidence is still on the gateway:\n%s", out)
	}

	// It is a file of the server now.
	if out := say(t, env, p, ctx, "ls"); !strings.Contains(out, "/home/bkeeper/payments.csv") || !strings.Contains(out, "planted by you") {
		t.Errorf("ls after planting:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cat /home/bkeeper/payments.csv"); !strings.Contains(out, "Pensions paid to the dead") {
		t.Errorf("reading what was planted:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cp /home/bkeeper/payments.csv"); !strings.Contains(out, "You planted that yourself") {
		t.Errorf("copying what was planted:\n%s", out)
	}
	if out := say(t, env, p, ctx, "plant payments.csv /home/bkeeper"); !strings.Contains(out, "no evidence called") {
		t.Errorf("planting over what was planted:\n%s", out)
	}
	files, err := env.filesOn(ctx, run, target, true)
	if err != nil {
		t.Fatal(err)
	}
	planted := 0
	for _, f := range files {
		if f.Planted {
			planted++
			if f.Path != "/home/bkeeper/payments.csv" || f.SizeMB != 1 || f.OnGateway {
				t.Errorf("the panel sees the planted file as %+v", f)
			}
		}
	}
	if planted != 1 {
		t.Errorf("the panel sees %d planted files", planted)
	}

	logs, err := env.Store.LogsOn(ctx, run.ID, register)
	if err != nil {
		t.Fatal(err)
	}
	var plants []store.LogEntry
	for _, l := range logs {
		if l.Action == ActionPlant {
			plants = append(plants, l)
		}
	}
	if len(plants) != 1 || plants[0].Severity != 4 {
		t.Errorf("the plant went into the log as %+v", plants)
	}
}

// TestAContractToFrameSomebodyIsDoneAmongTheirFiles: what counts is a copy
// still standing among the person's own files, in a directory of theirs at
// any depth; one planted elsewhere or destroyed since frames nobody.
func TestAContractToFrameSomebodyIsDoneAmongTheirFiles(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	frameOn(t, env, run.ID, "payments.csv", "letters.txt", "diary.txt")
	for _, n := range []string{"1", "2", "3"} {
		say(t, env, p, ctx, "mission accept "+n)
	}
	if out := say(t, env, p, ctx, "mission submit 3"); !strings.Contains(out, "diary.txt is still on your gateway") {
		t.Errorf("handing in what was never planted:\n%s", out)
	}
	onTarget(t, env, e, now, account, register)

	say(t, env, p, ctx, "plant payments.csv /home/bkeeper")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "No copy of payments.csv is among Ann Clerk's own files") {
		t.Errorf("handing in evidence planted on somebody else:\n%s", out)
	}

	say(t, env, p, ctx, "plant letters.txt /home/aclerk")
	say(t, env, p, ctx, "rm /home/aclerk/letters.txt")
	if out := say(t, env, p, ctx, "mission submit 2"); !strings.Contains(out, "No copy of letters.txt is among Ann Clerk's own files") {
		t.Errorf("handing in evidence destroyed since:\n%s", out)
	}

	say(t, env, p, ctx, "plant diary.txt /home/aclerk/old/drafts")
	if out := say(t, env, p, ctx, "mission submit 3"); !strings.Contains(out, "Delivered") || !strings.Contains(out, "$800") {
		t.Errorf("handing in evidence among her files:\n%s", out)
	}
	// Another contract's evidence among her files does not deliver this one.
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "No copy of payments.csv is among Ann Clerk's own files") {
		t.Errorf("handing in on the strength of another contract's evidence:\n%s", out)
	}
}

// TestTheContractShowsItsEvidence: the panel's view of a contract to frame
// somebody names the person, and once it is taken on, the evidence and
// whether it is still on the gateway.
func TestTheContractShowsItsEvidence(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	frameOn(t, env, run.ID, "diary.txt")
	view := func() ContractView {
		t.Helper()
		missions, err := env.Store.MissionsOfRun(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		planted, err := env.Store.PlantedEvidence(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		views, err := env.contractViews(ctx, run, missions, planted)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range views {
			if v.Number == 1 {
				return v
			}
		}
		t.Fatal("no contract 1")
		return ContractView{}
	}
	if v := view(); v.Person != "Ann Clerk" || v.Work != "frame Ann Clerk" || v.Evidence != nil {
		t.Errorf("on offer the contract reads %+v", v)
	}
	say(t, env, p, ctx, "mission accept 1")
	if v := view(); v.Evidence == nil || *v.Evidence != (EvidenceView{Name: "diary.txt", SizeMB: 2, Held: true, Price: 200}) {
		t.Errorf("taken on, the contract reads %+v", v)
	}
	onTarget(t, env, e, now, account, register)
	say(t, env, p, ctx, "plant diary.txt /home/aclerk")
	if v := view(); v.Evidence == nil || v.Evidence.Held {
		t.Errorf("once planted, the contract reads %+v", v.Evidence)
	}
}

// TestTheBoardFramesOnlyWithEvidenceUnused: a contract to frame somebody
// names a person with evidence against them, never one with none, and never
// evidence the run has planted already.
func TestTheBoardFramesOnlyWithEvidenceUnused(t *testing.T) {
	env, p, ctx := start(t)
	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	run.Reputation = 25 // every band, the register's included
	draw := func(framed map[string]bool) []store.Mission {
		var drawn []store.Mission
		for seed := range uint64(400) {
			st := boardState{taken: map[string]bool{}, gone: map[string]bool{}, holds: map[string]string{}, framed: framed}
			if m, ok := env.drawMission(run, rand.New(rand.NewPCG(seed, 1)), st); ok && m.Kind == MissionFrame {
				drawn = append(drawn, m)
			}
		}
		return drawn
	}
	asked := map[string]bool{}
	for _, m := range draw(map[string]bool{}) {
		if m.Target != register || m.Person != "Ann Clerk" || m.File != "" {
			t.Errorf("a frame was drawn as %+v", m)
		}
		asked[m.Evidence] = true
	}
	for _, want := range []string{"payments.csv", "letters.txt", "diary.txt"} {
		if !asked[want] {
			t.Errorf("the board never sent %s; it sent %v", want, asked)
		}
	}
	used := map[string]bool{register + "\x00payments.csv": true, register + "\x00letters.txt": true}
	for _, m := range draw(used) {
		if m.Evidence != "diary.txt" {
			t.Fatalf("the board sent evidence already planted: %+v", m)
		}
	}
	used[register+"\x00diary.txt"] = true
	if drawn := draw(used); len(drawn) != 0 {
		t.Fatalf("the board framed somebody with no evidence left: %+v", drawn[0])
	}
}

// TestEvidenceIsNotPlantedOverAFile: a path that holds a file holds nothing
// else.
func TestEvidenceIsNotPlantedOverAFile(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	frameOn(t, env, run.ID, "letters.txt", "letters.txt")
	say(t, env, p, ctx, "mission accept 1")
	say(t, env, p, ctx, "mission accept 2")
	onTarget(t, env, e, now, account, register)
	say(t, env, p, ctx, "plant letters.txt /home/aclerk")
	if out := say(t, env, p, ctx, "plant letters.txt /home/aclerk"); !strings.Contains(out, "There is a file at /home/aclerk/letters.txt already") {
		t.Errorf("planting over planted evidence:\n%s", out)
	}
}

// TestEvidenceGoesWithAContractDropped: dropping the contract takes its
// evidence off the gateway; what was planted stays where it was put.
func TestEvidenceGoesWithAContractDropped(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	frameOn(t, env, run.ID, "payments.csv", "diary.txt")
	say(t, env, p, ctx, "mission accept 1")
	say(t, env, p, ctx, "mission accept 2")
	say(t, env, p, ctx, "mission abandon 1")
	if out := say(t, env, p, ctx, "status"); strings.Contains(out, "payments.csv") || !strings.Contains(out, "diary.txt (evidence)") {
		t.Errorf("after dropping the contract the gateway holds:\n%s", out)
	}
	onTarget(t, env, e, now, account, register)
	if out := say(t, env, p, ctx, "plant payments.csv /home/aclerk"); !strings.Contains(out, "no evidence called") {
		t.Errorf("planting the evidence of a dropped contract:\n%s", out)
	}
	say(t, env, p, ctx, "plant diary.txt /home/aclerk")
	say(t, env, p, ctx, "mission abandon 2")
	if out := say(t, env, p, ctx, "ls"); !strings.Contains(out, "/home/aclerk/diary.txt") {
		t.Errorf("planted evidence left with the contract:\n%s", out)
	}
}

// TestAnotherCopyOfEvidenceCostsAQuarter: once every copy the client sent is
// planted, another costs a quarter of what the contract pays, in money the
// player has, dirty money when the clean runs out; it is not sold while a
// copy waits on the gateway, nor once one is where it should be. A copy can
// go where a destroyed one stood.
func TestAnotherCopyOfEvidenceCostsAQuarter(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	frameOn(t, env, run.ID, "payments.csv")
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: register, File: "/pub/notice.txt",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 400, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	say(t, env, p, ctx, "mission accept 2")
	if out := say(t, env, p, ctx, "mission evidence 2"); !strings.Contains(out, "came with no evidence") {
		t.Errorf("buying evidence for a theft:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission evidence 1"); !strings.Contains(out, "payments.csv is still on your gateway") {
		t.Errorf("buying a copy while one waits:\n%s", out)
	}
	onTarget(t, env, e, now, account, register)

	say(t, env, p, ctx, "plant payments.csv /home/bkeeper")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Another costs $200: `mission evidence 1`") {
		t.Errorf("handing in a misplaced piece:\n%s", out)
	}
	before := balance(mustRun(t, env, account))
	if before >= 200 {
		t.Fatalf("the test wants a player poorer than the copy, and they have $%d", before)
	}
	if out := say(t, env, p, ctx, "mission evidence 1"); !strings.Contains(out, "costs $200 and you have $"+money(before)) {
		t.Errorf("buying a copy without the money:\n%s", out)
	}
	if err := env.Store.Credit(ctx, run.ID, 1000, 0); err != nil {
		t.Fatal(err)
	}
	r, err := env.Execute(ctx, p, "mission evidence 1")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Changed || !strings.Contains(text(r), "The client sends another payments.csv for $200") {
		t.Errorf("buying a copy answered %v:\n%s", r.Changed, text(r))
	}
	if got := balance(mustRun(t, env, account)); got != before+1000-200 {
		t.Errorf("after the copy the player has $%d, want $%d", got, before+1000-200)
	}
	if out := say(t, env, p, ctx, "status"); !strings.Contains(out, "payments.csv (evidence)") {
		t.Errorf("the copy is not on the gateway:\n%s", out)
	}

	// Planted right, destroyed, and bought and planted right again, in the
	// very place the destroyed one stood.
	say(t, env, p, ctx, "plant payments.csv /home/aclerk")
	if out := say(t, env, p, ctx, "mission evidence 1"); !strings.Contains(out, "among Ann Clerk's own files already") {
		t.Errorf("buying a copy with one in place:\n%s", out)
	}
	say(t, env, p, ctx, "rm /home/aclerk/payments.csv")
	*now = now.Add(Tick)
	holding(t, env, p, 0, 100)
	if out := say(t, env, p, ctx, "mission evidence 1"); !strings.Contains(out, "costs $200 and you have $0 clean and $100 dirty.") {
		t.Errorf("buying a copy without the money, dirty money held:\n%s", out)
	}
	holding(t, env, p, 0, 500)
	if out := say(t, env, p, ctx, "mission evidence 1"); !strings.Contains(out, "The client sends another payments.csv for $200.") ||
		!strings.Contains(out, "$200 of it was dirty money. Your bank's attention: 1.") {
		t.Errorf("buying a copy with dirty money:\n%s", out)
	}
	*now = now.Add(Tick)
	if out := say(t, env, p, ctx, "plant payments.csv /home/aclerk"); !strings.Contains(out, "is in /home/aclerk now") {
		t.Errorf("planting where a destroyed copy stood:\n%s", out)
	}
	if out := say(t, env, p, ctx, "ls"); strings.Count(out, "/home/aclerk/payments.csv") != 1 {
		t.Errorf("ls after planting again:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered") {
		t.Errorf("handing in the copy planted again:\n%s", out)
	}
}

// mustRun is the account's run as it stands.
func mustRun(t *testing.T, env *Env, account int64) *store.Run {
	t.Helper()
	run, err := env.Store.ActiveRun(context.Background(), account)
	if err != nil || run == nil {
		t.Fatalf("no run (%v)", err)
	}
	return run
}

// TestNoCopyIsSoldPastTheDeadline: a contract out of time is closed when the
// player comes to buy another copy for it, and nothing is paid.
func TestNoCopyIsSoldPastTheDeadline(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionFrame, Target: register, Person: "Ann Clerk", Evidence: "payments.csv",
		Client: "Somebody", Difficulty: "EASY", Reward: 2000, ReputationGain: 2,
		Deadline: 72 * GameHour, State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.Credit(ctx, run.ID, 5000, 0); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	onTarget(t, env, e, now, account, register)
	say(t, env, p, ctx, "plant payments.csv /home/bkeeper")
	before := balance(mustRun(t, env, account))
	if err := env.Store.AddExposure(ctx, []int64{account}, 72*GameHour+1); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission evidence 1"); !strings.Contains(out, "past the deadline") {
		t.Errorf("buying a copy out of time:\n%s", out)
	}
	if got := balance(mustRun(t, env, account)); got != before {
		t.Errorf("the player paid for it: $%d, then $%d", before, got)
	}
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if missions[0].State != store.MissionFailed || missions[0].EvidenceCopies != 1 {
		t.Errorf("the contract was left %s with %d copies", missions[0].State, missions[0].EvidenceCopies)
	}
}
