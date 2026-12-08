// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"time"

	"github.com/whiteravens20/darknode/internal/store"
)

// Starting values of a new run. Every number of the game's balance lives in
// files like this one, so it can be tuned without touching the logic.

// StartGateway is the hardware a new run begins with.
var StartGateway = store.Gateway{
	CPUMHz:    2000,
	RAMMB:     4096,
	ModemMbps: 100,
	StorageMB: 256000,
	NICCount:  2,
	Security:  1,
}

// StartBalance is the money in the first bank account, in credits.
const StartBalance = 100

// WorldScale is how many seconds of world time pass in one real second.
const WorldScale = 60

// The cost of running a program against a server. A program's work is the
// processor time it needs; how long that takes depends on the gateway's
// processor and on how many programs share it.
//
//	work     = BaseTool × security × CPURef   [MHz·s]
//	progress = cpu_mhz / running  per second
//
// So one program on the starting gateway (2000 MHz) against a security 4
// server takes 2 × 4 = 8 seconds, and two programs at once take twice as long
// each: sharing the processor is a limit, never a speed-up. The processor
// alone sets the pace; a program's version decides which servers it reaches,
// not how fast it works.
const (
	// BaseTool is the work one level of security costs, in seconds at CPURef.
	BaseTool = 2 * time.Second
	// CPURef is the processor the base time is measured at.
	CPURef = 2000
	// RAMPerSlot is how much memory one running program reserves, so the
	// gateway's memory is what caps how many may run at once.
	RAMPerSlot = 2048
)

// ProbeTime is how long AddressProbe looks at one server, whatever the
// gateway: a probe asks the server, and the server takes its time.
const ProbeTime = 2 * time.Second

// BackupAfter is how long a file the run destroyed stays gone, in seconds of
// play: a day of the game's clock while the player is at it. Then its owner
// has put its own copy back from a backup: encrypted if it was, and without
// anything the run wrote into it.
const BackupAfter = 24 * GameHour

// DailyKept is how many days of the game's clock an owner keeps each file it
// writes every day: a week, under three hours of the shared clock.
const DailyKept = 7

// DecryptMB is how long the Decrypter takes over a megabyte of a file, on the
// processor the balance is measured at and with nothing else running. Like
// every program it goes faster on a faster processor; its version decides
// which servers it reaches.
const DecryptMB = 4 * time.Second

// EditLine is how long the LogEditor takes over one line of a log, on the
// processor the balance is measured at and with nothing else running. Its
// version decides which servers it reaches and whether the change shows.
const EditLine = time.Second

// CipherBase is how long Decipher takes over the shortest key, of 128 bits,
// on the processor the balance is measured at and with nothing else
// running; the work doubles with every 64 bits more.
const CipherBase = 40 * time.Second

// CipherWrongs is how many wrong answers an encrypted login takes before the
// server cuts the connection.
const CipherWrongs = 3

// KeyLoad is how long loading a private key takes, on the processor the
// balance is measured at and with nothing else running.
const KeyLoad = 2 * time.Second

// WipeLine is how long the LogWiper takes over one line of a log, on the
// processor the balance is measured at and with nothing else running. Like
// every program it goes faster on a faster processor, and its version changes
// only what it leaves behind.
const WipeLine = time.Second

// Handshake is how long a connection takes to come up. It is short on
// purpose: the wait is a beat before the work, not an obstacle.
const Handshake = 500 * time.Millisecond

// OfflineGrace is how long a connection outlives the last browser watching
// it. A reload or a dropped carrier must not be a way out of a live trace, so
// the connection keeps running; when the grace passes with nobody watching,
// it closes exactly as a disconnect would.
const OfflineGrace = 15 * time.Second
