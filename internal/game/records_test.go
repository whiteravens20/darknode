// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/whiteravens20/darknode/internal/store"
)

// record is the test world's record and the register it is kept on.
const (
	register = "ssn-register"
	record   = "/records/0001.rec"
)

// TestARecordIsChangedWithRoot walks `edit`: it needs root, a record, a field
// the record has and a value that can be typed; done, it is written down in
// the log like any act against the server, it starts a trace, and `cat` shows
// the new value where the old one stood.
func TestARecordIsChangedWithRoot(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	target, _ := env.World.ServerByID(register)

	// Without root the record is not the player's to change.
	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	if out := say(t, env, p, ctx, "edit "+record+" status=deceased"); !strings.Contains(out, "Not without root") {
		t.Errorf("an edit without root:\n%s", out)
	}
	if _, err := e.Disconnect(account); err != nil {
		t.Fatal(err)
	}
	onTarget(t, env, e, now, account, register)

	for line, want := range map[string]string{
		"edit /pub/notice.txt status=closed":      "is not a record",
		"edit " + record + " colour=green":        "has no field",
		"edit " + record + ` status="say \"hi\""`: "A field takes",
		"edit " + record + " status":              "Usage",
		"edit /nowhere.rec status=deceased":       "No file at",
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%q answered:\n%s\nwant %q", line, out, want)
		}
	}

	// One field changed, and later another: the record was last changed by
	// the second.
	say(t, env, p, ctx, "edit "+record+" status=suspended")
	*now = now.Add(Tick)
	r, err := env.Execute(ctx, p, "edit "+record+` employer="Home Bank"`)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Changed || !strings.Contains(text(r), `employer in /records/0001.rec now reads "Home Bank"`) {
		t.Errorf("the edit answered %v:\n%s", r.Changed, text(r))
	}
	// The answer is the record as it reads now, its fields marked as fields.
	if !slices.Contains(r.Lines, Line{Text: "  employer: Home Bank", Kind: KindField}) {
		t.Errorf("the record after the edit:\n%+v", r.Lines)
	}
	read, err := env.Execute(ctx, p, "cat "+record)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(read.Lines, Line{Text: "  employer: Home Bank", Kind: KindField}) ||
		!slices.Contains(read.Lines, Line{Text: "  status: suspended", Kind: KindField}) {
		t.Errorf("cat shows the record as:\n%+v", read.Lines)
	}
	// The panel's view of the server says when the record was changed, so a
	// panel showing it can tell it is out of date; no other file has a date.
	files, err := env.filesOn(ctx, run, target, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Path == record && (f.EditedAt == nil || !f.EditedAt.Equal(env.Now())) {
			t.Errorf("the record's view says it was changed at %v, want %v", f.EditedAt, env.Now())
		}
		if f.Path != record && f.EditedAt != nil {
			t.Errorf("%s was never changed, but its view says %v", f.Path, f.EditedAt)
		}
	}

	logs, err := env.Store.LogsOn(ctx, run.ID, register)
	if err != nil {
		t.Fatal(err)
	}
	var edits []store.LogEntry
	for _, l := range logs {
		if l.Action == ActionEdit {
			edits = append(edits, l)
		}
	}
	if len(edits) != 2 || edits[0].Severity != 3 || edits[1].Severity != 3 {
		t.Errorf("the edits went into the log as %+v", edits)
	}
	if tr, _ := e.Trace(account); tr == nil {
		t.Error("changing a record started no trace")
	}
}

