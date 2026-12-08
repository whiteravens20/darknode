// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// The private key layer. Root on some servers needs the administrator's
// private key loaded after the password, and no program breaks it: the key
// is a file on the administrator's own machine, copied to the gateway and
// loaded with `key <path>` on the connection. It opens the server for a day
// of play from when it was taken, as long as root lasts; after that the
// administrator has a new one.

// keyTool is how the loading of a key shows among the work on a connection.
const keyTool = "private_key"

// keyWork is the processor time loading a key takes, in MHz·seconds.
func keyWork() float64 {
	return KeyLoad.Seconds() * CPURef
}

// keyTo is the server a file is the private key to, if it is one.
func (e *Env) keyTo(server, path string) (*world.Server, bool) {
	for _, s := range e.World.Servers {
		if s.Key != nil && s.Key.Holder.ID == server && s.Key.Path == path {
			return s, true
		}
	}
	return nil, false
}

// keyLeft is how many seconds of play a copy of a key still opens its server
// for: 0 once its administrator has a new one.
func keyLeft(copy store.GatewayFile, run *store.Run) int64 {
	if copy.CopiedExposure == nil {
		return 0
	}
	return max(*copy.CopiedExposure+RootLasts-run.ExposureSeconds, 0)
}

// keyFresh reports whether a copy of a key still opens its server: taken
// less than a day of play ago.
func keyFresh(copy store.GatewayFile, run *store.Run) bool {
	return keyLeft(copy, run) > 0
}

func (e *Env) keyCmd(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) != 1 {
		return errorResult("Usage: key <path>"), nil
	}
	target := c.conn.Target
	k := target.Key
	if k == nil {
		return errorResult(fmt.Sprintf("%s takes no private key.", target.Name)), nil
	}
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	switch err := live.LayerReady(c.p.AccountID, LayerKey); {
	case errors.Is(err, ErrLayerOpen):
		return errorResult("The key is loaded already."), nil
	case errors.Is(err, ErrLayerOutOfOrder):
		return errorResult("Open the password first: the key goes in after it."), nil
	case errors.Is(err, ErrNoConnection):
		return errorResult("You are not connected to anything. Type `connect <ip>`."), nil
	case err != nil:
		return Result{}, err
	}
	files, err := e.Store.GatewayFiles(ctx, c.run.ID)
	if err != nil {
		return Result{}, err
	}
	var held *store.GatewayFile
	for i, f := range files {
		if f.Path == c.args[0] && (held == nil || f.Server == k.Holder.ID) {
			held = &files[i]
		}
	}
	if held == nil {
		return errorResult(fmt.Sprintf("You have no copy of %s on your gateway. `gateway` lists what you have.", c.args[0])), nil
	}
	if held.Server != k.Holder.ID || held.Path != k.Path {
		return errorResult(fmt.Sprintf("%s is not %s's key: it does not open %s.", held.Path, k.Admin, target.Name)), nil
	}
	if !keyFresh(*held, c.run) {
		return errorResult(fmt.Sprintf("That key no longer opens %s: %s has a new one since you took it. Take it again where you found it.",
			target.Name, k.Admin)), nil
	}
	switch _, err := live.StartKey(c.p.AccountID, c.run, *held.CopiedExposure); {
	case errors.Is(err, ErrToolRunning):
		return errorResult("The key is loading already."), nil
	case errors.Is(err, ErrLayerOpen):
		return errorResult("The key is loaded already."), nil
	case errors.Is(err, ErrLayerOutOfOrder):
		return errorResult("Open the password first: the key goes in after it."), nil
	case errors.Is(err, ErrNoConnection):
		return errorResult("You are not connected to anything. Type `connect <ip>`."), nil
	case err != nil:
		return Result{}, err
	}
	running := 1
	if conn := live.Connection(c.p.AccountID); conn != nil {
		running = len(conn.tools)
	}
	seconds := keyWork() / (float64(c.conn.cpuMHz) / float64(running))
	return Result{Lines: []Line{{
		Text: fmt.Sprintf("Loading %s's key — about %s.", k.Admin, roundSeconds(time.Duration(seconds*float64(time.Second)))),
		Kind: KindOK,
	}}}, nil
}

// LayerReady reports whether a layer of the player's connection may be
// opened now.
func (e *Engine) LayerReady(account int64, layer Layer) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		return ErrNoConnection
	}
	return r.conn.layerReady(layer)
}

// StartKey sets a private key, taken at the online time given, to load on
// the player's connection. It is no program: it takes no place in memory,
// only a moment of the processor; and it is an act against the server, so it
// starts the trace.
func (e *Engine) StartKey(account int64, run *store.Run, from int64) (*running, error) {
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		e.mu.Unlock()
		return nil, ErrNoConnection
	}
	conn := r.conn
	if err := conn.layerReady(LayerKey); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	for _, t := range conn.tools {
		if t.Layer == LayerKey {
			e.mu.Unlock()
			return nil, ErrToolRunning
		}
	}
	tool := &running{Software: keyTool, Name: "Private key", Layer: LayerKey, work: keyWork(), keyFrom: from}
	conn.tools = append(conn.tools, tool)
	conn.reported = e.env.Now()
	view := conn.viewWithCPU(conn.cpuMHz)
	started := *tool
	e.mu.Unlock()

	e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
	e.ArmTrace(account, run)
	return &started, nil
}
