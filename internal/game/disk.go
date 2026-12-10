// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// The gateway's disk. Everything on the gateway takes room on it: every
// program installed, every copy taken and the evidence clients sent. A new
// gateway's disk is small enough that copies have to be deleted, or a bigger
// disk bought; nothing that does not fit is let on.

// diskUsed is the room the run's gateway has taken, in MB: every version of
// every program installed, every copy, and the evidence clients sent that is
// not planted yet.
func (e *Env) diskUsed(ctx context.Context, run *store.Run) (int, error) {
	used := 0
	for _, i := range run.Software {
		if sw, ok := e.World.SoftwareByID(i.Software); ok {
			if v, ok := sw.Version(i.Version); ok {
				used += v.SizeMB
			}
		}
	}
	copies, err := e.Store.GatewayFiles(ctx, run.ID)
	if err != nil {
		return 0, err
	}
	for _, f := range copies {
		used += f.SizeMB
	}
	held, err := e.evidenceHeld(ctx, run)
	if err != nil {
		return 0, err
	}
	for _, h := range held {
		used += h.evidence.SizeMB
	}
	return used, nil
}

// diskFree is the room left on the gateway of a player's run, in MB, with a
// copy still coming down counted as taken: it is let on when it arrives.
func (e *Env) diskFree(ctx context.Context, account int64, run *store.Run) (int, error) {
	used, err := e.diskUsed(ctx, run)
	if err != nil {
		return 0, err
	}
	if live, err := e.live(); err == nil {
		used += live.TransferMB(account)
	}
	return run.Gateway.StorageMB - used, nil
}

// noRoom is the answer when something does not fit on the gateway: what it
// needs, and how much more that is than is free — rounded, the two could
// read the same.
func noRoom(what string, need, free int) Result {
	short := fmt.Sprintf("%s more than is free", formatSize(need-max(free, 0)))
	if free <= 0 {
		short = "and nothing is free"
	}
	return errorResult(fmt.Sprintf(
		"There is no room on your gateway for %s: it needs %s, %s. Delete a copy with `gateway rm <path>`, or buy a bigger disk.",
		what, formatSize(need), short))
}

// evidenceOf is the evidence a contract to frame somebody sends, for one
// that does.
func (e *Env) evidenceOf(m store.Mission) (world.Evidence, bool) {
	if m.Kind != MissionFrame {
		return world.Evidence{}, false
	}
	s, ok := e.World.ServerByID(m.Target)
	if !ok {
		return world.Evidence{}, false
	}
	return evidenceOn(s, m.Evidence)
}
