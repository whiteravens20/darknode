// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"strings"

	"github.com/whiteravens20/darknode/internal/store"
)

// GatewayFileView is a copy on the player's gateway: what it is, how big, and
// the server it was taken from.
type GatewayFileView struct {
	Path   string `json:"path"`
	SizeMB int    `json:"size_mb"`
	From   string `json:"from"`
	// FromIP is the address of the server it was taken from, which tells two
	// copies of the same path apart.
	FromIP string `json:"from_ip"`
	// Opens, for a copy of a private key, names the server it is the key
	// to, and KeyLeft how long it still opens it for, in the game's time as
	// FormatGameDuration writes it: empty once its administrator has a new
	// one.
	Opens   string `json:"opens"`
	KeyLeft string `json:"key_left"`
	// server is that server's id, for the game's own use.
	server string
}

// gatewayFileViews are the copies on the run's gateway, oldest first. A copy
// stays there until the player deletes it.
func (e *Env) gatewayFileViews(ctx context.Context, run *store.Run) ([]GatewayFileView, error) {
	files, err := e.Store.GatewayFiles(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	out := []GatewayFileView{}
	for _, f := range files {
		v := GatewayFileView{Path: f.Path, SizeMB: f.SizeMB, From: e.serverName(f.Server), server: f.Server}
		if s, ok := e.World.ServerByID(f.Server); ok {
			v.FromIP = s.IP.String()
		}
		if keyed, ok := e.keyTo(f.Server, f.Path); ok {
			v.Opens = keyed.Name
			if left := keyLeft(f, run); left > 0 {
				v.KeyLeft = FormatGameDuration(left)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// gateway lists what is on the player's gateway, or with `rm` deletes a copy
// from it. Evidence a client sent is listed too, but goes only with the
// contract it came with.
func (e *Env) gateway(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) > 0 {
		if strings.ToLower(c.args[0]) != "rm" || len(c.args) < 2 || len(c.args) > 3 {
			return errorResult("Usage: gateway, or gateway rm <path> [address]"), nil
		}
		return e.gatewayRm(ctx, c, c.args[1], c.args[2:])
	}
	files, err := e.gatewayFileViews(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	held, err := e.evidenceHeld(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	used, err := e.diskUsed(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	disk := Line{Text: fmt.Sprintf("  %s of your %s disk used.", formatSize(used), formatSize(c.run.Gateway.StorageMB)), Kind: KindDim}
	if len(files) == 0 && len(held) == 0 {
		return Result{Lines: []Line{{Text: "Nothing on your gateway but its programs.", Kind: KindDim}, disk}}, nil
	}
	var rows [][]string
	for _, f := range files {
		what := "from " + f.From
		switch {
		case f.Opens != "" && f.KeyLeft != "":
			what += fmt.Sprintf(" · the key to %s, %s of play left", f.Opens, f.KeyLeft)
		case f.Opens != "":
			what += fmt.Sprintf(" · the key to %s, replaced since", f.Opens)
		}
		rows = append(rows, []string{f.Path, formatSize(f.SizeMB), what})
	}
	numbers, err := e.contractNumbers(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	for _, h := range held {
		rows = append(rows, []string{h.evidence.Name, formatSize(h.evidence.SizeMB),
			fmt.Sprintf("evidence for contract #%d", numbers[h.mission.ID])})
	}
	out := Result{Lines: tableLines([]string{"FILE", "SIZE", "WHAT IT IS"}, KindHead, rows, 1)}
	out.Lines = append(out.Lines, disk, Line{
		Text: "  A copy stays until you delete it: `gateway rm <path>`. Evidence goes with its contract.", Kind: KindDim,
	})
	return out, nil
}

// gatewayRm deletes a copy from the gateway. Two copies of one path, taken
// from two servers, are told apart by the address of the one meant.
func (e *Env) gatewayRm(ctx context.Context, c cmd, path string, address []string) (Result, error) {
	files, err := e.gatewayFileViews(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	var matches []GatewayFileView
	for _, f := range files {
		if f.Path == path && (len(address) == 0 || f.FromIP == address[0]) {
			matches = append(matches, f)
		}
	}
	switch {
	case len(matches) == 0:
		held, err := e.evidenceHeld(ctx, c.run)
		if err != nil {
			return Result{}, err
		}
		for _, h := range held {
			if h.evidence.Name == path {
				return errorResult(fmt.Sprintf("%s is evidence a client sent: it goes when the contract does.", path)), nil
			}
		}
		return errorResult(fmt.Sprintf("There is no %s on your gateway. `gateway` lists what is.", path)), nil
	case len(matches) > 1:
		var from []string
		for _, m := range matches {
			from = append(from, fmt.Sprintf("%s (%s)", m.From, m.FromIP))
		}
		return errorResult(fmt.Sprintf("You have %s from %s. `gateway rm %s <address>` says which.",
			path, strings.Join(from, " and "), path)), nil
	}
	f := matches[0]
	deleted, err := e.Store.DeleteGatewayFile(ctx, c.run.ID, f.server, f.Path)
	if err != nil {
		return Result{}, err
	}
	if !deleted {
		return errorResult(fmt.Sprintf("There is no %s on your gateway. `gateway` lists what is.", path)), nil
	}
	return Result{Changed: true, Lines: []Line{
		{Text: fmt.Sprintf("Deleted %s, the copy from %s.", f.Path, f.From), Kind: KindOK},
	}}, nil
}

// contractNumbers are the board's numbers of the run's contracts, by id.
func (e *Env) contractNumbers(ctx context.Context, run *store.Run) (map[int64]int, error) {
	missions, err := e.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	numbers := map[int64]int{}
	for i, m := range missions {
		numbers[m.ID] = i + 1
	}
	return numbers, nil
}
