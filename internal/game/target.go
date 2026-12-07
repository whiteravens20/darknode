// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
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
}

// FileView is a file on the server the player is connected to.
type FileView struct {
	Path      string `json:"path"`
	SizeMB    int    `json:"size_mb"`
	Sensitive bool   `json:"sensitive"`
	Encrypted bool   `json:"encrypted"`
	// Readable says the player may read it on this connection.
	Readable bool `json:"readable"`
	// OnGateway says a copy of it is on the player's gateway.
	OnGateway bool `json:"on_gateway"`
}

// LogLineView is one line this run left in a server's log.
type LogLineView struct {
	// When is the world time the line was written.
	When   time.Time `json:"when"`
	Action string    `json:"action"`
	// From is where the connection came from, as the log has it.
	From string `json:"from"`
	// Wiped is the version of the LogWiper that cleared the line, 0 while it
	// stands.
	Wiped int `json:"wiped"`
}

// readable reports whether a file may be read on a connection to the server:
// anything with root, and on a public service what is not sensitive.
func readable(s *world.Server, root bool, f world.File) bool {
	return root || (s.Type().Public() && !f.Sensitive)
}

// filesOn are the files on the server as this run sees them: what it has
// destroyed is not there any more. `ls` writes its table from the same
// views, so the terminal and the panel never tell the files differently.
func (e *Env) filesOn(ctx context.Context, run *store.Run, s *world.Server, root bool) ([]FileView, error) {
	gone, err := e.Store.DeletedFiles(ctx, run.ID, s.ID)
	if err != nil {
		return nil, err
	}
	taken, err := e.Store.GatewayFiles(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	copied := map[string]bool{}
	for _, g := range taken {
		if g.Server == s.ID {
			copied[g.Path] = true
		}
	}
	out := []FileView{}
	for _, f := range s.Files {
		if _, deleted := gone[f.Path]; deleted {
			continue
		}
		out = append(out, FileView{
			Path: f.Path, SizeMB: f.SizeMB, Sensitive: f.Sensitive, Encrypted: f.Encrypted,
			Readable: readable(s, root, f), OnGateway: copied[f.Path],
		})
	}
	return out, nil
}

// logOn are the lines this run left in the server's log. `log` writes its
// table from the same views.
func (e *Env) logOn(ctx context.Context, run *store.Run, s *world.Server) ([]LogLineView, error) {
	entries, err := e.Store.LogsOn(ctx, run.ID, s.ID)
	if err != nil {
		return nil, err
	}
	out := []LogLineView{}
	for _, entry := range entries {
		from := entry.SourceIP
		if from == "" {
			from = "your gateway"
		}
		out = append(out, LogLineView{When: entry.WorldTime, Action: entry.Action, From: from, Wiped: entry.WipedWith})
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
	if conn.Root {
		if v.Log, err = e.logOn(ctx, run, s); err != nil {
			return nil, err
		}
	}
	return v, nil
}
