// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// The programs a file needs. Reading is free once there is root; taking a
// copy of something somebody marked sensitive, or destroying it, is not.
const (
	fileCopier   = "file_copier"
	fileShredder = "file_shredder"
)

// transfer is a copy on its way to the gateway. It is the one thing the modem
// decides, and the trace runs while it happens.
type transfer struct {
	path   string
	sizeMB int
	// left is how much of the transfer is still to come.
	left time.Duration
}

// TransferTime is how long a file takes to come down the line: its size
// against the gateway's modem, and nothing else.
func TransferTime(sizeMB, modemMbps int) time.Duration {
	if modemMbps <= 0 {
		return 0
	}
	seconds := float64(sizeMB) * 8 / float64(modemMbps)
	return time.Duration(seconds * float64(time.Second))
}

// StartTransfer begins taking a copy of a file on the connected server. Only
// one copy comes down the line at a time.
func (e *Engine) StartTransfer(account int64, path string, sizeMB, modemMbps int) (time.Duration, error) {
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		e.mu.Unlock()
		return 0, ErrNoConnection
	}
	if r.conn.transfer != nil {
		e.mu.Unlock()
		return 0, ErrTransferRunning
	}
	left := TransferTime(sizeMB, modemMbps)
	r.conn.transfer = &transfer{path: path, sizeMB: sizeMB, left: left}
	view := r.conn.viewWithCPU(r.conn.cpuMHz)
	e.mu.Unlock()

	e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
	return left, nil
}

// TransferMB is the size of the copy coming down the line to a player, 0 with
// none: room the gateway has promised it.
func (e *Engine) TransferMB(account int64) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r := e.live[account]; r != nil && r.conn != nil && r.conn.transfer != nil {
		return r.conn.transfer.sizeMB
	}
	return 0
}

// ErrTransferRunning is returned when a copy is already coming down the line.
var ErrTransferRunning = fmt.Errorf("a file is already on its way")

func (e *Env) cp(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) != 1 {
		return errorResult("Usage: cp <path>"), nil
	}
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	file, out := e.fileHere(ctx, c, c.args[0])
	if file == nil {
		return out, nil
	}
	if !e.mayRead(c.conn, file.File) {
		return errorResult("Not without root here. Open the password layer first."), nil
	}
	if file.Planted {
		return errorResult("You planted that yourself. It stays where you put it."), nil
	}
	if (file.Sensitive || file.Encrypted) && !hasTool(c.run, fileCopier) {
		return e.missingTool(fileCopier), nil
	}
	// It has to fit. Taken again, it replaces the copy there, which makes
	// room for it.
	free, err := e.diskFree(ctx, c.p.AccountID, c.run)
	if err != nil {
		return Result{}, err
	}
	need := file.SizeMB
	copies, err := e.Store.GatewayFiles(ctx, c.run.ID)
	if err != nil {
		return Result{}, err
	}
	for _, g := range copies {
		if g.Server == c.conn.Target.ID && g.Path == file.Path {
			need -= g.SizeMB
		}
	}
	if need > free {
		return noRoom(file.Path, file.SizeMB, free+file.SizeMB-need), nil
	}

	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	left, err := live.StartTransfer(c.p.AccountID, file.Path, file.SizeMB, c.run.Gateway.ModemMbps)
	if err != nil {
		if err == ErrTransferRunning {
			return errorResult("Something is already coming down the line. Wait for it."), nil
		}
		return Result{}, err
	}
	// Taking a copy is an act against the server, so it is one of the things
	// that starts a trace — and the trace runs while the file comes down.
	live.ArmTrace(c.p.AccountID, c.run)

	return Result{Lines: []Line{
		{Text: fmt.Sprintf("%s (%s) coming down at %s — about %.1f s.",
			file.Path, formatSize(file.SizeMB), formatSpeed(c.run.Gateway.ModemMbps), left.Seconds()), Kind: KindOK},
		{Text: "  The trace runs while it does. A faster modem is a shorter exposure.", Kind: KindDim},
	}}, nil
}

