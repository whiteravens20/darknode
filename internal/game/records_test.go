// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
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
		!slices.Contains(read.Lines, Line{Text: "  status: active", Kind: KindField}) {
		t.Errorf("cat shows the record as:\n%+v", read.Lines)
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
	if len(edits) != 1 || edits[0].Severity != 3 {
		t.Errorf("the edit went into the log as %+v", edits)
	}
	if tr, _ := e.Trace(account); tr == nil {
		t.Error("changing a record started no trace")
	}
}
