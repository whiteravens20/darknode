// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// TargetView is the server the player is connected to, as `ls` and `log`
// show it: the files on it, and with root the lines this run left in its log.
type TargetView struct {
	IP    string     `json:"ip"`
	Files []FileView `json:"files"`
	// Log is what this run left in the server's log, or null without root:
	// the log is not the player's to read until then.
	Log []LogLineView `json:"log"`
	// Accounts are the accounts a bank's server holds, for a player with
	// root there; null anywhere else.
	Accounts *AccountsView `json:"accounts"`
	// Records are the criminal records the server keeps, or its backup of
	// them, for a player with root there while the file listing them is
	// on it; null anywhere else.
	Records *RecordsView `json:"records"`
	// Staff are the people of the server the player may work on for its
	// password, root or not; empty where there are none.
	Staff []StaffView `json:"staff,omitempty"`
}

// FileView is a file on the server the player is connected to.
type FileView struct {
	Path      string `json:"path"`
	SizeMB    int    `json:"size_mb"`
	Sensitive bool   `json:"sensitive"`
	Encrypted bool   `json:"encrypted"`
	// Readable says the player may read it on this connection.
	Readable bool `json:"readable"`
	// OnGateway says a copy of it is on the player's gateway, and Replaced
	// that the copy is a private key its administrator has replaced since:
	// worth taking again.
	OnGateway bool `json:"on_gateway"`
	Replaced  bool `json:"replaced"`
	// BeforeContract says the copy was taken before a contract the player
	// holds on the file was taken on: it does not count for it, and is
	// worth taking again.
	BeforeContract bool `json:"before_contract"`
	// EditedAt is when this run last wrote into a field of the record, null
	// for a record it never changed and for any other file. A panel showing
	// the record can tell from it that what it shows is out of date.
	EditedAt *time.Time `json:"edited_at"`
	// Planted says it is evidence this run planted.
	Planted bool `json:"planted"`
	// Decrypted says this run decrypted it.
	Decrypted bool `json:"decrypted"`
	// Student is whose transcript the file is, for a player with root on
	// the server, who could read it in the index; empty otherwise.
	Student string `json:"student,omitempty"`
}

// LogLineView is one line of a server's log as the run sees it now: one it
// left itself, or one somebody else left before it. A line of the run's the
// first LogWiper cleared is still there, marked deleted; one the second
// cleared is gone, and not listed at all; one the third cleared reads as an
// ordinary entry of the machine's own.
type LogLineView struct {
	// Number is the line's place in the log as it is shown, the number
	// `log edit` takes.
	Number int `json:"number"`
	// When is the world time the line was written.
	When   time.Time `json:"when"`
	Action string    `json:"action"`
	// From is where the connection came from, as the log has it now.
	From string `json:"from"`
	// State is LineStands, LineDeleted or LineOrdinary.
	State string `json:"state"`
	// Yours says the run left the line; any other is somebody else's.
	Yours bool `json:"yours"`
	// Edited says the line shows it was edited: the first LogEditor's
	// careless work.
	Edited bool `json:"edited"`
	// ref says which line it is, for the LogEditor.
	ref logRef
}

// logRef points at a line of a log: one of the run's own, by its id, or one
// of the catalogue's, by when it was written.
type logRef struct {
	run   int64
	world time.Time
}

// What a line of the player's in a log has become.
const (
	// LineStands is a line as it was written.
	LineStands = "stands"
	// LineDeleted is a line the first LogWiper cleared: its place shows.
	LineDeleted = "deleted"
	// LineOrdinary is a line the third LogWiper replaced with an entry of the
	// machine's own.
	LineOrdinary = "ordinary"
)

// ordinaryEntries are the lines a machine writes by itself, which the third
// LogWiper leaves in place of a player's: nothing about them says the log was
// touched. An empty source is a member of staff, from inside.
var ordinaryEntries = []struct{ action, from string }{
	{"BACKUP", "localhost"},
	{"ROTATE", "localhost"},
	{"LOGIN", ""},
	{"UPDATE", "localhost"},
	{"CHECK", "localhost"},
}

// ordinaryEntry is the entry that stands in for a cleared line: chosen by the
// line's own number, so it reads the same every time the log is shown.
func ordinaryEntry(id int64) (action, from string) {
	n := uint64(id)
	e := ordinaryEntries[n%uint64(len(ordinaryEntries))]
	if e.from == "" {
		e.from = fmt.Sprintf("10.%d.%d.%d", 1+n%9, n/9%250, 2+n/7%250)
	}
	return e.action, e.from
}

// readable reports whether a file may be read on a connection to the server:
// anything with root; without it, what is not sensitive on a public service,
// and what any server publishes under /pub, which is never a secret.
func readable(s *world.Server, root bool, f world.File) bool {
	return root || world.Published(f.Path) || (s.Type().Public() && !f.Sensitive)
}