func (e *Env) rm(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) != 1 {
		return errorResult("Usage: rm <path>"), nil
	}
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	file, out := e.fileHere(ctx, c, c.args[0])
	if file == nil {
		return out, nil
	}
	if !c.conn.Root {
		return errorResult("Not without root here. Open the password layer first."), nil
	}
	if file.Sensitive && !hasTool(c.run, fileShredder) {
		return e.missingTool(fileShredder), nil
	}
	// A list of criminal records takes every record on it along.
	if keeper, onBackup := recordsListed(c.conn.Target, file.Path); keeper != nil {
		return e.purge(ctx, c, file.File, keeper, onBackup)
	}

	if err := e.Store.DeleteFile(ctx, c.run.ID, c.conn.Target.ID, file.Path, e.Now()); err != nil {
		return Result{}, err
	}
	if err := e.logAct(ctx, c.run.ID, c.conn, ActionDelete, file.Sensitive); err != nil {
		return Result{}, err
	}
	if live, err := e.live(); err == nil {
		live.ArmTrace(c.p.AccountID, c.run)
	}
	return Result{Changed: true, Lines: []Line{
		{Text: fmt.Sprintf("%s is gone.", file.Path), Kind: KindOK},
		{Text: "  Nobody else's copy is touched; this is what you did to this machine.", Kind: KindDim},
	}}, nil
}

// fileLines is a file as `cat` shows it: its path, what is in it, and, for a
// record, its fields as this run sees them — the catalogue's values with what
// the run has written over them.
func (e *Env) fileLines(ctx context.Context, run *store.Run, server *world.Server, f world.File) ([]Line, error) {
	lines := []Line{{Text: f.Path, Kind: KindHead}}
	if content := strings.TrimRight(f.Content, "\n"); content != "" {
		for _, line := range strings.Split(content, "\n") {
			lines = append(lines, Line{Text: "  " + line})
		}
	}
	if len(f.Fields) == 0 {
		return lines, nil
	}
	values, err := e.fieldValues(ctx, run, server, f)
	if err != nil {
		return nil, err
	}
	for _, field := range f.Fields {
		lines = append(lines, Line{Text: fmt.Sprintf("  %s: %s", field.Name, values[field.Name]), Kind: KindField})
	}
	// A transcript's marks average to what it says under them.
	if f.Transcript != "" {
		points, count := marked(values, f)
		lines = append(lines, Line{Text: "  average of the marks: " + average(points, count), Kind: KindTotal})
	}
	return lines, nil
}

