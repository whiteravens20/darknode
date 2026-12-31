// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

// Package game is the game's logic. Everything that decides an outcome runs
// here, on the server; the browser only shows the state and sends commands.
package game

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Env is what the game needs to run: the database, the world catalogue and
// the clocks.
type Env struct {
	Store *store.Store
	World *world.World
	Clock Clock
	// Schedule is what happens in the world, and when. A world without one
	// is quiet.
	Schedule *Schedule
	// Now returns the real time; tests replace it.
	Now func() time.Time
	// Engine is the simulation loop, which holds everything that is live:
	// the route a player is building and the connection they are on. It is
	// set by NewEngine, and is nil in a test that runs no loop.
	Engine *Engine

	// turns lets one player's commands run only one at a time. A command
	// reads the run, decides and writes, and two of the same player's
	// commands interleaved could both act on what only one of them should:
	// take the same contract's pay twice, or fill the board twice. Players
	// are spread over a fixed set of locks, which costs nothing per account;
	// two players who share one only wait out each other's few milliseconds.
	turns [64]sync.Mutex
}

// NewEnv is the game played in a world, by the clock of an instance first
// started at the given moment, with everything that happens in it by itself.
func NewEnv(s *store.Store, w *world.World, launched time.Time, now func() time.Time) *Env {
	clock := Clock{Epoch: w.Epoch, Launched: launched}
	return &Env{Store: s, World: w, Clock: clock, Schedule: NewSchedule(w, clock), Now: now}
}

// turn is the lock a player's commands take.
func (e *Env) turn(account int64) *sync.Mutex {
	return &e.turns[uint64(account)%uint64(len(e.turns))]
}

// Player is the signed-in account a command or a snapshot is for.
type Player struct {
	AccountID int64
	Username  string
}

// StartRun begins a new run for the player with the starting gateway, money,
// software and address book. It fails with store.ErrRunActive when the
// player already has a run.
func (e *Env) StartRun(ctx context.Context, p Player) error {
	n := store.NewRun{
		AccountID: p.AccountID,
		Gateway:   StartGateway,
		Bank:      e.World.Start.Bank.ID,
		Balance:   StartBalance,
	}
	for _, sw := range e.World.Start.Software {
		n.Software = append(n.Software, store.Installed{Software: sw.ID, Version: sw.Version})
	}
	for _, s := range e.World.Start.Links {
		n.Known = append(n.Known, s.ID)
	}
	// The addresses in the news are anybody's to read, a new agent's too.
	for _, s := range e.inTheNews() {
		if !slices.Contains(n.Known, s.ID) {
			n.Known = append(n.Known, s.ID)
		}
	}
	_, err := e.Store.CreateRun(ctx, n)
	return err
}
