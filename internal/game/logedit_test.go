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

// editorWorld is the test world with a LogEditor in three versions — the
// first reaching security 4, the second 7, the third every server — and
// somebody else's visits in Fort Holdings' log: two lines from 203.0.113.77
// and one from 203.0.113.88, all before the world began.
func editorWorld(t *testing.T) *world.World {
	t.Helper()
	w, err := world.Load(editorFiles(t))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// editorFiles are the files editorWorld is loaded from.
func editorFiles(t *testing.T) fstest.MapFS {
	t.Helper()
	files := testCatalogue()
	sw := string(files["software.yaml"].Data) + `
  - id: log_editor
    name: LogEditor
    description: Changes where a line of a log says it came from.
    versions:
      - { version: 1, price: 1500, size_mb: 2, cpu_mhz: 0, ram_mb: 0, reach: 4 }
      - { version: 2, price: 4000, size_mb: 3, cpu_mhz: 0, ram_mb: 0, reach: 7 }
      - { version: 3, price: 10000, size_mb: 4, cpu_mhz: 0, ram_mb: 0 }
`
	files["software.yaml"] = &fstest.MapFile{Data: []byte(sw)}
	fort := string(files["orgs/fort.yaml"].Data)
	old := "    files:\n      - { path: /data/ledger.db, size_mb: 50000, sensitive: true, content: The ledger. }\n"
	if !strings.Contains(fort, old) {
		t.Fatal("the test catalogue's Fort Holdings is not as this test expects")
	}
	fort = strings.Replace(fort, old, `    log:
      - { when: "2048-12-28T03:12:00Z", action: CONNECT, from: 203.0.113.77 }
      - { when: "2048-12-28T03:14:00Z", action: COPY, from: 203.0.113.77 }
      - { when: "2048-12-30T22:40:00Z", action: READ, from: 203.0.113.88 }
`+old, 1)
	files["orgs/fort.yaml"] = &fstest.MapFile{Data: []byte(fort)}
	return files
}

// editorSetup is an agent in editorWorld with root on Fort Holdings and the
// LogEditor in the version given (none for 0), connected to Fort Holdings
// straight from the gateway.
func editorSetup(t *testing.T, version int) (*Env, *Engine, *time.Time, Player, *recorder) {
	t.Helper()
	return editorSetupIn(t, editorWorld(t), version)
}

// editorSetupIn is editorSetup in the world given.
func editorSetupIn(t *testing.T, w *world.World, version int) (*Env, *Engine, *time.Time, Player, *recorder) {
	t.Helper()
	env, now, accounts := engineEnvIn(t, w, "agent")
	rec := &recorder{}
	e := NewEngine(env, rec, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	run := mustRun(t, env, p.AccountID)
	if version > 0 {
		if err := env.Store.InstallSoftware(ctx, run.ID, logEditor, version); err != nil {
			t.Fatal(err)
		}
	}
	rootOn(t, env, p, "fort-main")
	e.Join(p.AccountID)
	connectTo(t, env, e, now, p, "172.16.0.9")
	return env, e, now, p, rec
}

// TestTheLogEditorChangesWhereALineSaysItCameFrom: the log numbers its lines,
// somebody else's before the run's own; the LogEditor takes a second over a
// line on the starting gateway, starts no trace, and leaves the line saying
// it came from the address given — marked edited by the first version, and
// somebody else's line as well as the run's own.
func TestTheLogEditorChangesWhereALineSaysItCameFrom(t *testing.T) {
	env, e, now, p, rec := editorSetup(t, 1)
	ctx := context.Background()
	out := say(t, env, p, ctx, "log")
	for _, want := range []string{"#", "203.0.113.77", "203.0.113.88", "not yours", "your gateway", "log edit <#> <ip>"} {
		if !strings.Contains(out, want) {
			t.Errorf("the log lacks %q:\n%s", want, out)
		}
	}
	lines := strings.Split(out, "\n")
	// The header, the three lines of somebody else's, then the run's own.
	if len(lines) < 5 || !strings.HasPrefix(strings.TrimSpace(lines[4]), "4") || !strings.Contains(lines[4], "your gateway") {
		t.Errorf("the run's own line is not the fourth:\n%s", out)
	}

	if out := say(t, env, p, ctx, "log edit 4 203.0.113.99"); !strings.Contains(out, "LogEditor v1 set to work on line 4 — about 1.0 s.") {
		t.Errorf("setting the LogEditor to work:\n%s", out)
	}
	if tr, _ := e.Trace(p.AccountID); tr != nil {
		t.Error("editing a log started the trace")
	}
	if out := say(t, env, p, ctx, "log edit 1 198.51.100.7"); !strings.Contains(out, "already at work") {
		t.Errorf("setting it to work twice:\n%s", out)
	}
	tickFor(env, e, now, 900*time.Millisecond)
	if out := say(t, env, p, ctx, "log"); strings.Contains(out, "203.0.113.99") {
		t.Errorf("the line changed before the second was up:\n%s", out)
	}
	tickFor(env, e, now, 200*time.Millisecond)
	if !alerted(rec, p.AccountID, "LogEditor v1 finished: line 4 of the log of Fort Holdings now says it came from 203.0.113.99.") ||
		!alerted(rec, p.AccountID, "A careful organisation will see through it.") {
		t.Error("the player is not told the edit is done, and that the first version shows")
	}
	out = say(t, env, p, ctx, "log")
	if !strings.Contains(out, "203.0.113.99") || !strings.Contains(out, "stands, edited") || strings.Contains(out, "your gateway") {
		t.Errorf("the edited line reads:\n%s", out)
	}

	// Somebody else's line, with the second version: no mark.
	if err := env.Store.InstallSoftware(ctx, mustRun(t, env, p.AccountID).ID, logEditor, 2); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "log edit 1 198.51.100.7")
	tickFor(env, e, now, 1100*time.Millisecond)
	out = say(t, env, p, ctx, "log")
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "198.51.100.7") && (!strings.Contains(line, "not yours") || strings.Contains(line, "edited")) {
			t.Errorf("somebody else's line edited with the second version reads %q", line)
		}
	}
	if !strings.Contains(out, "198.51.100.7") {
		t.Errorf("somebody else's line was not changed:\n%s", out)
	}
}