// fieldValues are a record's fields as this run sees them.
func (e *Env) fieldValues(ctx context.Context, run *store.Run, server *world.Server, f world.File) (map[string]string, error) {
	values := map[string]string{}
	for _, field := range f.Fields {
		values[field.Name] = field.Value
	}
	edits, err := e.Store.FieldEdits(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	for _, edit := range edits {
		if edit.Server == server.ID && edit.Path == f.Path {
			if _, ok := values[edit.Field]; ok {
				values[edit.Field] = edit.Value
			}
		}
	}
	return values, nil
}

// edit writes a value into a field of a record on the connected server. It is
// an act against the server, like destroying a file: it needs root, starts a
// trace and leaves a line in the log. The answer is the record as it reads
// now, for a panel to show in place of what it showed before.
func (e *Env) edit(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) != 2 {
		return errorResult("Usage: edit <path> <field>=<value>"), nil
	}
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	file, out := e.fileHere(ctx, c, c.args[0])
	if file == nil {
		return out, nil
	}
	if !c.conn.Root {
		return errorResult("Not without root here. Open the password layer first."), nil
	}
	if len(file.Fields) == 0 {
		return errorResult(fmt.Sprintf("%s is not a record; it has no fields to change.", file.Path)), nil
	}
	name, value, ok := strings.Cut(c.args[1], "=")
	if !ok {
		return errorResult("Usage: edit <path> <field>=<value>"), nil
	}
	field, ok := file.Field(name)
	switch {
	case !ok && file.Transcript != "" && name == "average":
		return errorResult("The average is worked out from the marks: change a mark, and it follows."), nil
	case !ok:
		return errorResult(fmt.Sprintf("%s has no field %q. `cat %s` shows its fields.", file.Path, name, file.Path)), nil
	case file.Transcript != "":
		// A transcript's fields are marks.
		value = strings.ToUpper(value)
		if _, mark := world.MarkPoints(value); !mark {
			return errorResult("A mark is A, B, C, D or F."), nil
		}
	case !world.FieldValue(value):
		return errorResult("A field takes letters, digits, spaces and . , ' & / -, at most 48 of them."), nil
	}

	if err := e.Store.EditField(ctx, c.run.ID, store.FieldEdit{
		Server: c.conn.Target.ID, Path: file.Path, Field: field.Name, Value: value, EditedAt: e.Now(),
	}); err != nil {
		return Result{}, err
	}
	if err := e.logAct(ctx, c.run.ID, c.conn, ActionEdit, file.Sensitive); err != nil {
		return Result{}, err
	}
	if live, err := e.live(); err == nil {
		live.ArmTrace(c.p.AccountID, c.run)
	}
	record, err := e.fileLines(ctx, c.run, c.conn.Target, file.File)
	if err != nil {
		return Result{}, err
	}
	return Result{Changed: true, Lines: append([]Line{
		{Text: fmt.Sprintf("%s in %s now reads %q.", field.Name, file.Path, value), Kind: KindOK},
	}, record...)}, nil
}

// plant leaves a piece of evidence a client sent on the connected server, in
// the directory given — any directory at all. Whether that is among the right
// person's files is for the client to say when the contract is handed in; a
// piece planted is used, wherever it went. Like changing a record it is an
// act against the server: it needs root, starts a trace and leaves a line in
// the log, the heaviest there is.
func (e *Env) plant(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) != 2 {
		return errorResult("Usage: plant <evidence> <directory>"), nil
	}
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	if !c.conn.Root {
		return errorResult("Not without root here. Open the password layer first."), nil
	}
	name, dir := c.args[0], c.args[1]
	held, err := e.evidenceHeld(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	// Names are a server's own, so the same name may be held for two
	// machines; the one meant for this machine is the one planted here.
	var piece *heldEvidence
	for i := range held {
		if held[i].evidence.Name == name && held[i].server.ID == c.conn.Target.ID {
			piece = &held[i]
			break
		}
	}
	if piece == nil {
		for _, h := range held {
			if h.evidence.Name == name {
				return errorResult(fmt.Sprintf("%s is meant for %s, not this machine.", name, h.server.Name)), nil
			}
		}
		return errorResult(fmt.Sprintf("You hold no evidence called %q. `status` lists what is on your gateway.", name)), nil
	}
	if !strings.HasPrefix(dir, "/") || path.Clean(dir) != dir {
		return errorResult("A directory is a whole path from /, like /home/someone."), nil
	}
	target := path.Join(dir, name)
	files, err := e.filesOnServer(ctx, c.run, c.conn.Target)
	if err != nil {
		return Result{}, err
	}
	for _, f := range files {
		if f.Path == target {
			return errorResult(fmt.Sprintf("There is a file at %s already.", target)), nil
		}
	}

	if err := e.Store.Plant(ctx, c.run.ID, store.Planted{
		MissionID: piece.mission.ID, Server: c.conn.Target.ID, Path: target, Evidence: name, PlantedAt: e.Now(),
	}); err != nil {
		return Result{}, err
	}
	if err := e.logAct(ctx, c.run.ID, c.conn, ActionPlant, false); err != nil {
		return Result{}, err
	}
	if live, err := e.live(); err == nil {
		live.ArmTrace(c.p.AccountID, c.run)
	}
	return Result{Changed: true, Lines: []Line{
		{Text: fmt.Sprintf("%s is in %s now.", name, dir), Kind: KindOK},
		{Text: "  Whether that is among the right person's files, the client says when you hand the contract in.", Kind: KindDim},
	}}, nil
}

