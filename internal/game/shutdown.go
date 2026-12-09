// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Taking a server down. With root, `shutdown` takes the server the player is
// on down for an hour of the game's clock, and the player's connection goes
// with it. While it is down it answers nothing: no connection to it, no route
// through it, no probe. A contract to take a server down is done once it has
// been down that hour, after the contract was taken on. A public service is
// not the player's to take down: what everybody relies on stays up.

// DownTime is how long a server stays down, in seconds of play: an hour of
// the game's clock.
const DownTime = GameHour

// downNow is how long each server the run took down is down yet, in seconds
// of play; a server that is up is not in it.
func (e *Env) downNow(ctx context.Context, run *store.Run) (map[string]int64, error) {
	list, err := e.Store.Shutdowns(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, d := range list {
		if left := d.Back - run.ExposureSeconds; left > out[d.Server] {
			out[d.Server] = left
		}
	}
	return out, nil
}

// downAnswer is what a server that is down answers: nothing, which says
// enough.
func downAnswer(s *world.Server, left int64) Result {
	return errorResult(fmt.Sprintf("Nothing answers at %s: %s is down, back in %s of play.", s.IP, s.Name, FormatGameDuration(left)))
}

// shutdown takes the server the player is on down.
func (e *Env) shutdown(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) != 0 {
		return errorResult("Usage: shutdown"), nil
	}
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	target := c.conn.Target
	if target.Type().Public() {
		return errorResult("A public service is not yours to take down."), nil
	}
	if !c.conn.Root {
		return errorResult("Not without root here. Open the password layer first."), nil
	}
	// The act is written down before the machine goes: it is what an
	// investigation finds, and nobody can clear it while the server is down.
	if err := e.logAct(ctx, c.run.ID, c.conn, ActionShutdown, false); err != nil {
		return Result{}, err
	}
	if err := e.Store.ShutDown(ctx, c.run.ID, store.Shutdown{
		Server: target.ID, MadeAt: e.Now(), Down: c.run.ExposureSeconds, Back: c.run.ExposureSeconds + DownTime,
	}); err != nil {
		return Result{}, err
	}
	out, err := e.leave(ctx, c, "")
	if err != nil {
		return Result{}, err
	}
	out.Lines[0] = Line{
		Text: fmt.Sprintf("%s goes down, and your connection with it. It is back in %s of play.", target.Name, FormatGameDuration(DownTime)),
		Kind: KindOK,
	}
	return out, nil
}
