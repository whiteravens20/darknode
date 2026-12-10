// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// decrypter is the program that makes an encrypted file readable.
const decrypter = "decrypter"

// decrypt sets the Decrypter to work on an encrypted file of the server the
// player is on. It needs what reading the file would, and it is an act
// against the server: it starts the trace, and the server writes it down
// once it is done.
func (e *Env) decrypt(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) != 1 {
		return errorResult("Usage: decrypt <path>"), nil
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
	if !file.Encrypted {
		return errorResult(fmt.Sprintf("%s is not encrypted: `cat` reads it.", file.Path)), nil
	}
	sw, ok := e.World.SoftwareByID(decrypter)
	if !ok {
		return e.missingTool(decrypter), nil
	}
	version := toolVersion(c.run, decrypter)
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	switch _, err := live.StartDecrypt(c.p.AccountID, c.run, sw, version, file.Path, file.SizeMB); {
	case errors.Is(err, ErrToolRunning):
		return errorResult("The Decrypter is already at work here."), nil
	case errors.Is(err, ErrTooManyTools):
		return errorResult(fmt.Sprintf("Only %d program(s) fit in this gateway's memory at once.",
			maxParallel(c.run.Gateway))), nil
	case errors.Is(err, ErrNotEnoughCPU):
		return errorResult("The Decrypter needs a faster processor than this gateway has."), nil
	case errors.Is(err, ErrNotEnoughRAM):
		return errorResult("The Decrypter needs more memory than this gateway has."), nil
	case errors.Is(err, ErrToolTooWeak):
		// Beyond the reach, without saying by how much, as for the programs
		// that break in.
		v, _ := sw.Version(version)
		return errorResult(fmt.Sprintf("Decrypter v%d works on servers up to security %d, and this one is beyond it. `shop` sells versions that reach further.",
			version, v.Reach)), nil
	case errors.Is(err, ErrToolNotInstalled):
		return e.missingTool(decrypter), nil
	case errors.Is(err, ErrNoConnection):
		return errorResult("You are not connected to anything. Type `connect <ip>`."), nil
	case err != nil:
		return Result{}, err
	}
	// Working on what the server keeps encrypted is an act against it, so
	// it is one of the things that starts a trace.
	live.ArmTrace(c.p.AccountID, c.run)

	running := 1
	if conn := live.Connection(c.p.AccountID); conn != nil {
		running = len(conn.tools)
	}
	seconds := decryptWork(file.SizeMB) / (float64(c.conn.cpuMHz) / float64(running))
	return Result{Lines: []Line{{
		Text: fmt.Sprintf("Decrypter v%d set to work on %s (%s) — about %s.", version, file.Path, formatSize(file.SizeMB),
			roundSeconds(time.Duration(seconds*float64(time.Second)))),
		Kind: KindOK,
	}}}, nil
}