// seen is a file on a server as this run sees it: one of the catalogue's, or
// evidence the run planted there.
type seen struct {
	world.File
	// Planted is set for evidence this run planted.
	Planted bool
	// Decrypted is set for a file this run decrypted, which reads plain for
	// it from then on.
	Decrypted bool
}

// filesOnServer are the files on a server as this run sees them, by path: the
// catalogue's less what the run destroyed, and the evidence it planted there
// after whatever stood at that path last was destroyed.
func (e *Env) filesOnServer(ctx context.Context, run *store.Run, s *world.Server) ([]seen, error) {
	gone, err := e.Store.DeletedFiles(ctx, run.ID, s.ID, BackupAfter)
	if err != nil {
		return nil, err
	}
	decrypted, err := e.Store.DecryptedFiles(ctx, run.ID, s.ID)
	if err != nil {
		return nil, err
	}
	var out []seen
	for _, f := range e.worldFiles(s) {
		// What the run destroyed is gone until its owner puts it back.
		if d, deleted := gone[f.Path]; deleted && !d.Back {
			continue
		}
		// A file the run decrypted reads plain, for the run alone.
		if decrypted[f.Path] {
			f.Encrypted = false
		}
		out = append(out, seen{File: f, Decrypted: decrypted[f.Path]})
	}
	planted, err := e.Store.PlantedEvidence(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	for _, p := range planted {
		if p.Server != s.ID {
			continue
		}
		// Evidence destroyed after it was planted is in nobody's backup.
		if d, deleted := gone[p.Path]; deleted && !p.PlantedAt.After(d.At) {
			continue
		}
		if ev, ok := evidenceOn(s, p.Evidence); ok {
			out = append(out, seen{File: world.File{Path: p.Path, SizeMB: ev.SizeMB, Content: ev.Content}, Planted: true})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Path < out[b].Path })
	return out, nil
}

// worldFiles are the files on a server as the world has them now, the same
// for every run: the catalogue's, and what the owner wrote on each of the
// days of the game's clock it keeps them for, today's last.
func (e *Env) worldFiles(s *world.Server) []world.File {
	out := slices.Clone(s.Files)
	today := gameDay(e.Clock.Now(e.Now()))
	for _, d := range s.Daily {
		for back := DailyKept - 1; back >= 0; back-- {
			out = append(out, d.On(today.AddDate(0, 0, -back)))
		}
	}
	return out
}

// gameDay is the day of the game's clock a moment of it falls on.
func gameDay(t time.Time) time.Time {
	return t.UTC().Truncate(24 * time.Hour)
}

// evidenceOn finds a piece of evidence against one of the server's people by
// its name, which is the server's alone.
func evidenceOn(s *world.Server, name string) (world.Evidence, bool) {
	for _, p := range s.People {
		for _, ev := range p.Evidence {
			if ev.Name == name {
				return ev, true
			}
		}
	}
	return world.Evidence{}, false
}

// fileHere finds a file on the connected server, as this run sees it: what
// the run has destroyed is not there any more, and what it planted is.
func (e *Env) fileHere(ctx context.Context, c cmd, path string) (*seen, Result) {
	files, err := e.filesOnServer(ctx, c.run, c.conn.Target)
	if err != nil {
		return nil, errorResult("Something went wrong.")
	}
	for _, f := range files {
		if f.Path == path {
			file := f
			return &file, Result{}
		}
	}
	return nil, errorResult(fmt.Sprintf("No file at %q. `ls` lists what is here.", path))
}

// gatewayFiles is what the run has taken, for `status`.
func (e *Env) gatewayFiles(ctx context.Context, run *store.Run) ([]store.GatewayFile, error) {
	return e.Store.GatewayFiles(ctx, run.ID)
}
