// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Clearing a criminal record. A criminal database's server keeps people's
// records and lists them in a file of its own; with root there, `record
// clear <person>` clears one. A day after a change the server puts its
// records back from a backup on another server of its own — where, its own
// files say — so a record cleared there alone is back a game day of play
// later. Cleared
// on the backup too, before that, it stays cleared.
//
// Destroying the file that lists them clears every record on it at once,
// louder; destroying the backup's leaves nothing to put them back from.

// recordState is where somebody's record stands in a run.
type recordState struct {
	// cleared says it is cleared on the server that keeps it, and back, for
	// one whose backup is not cleared, how long until the backup puts it
	// back, in seconds of play: zero for one cleared for good.
	cleared bool
	back    int64
	// backup says it is cleared on the backup.
	backup bool
}

// recordsNow is where each record a server keeps stands in the run, by the
// person's name in lower case.
func (e *Env) recordsNow(ctx context.Context, run *store.Run, keeper *world.Server) (map[string]recordState, error) {
	clears, err := e.Store.RecordClears(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	out := map[string]recordState{}
	for _, r := range keeper.Criminal.List {
		out[strings.ToLower(r.Person)] = recordNow(run, keeper, r.Person, clears)
	}
	return out, nil
}

// recordNow is where one person's record stands in the run: a clearing on
// the server that keeps it holds while the backup has not put it back — a
// game day of play — and for good where the backup was cleared before then.
func recordNow(run *store.Run, keeper *world.Server, person string, clears []store.RecordClear) recordState {
	return recordSince(run, keeper, person, clears, 0)
}

// recordSince is where an entry written at a moment of the run's play stands:
// only a clearing made then or later covers it. A record of the world's own is
// there from the first moment.
func recordSince(run *store.Run, keeper *world.Server, person string, clears []store.RecordClear, since int64) recordState {
	var st recordState
	var backedUp []int64
	for _, c := range clears {
		if c.Server == keeper.Criminal.Backup.ID && strings.EqualFold(c.Person, person) && c.Exposure >= since {
			backedUp = append(backedUp, c.Exposure)
		}
	}
	st.backup = len(backedUp) > 0
	for _, c := range clears {
		if c.Server != keeper.ID || !strings.EqualFold(c.Person, person) || c.Exposure < since {
			continue
		}
		restore := c.Exposure + BackupAfter
		if slices.ContainsFunc(backedUp, func(b int64) bool { return b < restore }) {
			return recordState{cleared: true, backup: true}
		}
		if run.ExposureSeconds < restore {
			st.cleared, st.back = true, max(st.back, restore-run.ExposureSeconds)
		}
	}
	return st
}

// keeperOf is the server whose criminal records the server keeps or backs
// up, and whether it is the backup; nil for a server with none.
func keeperOf(s *world.Server) (*world.Server, bool) {
	if s.Criminal != nil {
		return s, false
	}
	if s.BacksUp != nil {
		return s.BacksUp, true
	}
	return nil, false
}

// listOf is the file that lists a server's criminal records: its own, or
// on its backup, the copy there.
func listOf(keeper *world.Server, onBackup bool) string {
	if onBackup {
		return keeper.Criminal.BackupFile
	}
	return keeper.Criminal.File
}

// recordsListed is the server whose criminal records a file on a server
// lists, and whether that is their backup; nil for a file that lists none.
func recordsListed(s *world.Server, path string) (*world.Server, bool) {
	keeper, onBackup := keeperOf(s)
	if keeper == nil || path != listOf(keeper, onBackup) {
		return nil, false
	}
	return keeper, onBackup
}

// listGone reports whether the run has destroyed the file that lists the
// criminal records on a server, and its owner has not put it back yet:
// nothing lists them there until then.
func (e *Env) listGone(ctx context.Context, run *store.Run, s *world.Server, file string) (bool, error) {
	gone, err := e.Store.DeletedFiles(ctx, run.ID, s.ID, BackupAfter)
	if err != nil {
		return false, err
	}
	d, deleted := gone[file]
	return deleted && !d.Back, nil
}

// shown is where a record stands on a server listing it: cleared there or
// not, and on the server that keeps it, how long until the backup puts it
// back, zero for one that stays cleared.
func (st recordState) shown(onBackup bool) (cleared bool, back int64) {
	if onBackup {
		return st.backup, 0
	}
	return st.cleared, st.back
}

// criminalLines are a server's criminal records as its file lists them,
// after the file's own text: on the server that keeps them, each person,
// what they were convicted of and where the record stands; on the backup,
// its copy of them.
func (e *Env) criminalLines(ctx context.Context, run *store.Run, s *world.Server) ([]Line, error) {
	keeper, onBackup := keeperOf(s)
	states, err := e.recordsNow(ctx, run, keeper)
	if err != nil {
		return nil, err
	}
	var rows [][]string
	for _, r := range keeper.Criminal.List {
		rows = append(rows, []string{r.Person, strings.Join(r.Entries, "; "), stateText(states[strings.ToLower(r.Person)], onBackup)})
	}
	// The agent's own record, an entry to a row, where the police keep it.
	own, err := e.ownRecordOn(ctx, run, keeper)
	if err != nil {
		return nil, err
	}
	for _, en := range own {
		rows = append(rows, []string{run.Agent, e.entryText(en.Booking), stateText(en.state, onBackup)})
	}
	lines := []Line{{Text: ""}}
	lines = append(lines, tableLines([]string{"PERSON", "CONVICTED OF", "STATE"}, KindHead, rows)...)
	hint := fmt.Sprintf("  `record clear <person>` clears one. %s puts its records back from a backup a day after a change.", keeper.Org.Name)
	if onBackup {
		hint = fmt.Sprintf("  This is the copy %s puts its records back from a day after a change. `record clear <person>` clears one here.", keeper.Name)
	}
	return append(lines, Line{Text: hint, Kind: KindDim}), nil
}

// stateText is where a record stands on a server listing it, as the list
// says it.
func stateText(st recordState, onBackup bool) string {
	switch cleared, back := st.shown(onBackup); {
	case cleared && back > 0:
		return fmt.Sprintf("cleared, back from the backup in %s", FormatGameDuration(back))
	case cleared:
		return "cleared"
	}
	return "on file"
}

// ownRecordOn is the agent's own record on the server that keeps criminal
// records, or on its backup: there only where the police keep it.
func (e *Env) ownRecordOn(ctx context.Context, run *store.Run, keeper *world.Server) ([]ownEntry, error) {
	if keeper != e.World.Police {
		return nil, nil
	}
	return e.ownRecord(ctx, run)
}

// RecordsView is the criminal records a server keeps, or the copy of them on
// its backup, as the panel shows them to a player with root there.
type RecordsView struct {
	// File is the file that lists them.
	File string `json:"file"`
	// Backup says this is the copy on the backup, which Keeper, the server
	// that keeps them, puts them back from a day after a change; Org is whose they
	// are.
	Backup bool         `json:"backup"`
	Keeper string       `json:"keeper"`
	Org    string       `json:"org"`
	List   []RecordView `json:"list"`
}

// RecordView is one person's record as the run sees it on the server.
type RecordView struct {
	Person  string   `json:"person"`
	Entries []string `json:"entries"`
	// Cleared says it is cleared here, and Back, on the server that keeps
	// it, how long in the game's time until the backup puts it back; empty
	// for one that stays cleared.
	Cleared bool   `json:"cleared"`
	Back    string `json:"back,omitempty"`
}

// recordsView is the criminal records on a server as the panel shows them,
// nil for a server with none, and while the run has the file listing them
// destroyed: nothing lists them then.
func (e *Env) recordsView(ctx context.Context, run *store.Run, s *world.Server) (*RecordsView, error) {
	keeper, onBackup := keeperOf(s)
	if keeper == nil {
		return nil, nil
	}
	file := listOf(keeper, onBackup)
	if gone, err := e.listGone(ctx, run, s, file); err != nil || gone {
		return nil, err
	}
	states, err := e.recordsNow(ctx, run, keeper)
	if err != nil {
		return nil, err
	}
	v := &RecordsView{File: file, Backup: onBackup, Keeper: keeper.Name, Org: keeper.Org.Name}
	for _, r := range keeper.Criminal.List {
		v.List = append(v.List, recordView(r.Person, r.Entries, states[strings.ToLower(r.Person)], onBackup))
	}
	own, err := e.ownRecordOn(ctx, run, keeper)
	if err != nil {
		return nil, err
	}
	for _, en := range own {
		v.List = append(v.List, recordView(run.Agent, []string{e.entryText(en.Booking)}, en.state, onBackup))
	}
	return v, nil
}

// recordView is a record as the panel shows it on a server listing it.
func recordView(person string, entries []string, st recordState, onBackup bool) RecordView {
	rv := RecordView{Person: person, Entries: entries}
	var back int64
	if rv.Cleared, back = st.shown(onBackup); back > 0 {
		rv.Back = FormatGameDuration(back)
	}
	return rv
}

// record clears somebody's criminal record on the server the player is on:
// the one that keeps it, or the one it is backed up to.
func (e *Env) record(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) < 2 || strings.ToLower(c.args[0]) != "clear" {
		return errorResult("Usage: record clear <person>"), nil
	}
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	target := c.conn.Target
	keeper, onBackup := keeperOf(target)
	if keeper == nil {
		return errorResult(fmt.Sprintf("%s keeps no criminal records.", target.Name)), nil
	}
	if !c.conn.Root {
		return errorResult("Not without root here. The records are not yours to touch yet."), nil
	}
	person := strings.Join(c.args[1:], " ")
	if keeper == e.World.Police && strings.EqualFold(person, c.run.Agent) {
		return e.clearOwn(ctx, c, keeper, onBackup)
	}
	r, ok := keeper.Criminal.Record(person)
	if !ok {
		file := listOf(keeper, onBackup)
		gone, err := e.listGone(ctx, c.run, target, file)
		if err != nil {
			return Result{}, err
		}
		if gone {
			return errorResult(fmt.Sprintf("%s keeps no record of %s.", target.Name, person)), nil
		}
		return errorResult(fmt.Sprintf("%s keeps no record of %s. `cat %s` lists them.", target.Name, person, file)), nil
	}
	clears, err := e.Store.RecordClears(ctx, c.run.ID)
	if err != nil {
		return Result{}, err
	}
	st := recordNow(c.run, keeper, r.Person, clears)
	if (onBackup && st.backup) || (!onBackup && st.cleared) {
		return errorResult(fmt.Sprintf("%s's record is cleared here already.", r.Person)), nil
	}
	if err := e.logAct(ctx, c.run.ID, c.conn, ActionClear, true); err != nil {
		return Result{}, err
	}
	if live, err := e.live(); err == nil {
		live.ArmTrace(c.p.AccountID, c.run)
	}
	if err := e.Store.ClearRecords(ctx, c.run.ID, target.ID, []string{r.Person}); err != nil {
		return Result{}, err
	}
	var lines []Line
	switch {
	case onBackup && st.cleared:
		lines = []Line{
			{Text: fmt.Sprintf("The backup of %s's record is gone.", r.Person), Kind: KindOK},
			{Text: fmt.Sprintf("  Nothing is left to put it back from: it stays cleared at %s.", keeper.Name), Kind: KindDim},
		}
	case onBackup:
		lines = []Line{{Text: fmt.Sprintf("The backup of %s's record is gone.", r.Person), Kind: KindOK}}
	case st.backup:
		lines = []Line{{Text: fmt.Sprintf("%s's record is cleared, and with its backup gone, it stays cleared.", r.Person), Kind: KindOK}}
	default:
		lines = []Line{
			{Text: fmt.Sprintf("%s's record is cleared here.", r.Person), Kind: KindOK},
			{Text: fmt.Sprintf("  %s puts its records back from a backup a day after a change: clear it there too, or it is back in %s of play.",
				keeper.Org.Name, FormatGameDuration(BackupAfter)), Kind: KindDim},
		}
	}
	return Result{Changed: true, Lines: lines}, nil
}

