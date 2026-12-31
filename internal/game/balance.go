// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Starting values of a new run. Every number of the game's balance lives in
// files like this one, so it can be tuned without touching the logic.

// StartGateway is the hardware a new run begins with.
var StartGateway = store.Gateway{
	CPUMHz:    2000,
	RAMMB:     4096,
	ModemMbps: 100_000,
	StorageMB: 2_000_000,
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

// DecryptGB is how long the Decrypter takes over a gigabyte of a file, on the
// processor the balance is measured at and with nothing else running: an EASY
// document of 800 GB in about a quarter of a minute. Like every program it
// goes faster on a faster processor; its version decides which servers it
// reaches.
const DecryptGB = 19 * time.Millisecond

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

// Social engineering (decision 74). SocialBase is the chance, in points of
// percent, that somebody of each personality falls for a try; SocialWeak is
// what each weak point adds to a phishing e-mail and to a pretext call, in
// that order. Looking into somebody first adds SocialAnalysisBonus, every
// try before takes SocialTryPenalty off, and the chance stays between the
// floor and the ceiling.
var (
	SocialBase = map[string]int{world.Gullible: 80, world.Cautious: 45, world.Paranoid: 15}
	SocialWeak = map[string][2]int{
		"curious": {15, 0}, "trusts_it": {0, 15}, "overworked": {10, 5}, "new": {0, 10}, "talkative": {0, 10},
	}
)

const (
	SocialAnalysisBonus = 15
	SocialTryPenalty    = 15
	SocialChanceFloor   = 5
	SocialChanceCeiling = 95
	// SocialSilence is how long somebody who saw through a try will not
	// talk to the player again, in seconds of play: a day of the game.
	SocialSilence = 24 * GameHour
)

// SocialAnalysisWork and SocialTryWork are the processor time looking into
// somebody and trying them take, in MHz·seconds: three and four seconds on
// the gateway a run starts with.
var (
	SocialAnalysisWork = 3 * float64(StartGateway.CPUMHz)
	SocialTryWork      = 4 * float64(StartGateway.CPUMHz)
)

// The agent's own record. A small offence is one at a server of SmallSecurity
// or less that is not the state's: caught at one, the agent is booked, not
// taken. Each entry standing takes BookedPayCut percent off what a contract
// taken on pays, and keeps one of the best paid offers from MEDIUM up off the
// board; PrisonEntries of them is prison.
const (
	SmallSecurity = 4
	BookedPayCut  = 15
	PrisonEntries = 3
)

// World events. One begins every EventEvery of the game's clock, up to
// EventSpread later than its half day does, so that nobody can set a watch by
// them; eventLasts says how long each kind goes on.
const (
	EventEvery  = 12 * time.Hour
	EventSpread = 6 * time.Hour
	// HuntedPace is how much faster than its own rate a trace runs on an
	// agent the government pays for tips about. On the state's own servers a
	// hostile government has set the pace already.
	HuntedPace = 1.3
	// GuardPace is how much faster a trace runs on an agent where an
	// organisation is on its guard against them, which it is for GuardLasts,
	// in seconds of play, once it has noticed something loud they did.
	GuardPace  = 1.25
	GuardLasts = 24 * GameHour
	// NewsKept is how far back the news goes on the game's clock, and
	// NewsShown how much of it there is to read at most.
	NewsKept  = 3 * 24 * time.Hour
	NewsShown = 20
)

// eventLasts is how long each kind of world event goes on, on the game's
// clock.
var eventLasts = map[string]time.Duration{
	EventUpdate:     12 * time.Hour,
	EventMonitoring: 12 * time.Hour,
	EventRelay:      8 * time.Hour,
	EventBounty:     24 * time.Hour,
	EventWar:        24 * time.Hour,
	EventManhunt:    12 * time.Hour,
}