// TestAnEditStaysWithItsLine: somebody else's line is known by when it was
// written, so what the LogEditor made of it stays with it when the catalogue
// gains an older line ahead of it.
func TestAnEditStaysWithItsLine(t *testing.T) {
	env, e, now, p, _ := editorSetup(t, 2)
	ctx := context.Background()
	say(t, env, p, ctx, "log edit 2 198.51.100.7") // the COPY from 203.0.113.77
	tickFor(env, e, now, 1100*time.Millisecond)

	files := editorFiles(t)
	fort := strings.Replace(string(files["orgs/fort.yaml"].Data), "    log:\n",
		"    log:\n      - { when: \"2048-12-01T09:00:00Z\", action: READ, from: 198.51.100.200 }\n", 1)
	files["orgs/fort.yaml"] = &fstest.MapFile{Data: []byte(fort)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	env.World = w
	s, _ := w.ServerByID("fort-main")
	lines, err := env.logOn(ctx, mustRun(t, env, p.AccountID), s)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range lines {
		if !l.Yours {
			got[l.When.Format(time.RFC3339)] = l.From
		}
	}
	want := map[string]string{
		"2048-12-01T09:00:00Z": "198.51.100.200",
		"2048-12-28T03:12:00Z": "203.0.113.77",
		"2048-12-28T03:14:00Z": "198.51.100.7",
		"2048-12-30T22:40:00Z": "203.0.113.88",
	}
	if !maps.Equal(got, want) {
		t.Errorf("after the catalogue gained a line the log says %v, want %v", got, want)
	}
}

// TestTheLogEditorIsRefused: a line that is not there, an address that is
// not one, a line cleared already, a line that says so already, no program,
// and a server beyond the version's reach — each refused before anything is
// set to work.
func TestTheLogEditorIsRefused(t *testing.T) {
	ctx := context.Background()
	refused := func(t *testing.T, env *Env, e *Engine, p Player, line, want string) {
		t.Helper()
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s:\n%s\nwant %q", line, out, want)
		}
		if view := e.ConnectionView(p.AccountID); view != nil && len(view.Tools) != 0 {
			t.Errorf("%s: a refused LogEditor is at work: %+v", line, view.Tools)
		}
	}
	t.Run("what is asked", func(t *testing.T) {
		env, e, _, p, _ := editorSetup(t, 1)
		refused(t, env, e, p, "log edit 9 203.0.113.99", "There is no line 9 in this log.")
		refused(t, env, e, p, "log edit 4 nowhere", `"nowhere" is not an address.`)
		refused(t, env, e, p, "log edit 1 203.0.113.77", "Line 1 says it came from 203.0.113.77 already.")
		refused(t, env, e, p, "log edit 4", "Usage: log edit <#> <ip>")
		refused(t, env, e, p, "run log_editor", "LogEditor is not set to work with `run`: `log edit <#> <ip>` uses it.")
	})
	t.Run("a cleared line", func(t *testing.T) {
		env, e, _, p, _ := editorSetup(t, 1)
		run := mustRun(t, env, p.AccountID)
		if _, err := env.Store.WipeLogs(ctx, run.ID, "fort-main", 1); err != nil {
			t.Fatal(err)
		}
		refused(t, env, e, p, "log edit 4 203.0.113.99", "Line 4 was cleared: there is nothing left on it to change.")
	})
	t.Run("without the program", func(t *testing.T) {
		env, e, _, p, _ := editorSetup(t, 0)
		refused(t, env, e, p, "log edit 4 203.0.113.99", "That needs LogEditor, which you do not have.")
	})
	// A world whose shop sells none does not send the player looking.
	t.Run("in a world that sells none", func(t *testing.T) {
		env, e, _, p, _ := editorSetupIn(t, testWorld(t), 0)
		refused(t, env, e, p, "log edit 1 203.0.113.99", "That needs a program the shop does not sell.")
	})
	t.Run("beyond the reach", func(t *testing.T) {
		env, e, now, p, _ := editorSetup(t, 1)
		say(t, env, p, ctx, "disconnect")
		rootOn(t, env, p, "home-bank")
		connectTo(t, env, e, now, p, "172.16.0.1")
		refused(t, env, e, p, "log edit 1 203.0.113.99",
			"LogEditor v1 works on servers up to security 4, and this one is beyond it.")
	})
}

// editAll points every standing line the run left on a server at another
// address, with the version given, as the LogEditor would.
func editAll(t *testing.T, env *Env, run *store.Run, server, to string, version int) {
	t.Helper()
	ctx := context.Background()
	lines, err := env.Store.LogsOn(ctx, run.ID, server)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		if _, err := env.Store.EditLog(ctx, run.ID, l.ID, to, version, env.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

// ipOf is a test world server's address.
func ipOf(t *testing.T, env *Env, id string) string {
	t.Helper()
	s, ok := env.World.ServerByID(id)
	if !ok {
		t.Fatalf("no server %q", id)
	}
	return s.IP.String()
}