// filesOn are the files on the server as this run sees them: what it has
// destroyed is not there any more, and what it planted is. `ls` writes its
// table from the same views, so the terminal and the panel never tell the
// files differently.
func (e *Env) filesOn(ctx context.Context, run *store.Run, s *world.Server, root bool) ([]FileView, error) {
	files, err := e.filesOnServer(ctx, run, s)
	if err != nil {
		return nil, err
	}
	taken, err := e.Store.GatewayFiles(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	copied, replaced := map[string]bool{}, map[string]bool{}
	for _, g := range taken {
		if g.Server == s.ID {
			copied[g.Path] = true
			if _, key := e.keyTo(g.Server, g.Path); key && !keyFresh(g, run) {
				replaced[g.Path] = true
			}
		}
	}
	// A copy taken before the contract that wants it was taken on does not
	// count for it: the panel offers to take it again.
	missions, err := e.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	early := map[string]bool{}
	for _, m := range missions {
		if m.State != store.MissionAccepted || !doneByCopy(m) || m.Target != s.ID {
			continue
		}
		for _, g := range taken {
			if g.Server == s.ID && g.Path == m.File && takenBefore(g, m) {
				early[g.Path] = true
			}
		}
	}
	edited, err := e.recordsEdited(ctx, run, s)
	if err != nil {
		return nil, err
	}
	out := []FileView{}
	for _, f := range files {
		v := FileView{
			Path: f.Path, SizeMB: f.SizeMB, Sensitive: f.Sensitive, Encrypted: f.Encrypted,
			Readable: readable(s, root, f.File), OnGateway: !f.Planted && copied[f.Path], Planted: f.Planted,
			Replaced: !f.Planted && replaced[f.Path], Decrypted: f.Decrypted,
			BeforeContract: !f.Planted && early[f.Path],
		}
		if at, ok := edited[f.Path]; ok && !f.Planted {
			v.EditedAt = &at
		}
		if root {
			v.Student = f.Transcript
		}
		out = append(out, v)
	}
	return out, nil
}

// recordsEdited is, for each record on the server this run has written into,
// when it last did. A server without records costs no query.
func (e *Env) recordsEdited(ctx context.Context, run *store.Run, s *world.Server) (map[string]time.Time, error) {
	edited := map[string]time.Time{}
	if !slices.ContainsFunc(s.Files, func(f world.File) bool { return len(f.Fields) > 0 }) {
		return edited, nil
	}
	edits, err := e.Store.FieldEdits(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	for _, ed := range edits {
		if ed.Server == s.ID && ed.EditedAt.After(edited[ed.Path]) {
			edited[ed.Path] = ed.EditedAt
		}
	}
	return edited, nil
}

// logOn are the lines this run left in the server's log. `log` writes its
// table from the same views.
func (e *Env) logOn(ctx context.Context, run *store.Run, s *world.Server) ([]LogLineView, error) {
	entries, err := e.Store.LogsOn(ctx, run.ID, s.ID)
	if err != nil {
		return nil, err
	}
	edits, err := e.Store.WorldLogEdits(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	missions, err := e.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	out := []LogLineView{}
	// What somebody else left comes first: it was there before the run —
	// in the catalogue, or on the way of somebody a contract asks the run
	// to trace.
	for _, line := range append(slices.Clone(s.Log), e.traceLines(run, missions, s)...) {
		v := LogLineView{
			When: line.When, Action: line.Action, From: line.From.String(), State: LineStands,
			ref: logRef{world: line.When},
		}
		if ed, ok := edits[s.ID][line.When.Unix()]; ok {
			v.From, v.Edited = ed.Source, ed.EditedWith == 1
		}
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(a, b LogLineView) int { return a.When.Compare(b.When) })
	for _, entry := range entries {
		v := LogLineView{
			When: entry.WorldTime, Action: entry.Action, From: entry.SourceIP, State: LineStands,
			Yours: true, Edited: entry.EditedWith == 1, ref: logRef{run: entry.ID},
		}
		if v.From == "" {
			v.From = "your gateway"
		}
		switch entry.WipedWith {
		case 0:
		case 1:
			v.Action, v.From, v.State, v.Edited = "", "", LineDeleted, false
		case 2:
			continue
		default:
			v.Action, v.From = ordinaryEntry(entry.ID)
			v.State, v.Edited = LineOrdinary, false
		}
		out = append(out, v)
	}
	for i := range out {
		out[i].Number = i + 1
	}
	return out, nil
}

// targetView is the connected server as the panel shows it, or nil while the
// connection is still coming up: `ls` answers nothing until then either.
func (e *Env) targetView(ctx context.Context, run *store.Run, conn *ConnectionView) (*TargetView, error) {
	if conn == nil || conn.State != string(StateConnected) {
		return nil, nil
	}
	ip, ok := addr(conn.Target.IP)
	if !ok {
		return nil, nil
	}
	s, found := e.World.ServerByIP(ip)
	if !found {
		return nil, nil
	}
	files, err := e.filesOn(ctx, run, s, conn.Root)
	if err != nil {
		return nil, err
	}
	v := &TargetView{IP: conn.Target.IP, Files: files}
	if v.Staff, err = e.staffView(ctx, run, s); err != nil {
		return nil, err
	}
	if conn.Root {
		if v.Log, err = e.logOn(ctx, run, s); err != nil {
			return nil, err
		}
		if s.Accounts != nil {
			if v.Accounts, err = e.accountsView(ctx, run, s); err != nil {
				return nil, err
			}
		}
		if v.Records, err = e.recordsView(ctx, run, s); err != nil {
			return nil, err
		}
	}
	return v, nil
}
