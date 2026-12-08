// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
)

// What a line in a server's log says was done. Every node of a route writes
// down where the traffic came from; the target writes down the connection and
// each privileged act after it.
const (
	ActionRelay   = "RELAY"
	ActionConnect = "CONNECT"
	ActionRoot    = "ROOT"
	ActionRead    = "READ"
	ActionCopy    = "COPY"
	ActionDelete  = "DELETE"
	ActionEdit    = "EDIT"
	ActionPlant   = "PLANT"
	ActionDecrypt = "DECRYPT"
)

// logWiper is the program that clears a log, and its version decides how
// clean the job is.
const logWiper = "log_wiper"

// connectionLogs is what a connection writes down as it is made: every relay
// records the node the traffic came from, which is the line an investigation
// follows back, and the target records the connection itself.
//
// A public service writes nothing: reading what it publishes starts no trace
// and no investigation, so there is nothing for a line to be evidence of.
func connectionLogs(conn *Connection, worldTime time.Time) []store.LogEntry {
	if conn.Target.Type().Public() {
		return nil
	}
	// The connection runs gateway → relay 1 → … → relay k → target, while the
	// hops are numbered from the target outwards.
	hops := len(conn.Route)
	out := make([]store.LogEntry, 0, hops+1)
	for i, relay := range conn.Route {
		source := "" // empty means the player's own gateway
		if i > 0 {
			source = conn.Route[i-1].IP.String()
		}
		out = append(out, store.LogEntry{
			Server: relay.ID, HopIndex: hops - i, WorldTime: worldTime,
			Action: ActionRelay, SourceIP: source,
		})
	}
	source := ""
	if hops > 0 {
		source = conn.Route[hops-1].IP.String()
	}
	out = append(out, store.LogEntry{
		Server: conn.Target.ID, HopIndex: 0, WorldTime: worldTime,
		Action: ActionConnect, SourceIP: source,
	})
	return out
}

// logAct writes down one privileged act on the server the player is on, with
// how heavy it was: that is what an investigation weighs a fine against.
func (e *Env) logAct(ctx context.Context, runID int64, conn *Connection, action string, sensitive bool) error {
	if conn.Target.Type().Public() {
		return nil
	}
	source := ""
	if n := len(conn.Route); n > 0 {
		source = conn.Route[n-1].IP.String()
	}
	return e.Store.AddLogs(ctx, runID, []store.LogEntry{{
		Server: conn.Target.ID, HopIndex: 0, WorldTime: e.Clock.Now(e.Now()),
		Action: action, SourceIP: source, Severity: severityOf(action, sensitive),
	}})
}

func (e *Env) logCmd(ctx context.Context, c cmd) (Result, error) {
	wipe := len(c.args) == 1 && c.args[0] == "wipe"
	if len(c.args) > 0 && !wipe {
		return errorResult("Usage: log, or log wipe"), nil
	}
	if !c.conn.Root {
		return errorResult("Not without root here. The log is not yours to read yet."), nil
	}
	if wipe {
		return e.wipeLog(ctx, c)
	}

	entries, err := e.logOn(ctx, c.run, c.conn.Target)
	if err != nil {
		return Result{}, err
	}
	if len(entries) == 0 {
		return Result{Lines: []Line{
			{Text: fmt.Sprintf("Nothing of yours in the log on %s.", c.conn.Target.Name), Kind: KindOK},
		}}, nil
	}
	var rows [][]string
	for _, entry := range entries {
		what, from, state := entry.Action, entry.From, entry.State
		switch entry.State {
		case LineDeleted:
			what, from, state = "—", "—", "entry deleted"
		case LineOrdinary:
			state = "looks ordinary"
		}
		rows = append(rows, []string{FormatWorldTime(entry.When), what, from, state})
	}
	out := Result{Lines: tableLines([]string{"WHEN", "WHAT", "FROM", "STATE"}, KindHead, rows)}
	out.Lines = append(out.Lines, Line{
		Text: "  These lines are the only evidence you were here. `log wipe` clears them.",
		Kind: KindDim,
	})
	return out, nil
}

// wipeLog sets the LogWiper to work on this run's lines on the server the
// player is on. It clears them one at a time, as the processor allows, and
// leaving before it is done leaves the rest standing. Clearing the log of a
// hop the trace has not reached yet breaks the trail it is following, which
// is the one way out once an administrator has cut the player off the target:
// the loop sees to that when the last line goes.
func (e *Env) wipeLog(ctx context.Context, c cmd) (Result, error) {
	version := 0
	for _, i := range c.run.Software {
		if i.Software == logWiper && i.Version > version {
			version = i.Version
		}
	}
	if version == 0 {
		return e.missingTool(logWiper), nil
	}
	entries, err := e.Store.LogsOn(ctx, c.run.ID, c.conn.Target.ID)
	if err != nil {
		return Result{}, err
	}
	lines := 0
	for _, entry := range entries {
		if !entry.Wiped() {
			lines++
		}
	}
	if lines == 0 {
		return Result{Lines: []Line{
			{Text: "Nothing of yours left in this log.", Kind: KindOK},
		}}, nil
	}

	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	sw, ok := e.World.SoftwareByID(logWiper)
	if !ok {
		return e.missingTool(logWiper), nil
	}
	switch _, err := live.StartWipe(c.p.AccountID, c.run, sw, version, lines); {
	case errors.Is(err, ErrToolRunning):
		return errorResult("LogWiper is already at work here."), nil
	case errors.Is(err, ErrTooManyTools):
		return errorResult(fmt.Sprintf("Only %d program(s) fit in this gateway's memory at once.",
			maxParallel(c.run.Gateway))), nil
	case errors.Is(err, ErrNoConnection):
		return errorResult("You are not connected to anything. Type `connect <ip>`."), nil
	case err != nil:
		return Result{}, err
	}
	running := 1
	if conn := live.Connection(c.p.AccountID); conn != nil {
		running = len(conn.tools)
	}
	seconds := float64(lines) * wipeLineWork() / (float64(c.conn.cpuMHz) / float64(running))
	return Result{Changed: true, Lines: []Line{{
		Text: fmt.Sprintf("LogWiper v%d set to work on %d line(s) of yours here — about %s.",
			version, lines, roundSeconds(time.Duration(seconds*float64(time.Second)))),
		Kind: KindOK,
	}}}, nil
}