// clearOwn clears the agent's own record on the records terminal that keeps
// it, or on its archive: every entry written so far. An entry stops counting
// against the agent once it is cleared for good, on the terminal and on the
// archive before the archive puts it back.
func (e *Env) clearOwn(ctx context.Context, c cmd, keeper *world.Server, onBackup bool) (Result, error) {
	own, err := e.ownRecord(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	if len(own) == 0 {
		return errorResult(fmt.Sprintf("%s keeps no record of you.", c.conn.Target.Name)), nil
	}
	if !slices.ContainsFunc(own, func(en ownEntry) bool { cleared, _ := en.state.shown(onBackup); return !cleared }) {
		return errorResult("Your record is cleared here already."), nil
	}
	if err := e.logAct(ctx, c.run.ID, c.conn, ActionClear, true); err != nil {
		return Result{}, err
	}
	if live, err := e.live(); err == nil {
		live.ArmTrace(c.p.AccountID, c.run)
	}
	if err := e.Store.ClearRecords(ctx, c.run.ID, c.conn.Target.ID, []string{c.run.Agent}); err != nil {
		return Result{}, err
	}
	if own, err = e.ownRecord(ctx, c.run); err != nil {
		return Result{}, err
	}
	left := standingOf(own)
	var lines []Line
	switch {
	case left == 0:
		lines = []Line{
			{Text: "Your record is cleared, here and on its backup: nothing stands against you now.", Kind: KindOK},
		}
	case onBackup:
		lines = []Line{
			{Text: "The backup of your record is gone.", Kind: KindOK},
			{Text: fmt.Sprintf("  It still counts against you until you clear it on %s too.",
				keeper.Name), Kind: KindDim},
		}
	default:
		lines = []Line{
			{Text: "Your record is cleared here.", Kind: KindOK},
			{Text: fmt.Sprintf("  %s puts its records back from a backup a day after a change: clear it there too, or it is back in %s of play — and until it is gone from both, it counts against you.",
				keeper.Org.Name, FormatGameDuration(BackupAfter)), Kind: KindDim},
		}
	}
	return Result{Changed: true, Lines: lines}, nil
}

// purge destroys a file that lists criminal records, which `rm` has let
// through, and every record on it with it: a louder line in the log than one
// record cleared.
func (e *Env) purge(ctx context.Context, c cmd, f world.File, keeper *world.Server, onBackup bool) (Result, error) {
	people := make([]string, 0, len(keeper.Criminal.List)+1)
	for _, r := range keeper.Criminal.List {
		people = append(people, r.Person)
	}
	own, err := e.ownRecordOn(ctx, c.run, keeper)
	if err != nil {
		return Result{}, err
	}
	if len(own) > 0 {
		people = append(people, c.run.Agent)
	}
	if err := e.Store.PurgeRecords(ctx, c.run.ID, c.conn.Target.ID, f.Path, people, e.Now()); err != nil {
		return Result{}, err
	}
	if err := e.logAct(ctx, c.run.ID, c.conn, ActionPurge, true); err != nil {
		return Result{}, err
	}
	if live, err := e.live(); err == nil {
		live.ArmTrace(c.p.AccountID, c.run)
	}
	if onBackup {
		return Result{Changed: true, Lines: []Line{
			{Text: fmt.Sprintf("%s is gone, and the copy of every record it held with it.", f.Path), Kind: KindOK},
			{Text: fmt.Sprintf("  Nothing is left to put the records of %s back from: a record cleared there stays cleared.", keeper.Name), Kind: KindDim},
		}}, nil
	}
	states, err := e.recordsNow(ctx, c.run, keeper)
	if err != nil {
		return Result{}, err
	}
	after := fmt.Sprintf("  %s puts its records back from a backup a day after a change: what the backup still holds is back in %s of play.",
		keeper.Org.Name, FormatGameDuration(BackupAfter))
	// What the agent's own record will come to is what this run just did to
	// it, read again.
	if own, err = e.ownRecordOn(ctx, c.run, keeper); err != nil {
		return Result{}, err
	}
	back := slices.ContainsFunc(slices.Collect(maps.Values(states)), func(st recordState) bool { return st.back > 0 }) ||
		slices.ContainsFunc(own, func(en ownEntry) bool { return en.state.back > 0 })
	if !back {
		after = "  Nothing is left on its backup to put them back from: they stay cleared."
	}
	return Result{Changed: true, Lines: []Line{
		{Text: fmt.Sprintf("%s is gone, and every record it listed with it.", f.Path), Kind: KindOK},
		{Text: after, Kind: KindDim},
	}}, nil
}

// recordDone is whether a contract to clear somebody's record is done: the
// record cleared for good, where it is kept and on its backup before the
// backup put it back, whenever that was. Why not, otherwise.
func (e *Env) recordDone(ctx context.Context, run *store.Run, m store.Mission) (bool, string, error) {
	keeper, ok := e.World.ServerByID(m.Target)
	if !ok || keeper.Criminal == nil {
		return false, "", nil
	}
	clears, err := e.Store.RecordClears(ctx, run.ID)
	if err != nil {
		return false, "", err
	}
	st := recordNow(run, keeper, m.Person, clears)
	everCleared := slices.ContainsFunc(clears, func(c store.RecordClear) bool {
		return c.Server == keeper.ID && strings.EqualFold(c.Person, m.Person)
	})
	switch {
	case st.cleared && st.back == 0:
		return true, "", nil
	case st.cleared:
		return false, fmt.Sprintf("%s's record is cleared at %s, but not on its backup: it is back in %s of play.",
			m.Person, keeper.Name, FormatGameDuration(st.back)), nil
	case !everCleared:
		return false, fmt.Sprintf("%s's record is still on file at %s. `record clear %s` there, with root.", m.Person, keeper.Name, m.Person), nil
	case !st.backup:
		return false, fmt.Sprintf("%s's record is back on file at %s, put back from its backup. Clear the backup, then the record again.",
			m.Person, keeper.Name), nil
	}
	return false, fmt.Sprintf("%s's record is back on file at %s. With its backup cleared now, clear it again.", m.Person, keeper.Name), nil
}

// clearedRecords are the records cleared now in the run on the servers
// that keep them, by server and person, for the board to leave alone.
func (e *Env) clearedRecords(ctx context.Context, run *store.Run) (map[string]bool, error) {
	clears, err := e.Store.RecordClears(ctx, run.ID)
	if err != nil || len(clears) == 0 {
		return map[string]bool{}, err
	}
	out := map[string]bool{}
	for _, s := range e.World.Servers {
		if s.Criminal == nil {
			continue
		}
		for _, r := range s.Criminal.List {
			if recordNow(run, s, r.Person, clears).cleared {
				out[s.ID+"\x00"+strings.ToLower(r.Person)] = true
			}
		}
	}
	return out, nil
}