// TestAContractToChangeDataIsDoneByChangingIt: the value written after the
// contract was taken on is what counts, not one written before, and only
// while the record is still there.
func TestAContractToChangeDataIsDoneByChangingIt(t *testing.T) {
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
		RunID: run.ID, Kind: MissionChange, Target: register, File: record, Field: "status", Value: "deceased",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 700, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}, {
		RunID: run.ID, Kind: MissionChange, Target: register, File: record, Field: "employer", Value: "Home Bank",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 700, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}, {
		RunID: run.ID, Kind: MissionChange, Target: register, File: record, Field: "status", Value: "suspended",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 700, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	onTarget(t, env, e, now, account, register)

	// Written before the contract was taken on, the value does not count.
	say(t, env, p, ctx, "edit "+record+` employer="Home Bank"`)
	*now = now.Add(Tick)
	say(t, env, p, ctx, "mission accept 2")
	if out := say(t, env, p, ctx, "mission submit 2"); !strings.Contains(out, "written before you took the contract") {
		t.Errorf("submitting what was written beforehand:\n%s", out)
	}

	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "Taken on: set status to deceased in "+record) {
		t.Fatalf("accepting the contract:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, `does not read "deceased" yet`) {
		t.Errorf("submitting without having done it:\n%s", out)
	}
	*now = now.Add(Tick)
	say(t, env, p, ctx, "edit "+record+" status=deceased")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered") || !strings.Contains(out, "$700") {
		t.Errorf("submitting after doing it:\n%s", out)
	}

	// A record changed and then destroyed reads nothing.
	say(t, env, p, ctx, "mission accept 3")
	*now = now.Add(Tick)
	say(t, env, p, ctx, "edit "+record+" status=suspended")
	say(t, env, p, ctx, "rm "+record)
	if out := say(t, env, p, ctx, "mission submit 3"); !strings.Contains(out, "a record that is gone reads nothing") {
		t.Errorf("submitting a change to a record destroyed since:\n%s", out)
	}
	// Its owner puts its own copy back, without the change; written again,
	// the change counts.
	play(t, env, account, BackupAfter)
	if out := say(t, env, p, ctx, "mission submit 3"); !strings.Contains(out, `does not read "suspended" yet`) {
		t.Errorf("submitting a change to a record back from its owner's backup:\n%s", out)
	}
	*now = now.Add(Tick)
	say(t, env, p, ctx, "edit "+record+" status=suspended")
	if out := say(t, env, p, ctx, "mission submit 3"); !strings.Contains(out, "Delivered") {
		t.Errorf("submitting the change written again into the record back:\n%s", out)
	}
}

// TestTheBoardAsksForChangesARecordCanTake: a contract to change data asks
// for one of the values the field may be given, never the one it holds in
// this run, and never on a record this run destroyed.
func TestTheBoardAsksForChangesARecordCanTake(t *testing.T) {
	env, p, ctx := start(t)
	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	run.Reputation = 25 // every band, the register's included
	draw := func(holds map[string]string, gone map[string]bool) []store.Mission {
		var drawn []store.Mission
		for seed := range uint64(400) {
			st := boardState{taken: map[string]bool{}, gone: gone, holds: holds}
			if m, ok := env.drawMission(run, rand.New(rand.NewPCG(seed, 1)), st); ok {
				drawn = append(drawn, m)
			}
		}
		return drawn
	}
	asked := map[string]bool{}
	for _, m := range draw(map[string]string{}, map[string]bool{}) {
		if m.Kind != MissionChange {
			continue
		}
		asked[m.Field+"="+m.Value] = true
		if m.Target != register || m.File != record {
			t.Errorf("a change was asked of %s %s", m.Target, m.File)
		}
	}
	for _, want := range []string{"status=deceased", "status=suspended", "employer=Home Bank"} {
		if !asked[want] {
			t.Errorf("the board never asked for %s; it asked for %v", want, asked)
		}
	}

	// A value the field holds already is not asked for.
	holds := map[string]string{register + "\x00" + record + "\x00status": "deceased"}
	for _, m := range draw(holds, map[string]bool{}) {
		if m.Kind == MissionChange && m.Field == "status" && m.Value == "deceased" {
			t.Fatal("the board asked for a value the field holds already")
		}
	}
	// Nor anything of a record this run destroyed.
	for _, m := range draw(map[string]string{}, map[string]bool{register + "\x00" + record: true}) {
		if m.Kind == MissionChange {
			t.Fatalf("the board asked for a change to a record that is gone: %+v", m)
		}
	}
}
