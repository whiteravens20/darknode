// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
)

// What a line in a server's log says was done. Every node of a route writes
// down where the traffic came from; the target writes down the connection and
// each privileged act after it.
const (
	ActionRelay    = "RELAY"
	ActionConnect  = "CONNECT"
	ActionRoot     = "ROOT"
	ActionRead     = "READ"
	ActionCopy     = "COPY"
	ActionDelete   = "DELETE"
	ActionEdit     = "EDIT"
	ActionPlant    = "PLANT"
	ActionDecrypt  = "DECRYPT"
	ActionTransfer = "TRANSFER"
	ActionKill     = "KILL"
	ActionShutdown = "SHUTDOWN"
	ActionClear    = "CLEAR"
	ActionPurge    = "PURGE"
	ActionSocial   = "SOCIAL"
)

// logWiper is the program that clears a log, and its version decides how
// clean the job is.
const logWiper = "log_wiper"

// logEditor is the program that changes where a line of a log says it came
// from; its version decides how far it reaches and whether the change shows.
const logEditor = "log_editor"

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
	edit := len(c.args) > 0 && c.args[0] == "edit"
	if len(c.args) > 0 && !wipe && !edit {
		return errorResult("Usage: log, log wipe, or log edit <#> <ip>"), nil
	}
	if !c.conn.Root {
		return errorResult("Not without root here. The log is not yours to read yet."), nil
	}
	if wipe {
		return e.wipeLog(ctx, c)
	}
	if edit {
		return e.editLog(ctx, c)
	}

	entries, err := e.logOn(ctx, c.run, c.conn.Target)
	if err != nil {
		return Result{}, err
	}
	if len(entries) == 0 {
		return Result{Lines: []Line{
			{Text: fmt.Sprintf("Nothing in the log on %s.", c.conn.Target.Name), Kind: KindOK},
		}}, nil
	}
	// A server a line came from is one more address the run knows.
	noted, err := e.noteAddresses(ctx, c.run, entries)
	if err != nil {
		return Result{}, err
	}
	var rows [][]string
	others := false
	for _, entry := range entries {
		what, from, state := entry.Action, entry.From, entry.State
		switch entry.State {
		case LineDeleted:
			what, from, state = "—", "—", "entry deleted"
		case LineOrdinary:
			state = "looks ordinary"
		}
		if !entry.Yours {
			state, others = "not yours", true
		}
		if entry.Edited {
			state += ", edited"
		}
		rows = append(rows, []string{fmt.Sprint(entry.Number), FormatWorldTime(entry.When), what, from, state})
	}
	out := Result{Lines: tableLines([]string{"#", "WHEN", "WHAT", "FROM", "STATE"}, KindHead, rows)}
	out.Lines = append(out.Lines, Line{
		Text: "  Your lines are the only evidence you were here. `log wipe` clears them.",
		Kind: KindDim,
	})
	if others {
		out.Lines = append(out.Lines, Line{
			Text: "  The rest are somebody else's. `log edit <#> <ip>` changes where a line says it came from.",
			Kind: KindDim,
		})
	}
	out.Lines = append(out.Lines, noted...)
	out.Changed = len(noted) > 0
	return out, nil
}

// editLog sets the LogEditor to work on one line of the log on the server the
// player is on, theirs or somebody else's: once it is done, the line says it
// came from the address given. An investigation reads where a line says it
// came from, so a line of the player's sent somewhere they never were takes
// the trail there, where it ends.
func (e *Env) editLog(ctx context.Context, c cmd) (Result, error) {
	usage := errorResult("Usage: log edit <#> <ip>")
	if len(c.args) != 3 {
		return usage, nil
	}
	number, err := strconv.Atoi(c.args[1])
	if err != nil || number < 1 {
		return usage, nil
	}
	ip, ok := addr(c.args[2])
	if !ok {
		return errorResult(fmt.Sprintf("%q is not an address. `log edit <#> <ip>` takes one like 203.0.113.50.", c.args[2])), nil
	}
	sw, ok := e.World.SoftwareByID(logEditor)
	if !ok {
		return e.missingTool(logEditor), nil
	}
	lines, err := e.logOn(ctx, c.run, c.conn.Target)
	if err != nil {
		return Result{}, err
	}
	if number > len(lines) {
		return errorResult(fmt.Sprintf("There is no line %d in this log. `log` lists them.", number)), nil
	}
	line := lines[number-1]
	if line.State != LineStands {
		return errorResult(fmt.Sprintf("Line %d was cleared: there is nothing left on it to change.", number)), nil
	}
	if line.From == ip.String() {
		return errorResult(fmt.Sprintf("Line %d says it came from %s already.", number, ip)), nil
	}
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	version := toolVersion(c.run, logEditor)
	switch _, err := live.StartEdit(c.p.AccountID, c.run, sw, version, editing{ref: line.ref, number: number, source: ip.String()}); {
	case errors.Is(err, ErrToolRunning):
		return errorResult("The LogEditor is already at work here."), nil
	case errors.Is(err, ErrTooManyTools):
		return errorResult(fmt.Sprintf("Only %d program(s) fit in this gateway's memory at once.",
			maxParallel(c.run.Gateway))), nil
	case errors.Is(err, ErrNotEnoughCPU):
		return errorResult("The LogEditor needs a faster processor than this gateway has."), nil
	case errors.Is(err, ErrNotEnoughRAM):
		return errorResult("The LogEditor needs more memory than this gateway has."), nil
	case errors.Is(err, ErrToolTooWeak):
		v, _ := sw.Version(version)
		return errorResult(fmt.Sprintf("LogEditor v%d works on servers up to security %d, and this one is beyond it. `shop` sells versions that reach further.",
			version, v.Reach)), nil
	case errors.Is(err, ErrToolNotInstalled):
		return e.missingTool(logEditor), nil
	case errors.Is(err, ErrNoConnection):
		return errorResult("You are not connected to anything. Type `connect <ip>`."), nil
	case err != nil:
		return Result{}, err
	}
	running := 1
	if conn := live.Connection(c.p.AccountID); conn != nil {
		running = len(conn.tools)
	}
	seconds := editLineWork() / (float64(c.conn.cpuMHz) / float64(running))
	return Result{Lines: []Line{{
		Text: fmt.Sprintf("LogEditor v%d set to work on line %d — about %s.", version, number,
			roundSeconds(time.Duration(seconds*float64(time.Second)))),
		Kind: KindOK,
	}}}, nil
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
