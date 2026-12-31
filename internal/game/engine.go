// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Tick is the simulation's pace. One ticker drives every live run: a
// goroutine per player per tick would be hundreds of wake-ups a second for
// work that takes microseconds, so the loop advances them all in one pass.
// BenchmarkEngineAdvance measures that pass.
const Tick = 100 * time.Millisecond

// liveReport is how often a browser is told where the running programs and
// the trace have got to. Ten times a second is the simulation's pace, not a
// progress bar's.
const liveReport = 500 * time.Millisecond

// finishedTool is a program that came to an end in this tick.
type finishedTool struct {
	account int64
	tool    *running
	// runID, server and source say where root was won and from which node,
	// when that is what finished.
	runID  int64
	server string
	source string
	at     time.Time
}

// exposureFlush is how often the online time counted in memory is written to
// the database. In between, the loop spares the database a write per player
// per tick; a crash or a restart loses at most this much of a player's time.
const exposureFlush = 5 * time.Second

// Publisher is how the simulation reaches the browsers that are watching. The
// HTTP side implements it; the game knows nothing about streams.
type Publisher interface {
	// Publish sends one delta to every stream of one account.
	Publish(account int64, kind string, d Delta)
	// Broadcast sends one delta to every open stream.
	Broadcast(kind string, d Delta)
}

// Engine is the simulation loop: the one place where time passes. Everything
// that happens by itself while a player is online is advanced here, from the
// clock the whole world shares to the online time a run is judged by, and
// later the trace and the running tools.
//
// It takes the time from Env.Now, never from the database: one clock decides,
// and the same clock is the one the tests set.
type Engine struct {
	env *Env
	out Publisher
	log *slog.Logger

	mu   sync.Mutex
	live map[int64]*liveRun
	// worldDay is the day of the game's clock the loop last saw, so a new one
	// is noticed: it changes the files of the day and the boards with them.
	worldDay time.Time
	// worldMinute is the world minute last broadcast, so the clock is sent
	// when it changes and not a dozen times a second.
	worldMinute time.Time
	// happening are the numbers of the world events going on when the loop
	// last looked, so that one beginning or ending is noticed; nil before
	// the first look.
	happening map[int64]bool
}

// liveRun is what the loop keeps for one player: the time counted, and the
// state of the run that exists only while they are playing.
type liveRun struct {
	// streams is how many of the account's browsers are watching. Online
	// time is counted while at least one is.
	streams int
	// part is online time of less than a second, waiting to become one.
	part time.Duration
	// owed is whole seconds counted but not yet written to the database.
	owed int64
	// route are the relays chosen for the next connection.
	route []*world.Server
	// conn is the live connection, or nil.
	conn *Connection
	// trace is the trace coming down the route, or nil. It outlives the
	// connection: an administrator cutting the player off does not stop it.
	trace *trace
	// probe is AddressProbe at work, or nil. It needs no connection.
	probe *probing
	// meter says whether the run has the program that shows the trace
	// exactly, and runID is the run the live state belongs to.
	meter bool
	runID int64
	// offlineAt is when the last browser stopped watching. What is live
	// outlives it by OfflineGrace, so a reload is not a way out.
	offlineAt time.Time
}

// NewEngine returns the loop for env, publishing through out.
// The env is given a reference back to the loop, because the commands a
// player types reach the live state — the route, the connection — through it.
func NewEngine(env *Env, out Publisher, log *slog.Logger) *Engine {
	e := &Engine{env: env, out: out, log: log, live: map[int64]*liveRun{}}
	env.Engine = e
	return e
}

// Join records that one more stream of the account is open, which is what
// being online means here: the player's time starts counting.
func (e *Engine) Join(account int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.liveLocked(account)
	r.streams++
	r.offlineAt = time.Time{}
}

// Leave records that one of the account's streams closed. The part of a
// second not yet counted is dropped, which is the same rounding a restart
// does. What the player had running stays for OfflineGrace, and the loop
// clears it from there.
func (e *Engine) Leave(account int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.live[account]
	if r == nil {
		return
	}
	if r.streams > 0 {
		r.streams--
	}
	if r.streams == 0 {
		r.part = 0
		r.offlineAt = e.env.Now()
	}
}

// Online reports how many accounts are being counted as online.
func (e *Engine) Online() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, r := range e.live {
		if r.streams > 0 {
			n++
		}
	}
	return n
}

// Run advances the simulation until ctx ends, then writes down what it
// counted. It is the only goroutine that ticks.
func (e *Engine) Run(ctx context.Context) {
	e.mu.Lock()
	e.worldMinute = e.env.Clock.Now(e.env.Now()).Truncate(time.Minute)
	e.worldDay = gameDay(e.env.Clock.Now(e.env.Now()))
	e.mu.Unlock()
	e.eventsTurned(e.env.Now())

	ticker := time.NewTicker(Tick)
	defer ticker.Stop()
	flush := time.NewTicker(exposureFlush)
	defer flush.Stop()

	for {
		select {
		case <-ctx.Done():
			// The time already counted is worth writing down even though the
			// context that would have carried the query is finished.
			write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			e.flush(write)
			cancel()
			return
		case <-ticker.C:
			e.tick(ctx, Tick, e.env.Now())
		case <-flush.C:
			counted := e.flush(ctx)
			e.refreshDeadlines(ctx, counted)
			e.refreshRoots(ctx, counted)
			e.refreshBackups(ctx, counted)
			// The walks after a break-in and the windows on a debt are both
			// measured in online time, which has just been written down.
			e.advanceInvestigations(ctx)
			e.advanceDebts(ctx)
			e.advanceLaunderings(ctx)
		}
	}
}

// tick advances the simulation by dt and writes down the few things a tick
// produces that have to outlive it: the root a program won, and the end of a
// run the trace caught. The advancing itself is step, which touches no
// database at all.
func (e *Engine) tick(ctx context.Context, dt time.Duration, now time.Time) {
	finished, busted, dropped, copied, stale, wiped, probed := e.step(dt, now)
	for _, p := range probed {
		e.probeDone(ctx, p)
	}
	// The lines a LogWiper cleared go first, in their order, so that one
	// that finished in the same step finds its log as it left it.
	cleaned := map[int64]bool{}
	for _, w := range wiped {
		if _, err := e.env.Store.WipeOneLog(ctx, w.runID, w.server, w.version); err != nil && ctx.Err() == nil {
			e.log.Error("clear a line of a log", "run", w.runID, "server", w.server, "err", err)
		}
		cleaned[w.account] = true
	}
	for _, f := range finished {
		if f.tool.kill != "" {
			e.killDone(ctx, f)
			continue
		}
		if f.tool.wipe != nil {
			e.wipeDone(ctx, f)
			delete(cleaned, f.account)
			continue
		}
		if f.tool.decrypt != "" {
			e.decryptDone(ctx, f)
			continue
		}
		if f.tool.edit != nil {
			e.editDone(ctx, f)
			continue
		}
		password := f.tool.Layer == LayerPassword
		if f.tool.social != nil {
			if !e.socialDone(ctx, f) {
				continue
			}
			password = true
		}
		if password && !f.tool.rooted {
			e.keyNeeded(ctx, f)
			continue
		}
		if !f.tool.rooted {
			continue
		}
		// Root lasts a day of play — on a server with a key layer, counted
		// from when the key was taken — and winning it is an act the server
		// writes down like any other.
		grant := e.env.Store.GrantRoot(ctx, f.runID, f.server, f.at)
		if f.tool.rootFrom != nil {
			grant = e.env.Store.GrantRootFrom(ctx, f.runID, f.server, f.at, *f.tool.rootFrom)
		}
		if grant != nil && ctx.Err() == nil {
			e.log.Error("write down root", "run", f.runID, "server", f.server, "err", grant)
		}
		if err := e.env.Store.AddLogs(ctx, f.runID, []store.LogEntry{{
			Server: f.server, HopIndex: 0, WorldTime: e.env.Clock.Now(f.at),
			Action: ActionRoot, SourceIP: f.source,
		}}); err != nil && ctx.Err() == nil {
			e.log.Error("write down the root in the log", "run", f.runID, "server", f.server, "err", err)
		}
		// The log is the player's to read now, and the servers its lines
		// came from are noted.
		e.noteFromLog(ctx, f.account, f.server)
		// Somebody may be paying for exactly this.
		e.payBounty(ctx, f.account, f.runID, f.server)
		// The servers the run knows say where it holds root, so the whole run
		// goes out again, not only the connection.
		e.publishRun(ctx, f.account)
	}
	for _, f := range copied {
		// The copy is the player's now, and the server writes down that it
		// was taken.
		if err := e.env.Store.CopyToGateway(ctx, f.runID, store.GatewayFile{
			Server: f.server, Path: f.path, SizeMB: f.sizeMB, CopiedAt: f.at,
		}); err != nil && ctx.Err() == nil {
			e.log.Error("write down a copied file", "run", f.runID, "path", f.path, "err", err)
			continue
		}
		if err := e.env.Store.AddLogs(ctx, f.runID, []store.LogEntry{{
			Server: f.server, HopIndex: 0, WorldTime: e.env.Clock.Now(f.at),
			Action: ActionCopy, Severity: severityOf(ActionCopy, true),
		}}); err != nil && ctx.Err() == nil {
			e.log.Error("write down a copy in the log", "run", f.runID, "err", err)
		}
		e.out.Publish(f.account, DeltaAlert, AlertDelta{
			Text: fmt.Sprintf("%s is on your gateway.", f.path), Kind: KindOK,
		})
		// The file is marked as taken, and the copy is a new line in the log.
		e.publishRun(ctx, f.account)
	}
	for _, d := range dropped {
		// The grace ran out with nobody watching, or an administrator cut the
		// connection: what the player left in the logs is read by whoever
		// owns them, exactly as if they had typed `disconnect`.
		run, err := e.env.Store.ActiveRun(ctx, d.account)
		if err != nil || run == nil {
			if err != nil && ctx.Err() == nil {
				e.log.Error("read the run a dropped connection belonged to", "account", d.account, "err", err)
			}
			continue
		}
		if _, err := e.env.OpenInvestigation(ctx, run, d.conn.Target, d.conn.Route); err != nil && ctx.Err() == nil {
			e.log.Error("open an investigation after a dropped connection", "run", run.ID, "err", err)
		}
		// The server it was on is gone from the run's state.
		e.publishRun(ctx, d.account)
	}
	for _, account := range stale {
		e.publishRun(ctx, account)
	}
	// The log the panel shows moved by a line or more.
	for account := range cleaned {
		e.publishRun(ctx, account)
	}
	// A new day of the game's clock brings every owner's file of the day and
	// takes the oldest away, so the files and the boards of everybody online
	// have moved.
	for _, account := range e.dayTurned(now) {
		e.refresh(ctx, account)
	}
	if begun, changed := e.eventsTurned(now); changed {
		e.worldMoved(ctx, begun)
	}
	for _, b := range busted {
		if b.server != nil {
			e.caught(ctx, b)
			continue
		}
		if err := e.env.Store.EndRun(ctx, b.runID, b.at, store.OutcomeBusted); err != nil && ctx.Err() == nil {
			e.log.Error("end a run the trace caught", "run", b.runID, "err", err)
			continue
		}
		e.log.Info("run ended: the trace reached the gateway", "account", b.account, "run", b.runID)
		// The run is gone, and the loop cannot build a state without the
		// database, so the browser is asked to take a fresh snapshot.
		e.out.Publish(b.account, DeltaResync, ResyncDelta{})
	}
}

// caught writes down what the trace reaching the gateway came to on a small
// offence: an entry on the agent's record, the third of which is prison. The
// visit is answered for, so a walk an administrator's cut opened for it has
// nothing left to do.
func (e *Engine) caught(ctx context.Context, b bustedRun) {
	run, err := e.env.Store.ActiveRun(ctx, b.account)
	if err != nil || run == nil || run.ID != b.runID {
		if err != nil && ctx.Err() == nil {
			e.log.Error("read the run the trace caught", "account", b.account, "err", err)
		}
		return
	}
	booking, n, err := e.env.book(ctx, run, b.server, 0)
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("book an agent the trace caught", "run", run.ID, "err", err)
		}
		return
	}
	if err := e.env.Store.CloseWalks(ctx, run.ID, b.server.ID, b.since); err != nil && ctx.Err() == nil {
		e.log.Error("close the walks of a visit answered for", "run", run.ID, "err", err)
	}
	e.out.Publish(b.account, DeltaAlert, AlertDelta{
		Text: fmt.Sprintf("The trace from %s reached your gateway, and cut your connection.", b.server.Name), Kind: KindError,
	})
	e.booked(ctx, b.account, run, booking, n)
}

// booked tells the player of an entry the police wrote on their record, and
// with the third, ends the run.
func (e *Engine) booked(ctx context.Context, account int64, run *store.Run, b store.Booking, n int) {
	for _, text := range e.env.bookedLines(run, b, n) {
		e.out.Publish(account, DeltaAlert, AlertDelta{Text: text, Kind: KindError})
	}
	if n < PrisonEntries {
		// The record, the board and the servers known have all moved. The
		// board is dealt again, so that an agent it now keeps every offer
		// from is given something they can take on.
		e.refresh(ctx, account)
		return
	}
	if err := e.env.Store.EndRun(ctx, run.ID, e.env.Now(), store.OutcomePrison); err != nil {
		if ctx.Err() == nil {
			e.log.Error("end a run at the third entry", "run", run.ID, "err", err)
		}
		return
	}
	e.log.Info("run ended: the third entry on the record", "account", account, "run", run.ID)
	e.out.Publish(account, DeltaAlert, AlertDelta{Text: "This run is over.", Kind: KindError})
	e.out.Publish(account, DeltaResync, ResyncDelta{})
}

// stopTrace ends a trace still coming down the route after an administrator
// cut the player off a server whose walk has caught them since: that visit is
// answered for.
func (e *Engine) stopTrace(account int64, server *world.Server) {
	e.mu.Lock()
	r := e.live[account]
	stopped := r != nil && r.trace != nil && r.trace.kicked && r.trace.target == server
	if stopped {
		r.trace = nil
	}
	e.mu.Unlock()
	if stopped {
		e.out.Publish(account, DeltaTrace, TraceDelta{Trace: e.TraceView(account)})
	}
}

// probeNews is how far AddressProbe has got, due to the browser.
type probeNews struct {
	account int64
	view    *ProbingView
}

// wipedLine is a line of a log a LogWiper cleared in a step.
type wipedLine struct {
	account, runID int64
	server         string
	version        int
}

// wipeDone tells the player the LogWiper has finished, and what it left. With
// nothing of the run's left standing in that log, a trace that has not reached
// the hop yet loses the trail there.
func (e *Engine) wipeDone(ctx context.Context, f finishedTool) {
	name := f.server
	if s, ok := e.env.World.ServerByID(f.server); ok {
		name = s.Name
	}
	e.out.Publish(f.account, DeltaAlert, AlertDelta{
		Text: fmt.Sprintf("LogWiper v%d finished: %d line(s) of yours cleared from the log of %s.",
			f.tool.Version, f.tool.wipe.lines, name),
		Kind: KindOK,
	})
	switch f.tool.Version {
	case 1:
		e.out.Publish(f.account, DeltaAlert, AlertDelta{
			Text: "  Each one leaves a mark where it was. Somebody competent and patient could still read it.",
			Kind: KindDim,
		})
	case 3:
		e.out.Publish(f.account, DeltaAlert, AlertDelta{
			Text: "  Nothing left, and nothing to say the log was touched at all.",
			Kind: KindDim,
		})
	}
	entries, err := e.env.Store.LogsOn(ctx, f.runID, f.server)
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("read a log a LogWiper finished", "run", f.runID, "server", f.server, "err", err)
		}
		return
	}
	standing := false
	for _, entry := range entries {
		standing = standing || !entry.Wiped()
	}
	if !standing {
		e.BreakTrail(f.account, f.server)
	}
	e.publishRun(ctx, f.account)
}

// decryptDone writes down that the run decrypted a file, and the line the
// server keeps of it, and tells the player. A file destroyed while the
// Decrypter worked on it took the work with it.
func (e *Engine) decryptDone(ctx context.Context, f finishedTool) {
	name := f.server
	if s, ok := e.env.World.ServerByID(f.server); ok {
		name = s.Name
	}
	gone, err := e.env.Store.DeletedFiles(ctx, f.runID, f.server, BackupAfter)
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("read the files a Decrypter finished on", "run", f.runID, "server", f.server, "err", err)
		}
		return
	}
	if d, destroyed := gone[f.tool.decrypt]; destroyed && !d.Back {
		e.out.Publish(f.account, DeltaAlert, AlertDelta{
			Text: fmt.Sprintf("Decrypter v%d came to nothing: %s was destroyed while it worked.", f.tool.Version, f.tool.decrypt),
			Kind: KindError,
		})
		return
	}
	if err := e.env.Store.MarkDecrypted(ctx, f.runID, f.server, f.tool.decrypt, f.at); err != nil {
		if ctx.Err() == nil {
			e.log.Error("write down a decrypted file", "run", f.runID, "path", f.tool.decrypt, "err", err)
		}
		return
	}
	// Decrypting is an act against the server, and like a copy it goes in
	// the log once it is done.
	if err := e.env.Store.AddLogs(ctx, f.runID, []store.LogEntry{{
		Server: f.server, HopIndex: 0, WorldTime: e.env.Clock.Now(f.at),
		Action: ActionDecrypt, SourceIP: f.source, Severity: severityOf(ActionDecrypt, false),
	}}); err != nil && ctx.Err() == nil {
		e.log.Error("write down a decryption in the log", "run", f.runID, "err", err)
	}
	e.out.Publish(f.account, DeltaAlert, AlertDelta{
		Text: fmt.Sprintf("Decrypter v%d finished: %s on %s reads plain now.", f.tool.Version, f.tool.decrypt, name),
		Kind: KindOK,
	})
	// The file reads plain in the panel, and the log has a new line.
	e.publishRun(ctx, f.account)
}

// keyNeeded tells a player who has opened the password of a server with a
// key layer that root there needs the administrator's private key as well,
// and where the hunt for it starts: the layer names the machine that keeps
// the staff list, whose address the player has from then on.
func (e *Engine) keyNeeded(ctx context.Context, f finishedTool) {
	s, ok := e.env.World.ServerByID(f.server)
	if !ok || s.Key == nil {
		return
	}
	if err := e.env.Store.LearnServer(ctx, f.runID, s.Key.Issuer.ID); err != nil {
		if ctx.Err() == nil {
			e.log.Error("write down the address a key layer names", "run", f.runID, "err", err)
		}
		return
	}
	e.out.Publish(f.account, DeltaAlert, AlertDelta{
		Text: fmt.Sprintf("The password of %s is open, and root needs %s's private key as well: `key <path>` with a copy on your gateway.",
			s.Name, s.Key.Admin),
		Kind: KindError,
	})
	e.out.Publish(f.account, DeltaAlert, AlertDelta{
		Text: fmt.Sprintf("  Lost keys go through %s at %s.", s.Key.Issuer.Name, s.Key.Issuer.IP),
		Kind: KindDim,
	})
	// The list of addresses has grown.
	e.publishRun(ctx, f.account)
}

// editDone writes down what the LogEditor changed and tells the player. A
// line of the run's cleared while it worked had nothing left to change.
func (e *Engine) editDone(ctx context.Context, f finishedTool) {
	job := f.tool.edit
	name := f.server
	if s, ok := e.env.World.ServerByID(f.server); ok {
		name = s.Name
	}
	if job.ref.run != 0 {
		changed, err := e.env.Store.EditLog(ctx, f.runID, job.ref.run, job.source, f.tool.Version, f.at)
		if err != nil {
			if ctx.Err() == nil {
				e.log.Error("write down an edit of a log", "run", f.runID, "server", f.server, "err", err)
			}
			return
		}
		if !changed {
			e.out.Publish(f.account, DeltaAlert, AlertDelta{
				Text: fmt.Sprintf("LogEditor v%d came to nothing: line %d was cleared while it worked.", f.tool.Version, job.number),
				Kind: KindError,
			})
			return
		}
	} else if err := e.env.Store.EditWorldLog(ctx, f.runID, f.server, job.ref.world, job.source, f.tool.Version, f.at); err != nil {
		if ctx.Err() == nil {
			e.log.Error("write down an edit of a log", "run", f.runID, "server", f.server, "err", err)
		}
		return
	}
	e.out.Publish(f.account, DeltaAlert, AlertDelta{
		Text: fmt.Sprintf("LogEditor v%d finished: line %d of the log of %s now says it came from %s.",
			f.tool.Version, job.number, name, job.source),
		Kind: KindOK,
	})
	if f.tool.Version == 1 {
		e.out.Publish(f.account, DeltaAlert, AlertDelta{
			Text: "  It shows it was edited. A careful organisation will see through it.",
			Kind: KindDim,
		})
	}
	// The log the panel shows has changed.
	e.publishRun(ctx, f.account)
}

// bustedRun is a run the trace reached the gateway of. With a server, it was
// a small offence there: the agent is booked, and the run goes on; since is
// when the trace started, which a walk of the same visit began after.
type bustedRun struct {
	account int64
	runID   int64
	at      time.Time
	server  *world.Server
	since   time.Time
}

// copiedFile is a file that finished coming down the line in this tick.
type copiedFile struct {
	account int64
	runID   int64
	server  string
	path    string
	sizeMB  int
	at      time.Time
}

// droppedConnection is a connection that ended without the player typing
// `disconnect`: the grace ran out on it, or an administrator cut it. It counts
// as a disconnect in every way, logs included, so whatever was left in them is
// now somebody's to read.
type droppedConnection struct {
	account int64
	conn    *Connection
}

// step advances the simulation by dt, publishes what changed, and returns the
// programs that finished and the runs the trace caught. It touches the
// database never and the clock once, so a tick costs the same whether one
// player is online or a hundred.
func (e *Engine) step(dt time.Duration, now time.Time) ([]finishedTool, []bustedRun, []droppedConnection, []copiedFile, []int64, []wipedLine, []probedServer) {
	minute := e.env.Clock.Now(now).Truncate(time.Minute)

	// Deltas go out after the lock is given up: the hub takes a lock of its
	// own, and the loop must never hold two at once.
	var connected, traced []int64
	// stale are the accounts whose whole run state has to go out again: what
	// changed is read from the database, which step never touches.
	var stale []int64
	var done []finishedTool
	var busted []bustedRun
	var dropped []droppedConnection
	var copied []copiedFile
	var wiped []wipedLine
	var probed []probedServer
	var probes []probeNews
	var alerts []alert

	e.mu.Lock()
	watching := 0
	for account, r := range e.live {
		online := r.streams > 0
		if online {
			watching++
			r.part += dt
			if r.part >= time.Second {
				seconds := int64(r.part / time.Second)
				r.owed += seconds
				r.part -= time.Duration(seconds) * time.Second
			}
		} else if now.Sub(r.offlineAt) >= OfflineGrace {
			// The grace is over with nobody watching: the connection closes
			// exactly as a disconnect would close it, and so does the trace
			// that came down it. A trace an administrator left running is
			// not the connection's: closing the tab is no way out of it, and
			// it keeps coming until it reaches the gateway. An account that
			// owes nothing and has nothing live left is forgotten.
			if r.conn != nil {
				dropped = append(dropped, droppedConnection{account: account, conn: r.conn})
			}
			r.conn = nil
			r.probe = nil
			if r.trace != nil && !r.trace.kicked {
				r.trace = nil
			}
			if r.trace == nil {
				if r.owed == 0 {
					delete(e.live, account)
				}
				continue
			}
		}
		// AddressProbe works on its own clock, connected or not.
		if found, tell := r.advanceProbe(dt, now); found != nil || tell {
			if found != nil {
				found.account = account
				probed = append(probed, *found)
			}
			var view *ProbingView
			if r.probe != nil {
				view = r.probe.view()
			}
			probes = append(probes, probeNews{account: account, view: view})
		}
		// Through the grace the simulation runs on: closing a tab is not a
		// way out of a trace that is already coming.
		if r.conn != nil && r.conn.State == StateConnecting && now.Sub(r.conn.opened) >= Handshake {
			r.conn.State = StateConnected
			r.conn.reported = now
			connected = append(connected, account)
			// The files of the server can be listed now.
			stale = append(stale, account)
			continue
		}
		if r.conn != nil {
			// The programs at work share the gateway's processor. A browser
			// is told how far they have got a few times a second, and at
			// once when one of them finishes.
			finished, cleared := r.conn.advanceTools(dt, r.conn.cpuMHz)
			down := r.conn.stopServices(finished)
			for _, tool := range cleared {
				wiped = append(wiped, wipedLine{
					account: account, runID: r.conn.runID, server: r.conn.Target.ID, version: tool.Version,
				})
			}
			if len(finished) > 0 || len(cleared) > 0 {
				r.conn.reported = now
				connected = append(connected, account)
				for _, tool := range finished {
					source := ""
					if n := len(r.conn.Route); n > 0 {
						source = r.conn.Route[n-1].IP.String()
					}
					done = append(done, finishedTool{
						account: account, tool: tool,
						runID: r.conn.runID, server: r.conn.Target.ID, source: source, at: now,
					})
				}
			} else if (len(r.conn.tools) > 0 || r.conn.transfer != nil) &&
				now.Sub(r.conn.reported) >= liveReport {
				r.conn.reported = now
				connected = append(connected, account)
			}
			// The server went down with its last service, and the connection
			// with it: as when the player leaves, the live trace goes too, and
			// what the logs hold is read.
			if down {
				dropped = append(dropped, droppedConnection{account: account, conn: r.conn})
				r.conn = nil
				connected = append(connected, account)
				if r.trace != nil && !r.trace.kicked {
					r.trace = nil
					traced = append(traced, account)
				}
				continue
			}
			// Somebody paranoid who saw through a try reports it: the
			// administrator cuts the connection, and what the logs hold is
			// read, as when the player leaves.
			if who := reportedBy(finished); who != "" {
				alerts = append(alerts, alert{account,
					fmt.Sprintf("%s reported you. The administrator of %s cut your connection.", who, r.conn.Target.Name), KindError})
				dropped = append(dropped, droppedConnection{account: account, conn: r.conn})
				r.conn = nil
				connected = append(connected, account)
				if r.trace != nil && !r.trace.kicked {
					r.trace = nil
					traced = append(traced, account)
				}
				continue
			}
			// A file comes down the line on the modem's time, not the
			// processor's, so it is advanced by the clock alone.
			if tr := r.conn.transfer; tr != nil {
				tr.left -= dt
				if tr.left <= 0 {
					copied = append(copied, copiedFile{
						account: account, runID: r.conn.runID, server: r.conn.Target.ID,
						path: tr.path, sizeMB: tr.sizeMB, at: now,
					})
					r.conn.transfer = nil
					r.conn.reported = now
					connected = append(connected, account)
				}
			}
		}
		if r.trace == nil {
			continue
		}

		progress := r.trace.advance(dt)
		switch {
		case progress >= 1:
			// The trace is at the gateway. What that comes to depends on
			// where it came from: the end of the run, an entry on the
			// agent's record, or on the practice machine, the connection.
			switch e.env.catchAt(r.trace.target) {
			case catchEnds:
				busted = append(busted, bustedRun{account: account, runID: r.runID, at: now})
				alerts = append(alerts, alert{account, "The trace reached your gateway. This run is over.", KindError})
				r.conn, r.trace, r.probe = nil, nil, nil
				continue
			case catchBooks:
				busted = append(busted, bustedRun{account: account, runID: r.runID, at: now,
					server: r.trace.target, since: r.trace.started})
			case catchPractice:
				alerts = append(alerts, alert{account,
					"The trace reached your gateway. On the practice machine that costs you the connection and nothing more; in the field it would be an entry on your record at the police.",
					KindError})
			}
			if r.conn != nil {
				r.conn = nil
				connected = append(connected, account)
			}
			r.trace = nil
			traced = append(traced, account)
			continue

		case r.trace.admin && progress >= AdminKicks && !r.trace.kicked:
			r.trace.kicked = true
			if r.conn != nil {
				alerts = append(alerts, alert{account,
					fmt.Sprintf("An administrator on %s cut your connection. The trace is still coming down your route: clear the log on a relay it has not reached yet, or it reaches your gateway.",
						r.conn.Target.Name), KindError})
				// Being cut off is a disconnect too: what the player left in
				// the logs is now the organisation's to read.
				dropped = append(dropped, droppedConnection{account: account, conn: r.conn})
				r.conn = nil
				connected = append(connected, account)
			}

		case r.trace.admin && progress >= AdminClosesLayer && !r.trace.closedLayer:
			r.trace.closedLayer = true
			if r.conn != nil {
				rooted := r.conn.Root
				if layer := r.conn.closeOneLayer(); layer != "" {
					alerts = append(alerts, alert{account,
						fmt.Sprintf("Somebody on %s noticed and closed the %s again.",
							r.conn.Target.Name, layer), KindError})
					connected = append(connected, account)
					if rooted && !r.conn.Root {
						// Without root on this connection the files that
						// needed it cannot be read, and the log is shut.
						stale = append(stale, account)
					}
				}
			}
		}
		if now.Sub(r.trace.reported) >= liveReport {
			r.trace.reported = now
			traced = append(traced, account)
		}
	}
	moved := !minute.Equal(e.worldMinute)
	if moved {
		e.worldMinute = minute
	}
	e.mu.Unlock()

	for _, account := range connected {
		e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: e.ConnectionView(account)})
	}
	for _, account := range traced {
		e.out.Publish(account, DeltaTrace, TraceDelta{Trace: e.TraceView(account)})
	}
	for _, a := range alerts {
		e.out.Publish(a.account, DeltaAlert, AlertDelta{Text: a.text, Kind: a.kind})
	}
	for _, f := range done {
		e.log.Info("program finished", "account", f.account, "program", f.tool.Software, "opens", string(f.tool.Layer))
	}
	// The clock is the same for everyone, so it goes out once, to everyone.
	if moved && watching > 0 {
		e.out.Broadcast(DeltaWorld, WorldDelta{WorldTime: minute.UTC()})
	}
	for _, n := range probes {
		e.out.Publish(n.account, DeltaProbe, ProbeDelta{Probe: n.view})
	}
	return done, busted, dropped, copied, stale, wiped, probed
}

// alert is a line the game says of its own accord, queued until the lock is
// given up.
type alert struct {
	account int64
	text    string
	kind    string
}

// ArmTrace starts the trace against the player's connection, if one is not
// running already. Everything that counts as an act on the target arms it:
// setting an intrusion program to work, or reading what needed root.
func (e *Engine) ArmTrace(account int64, run *store.Run) {
	now := e.env.Now()
	events := e.env.events()

	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil || r.trace != nil {
		e.mu.Unlock()
		return
	}
	// A public service does not work out where its readers are. Breaking
	// into one for what it keeps behind root is still a break-in, and it
	// still goes in the log, but nobody comes down the line for it.
	if r.conn.Target.Type().Public() {
		e.mu.Unlock()
		return
	}
	r.runID = run.ID
	r.meter = hasTool(run, traceTool)
	r.trace = newTrace(r.conn, stanceOf(events, r.conn.Target), run.Gateway.Security,
		func(server string) bool { return holdsRoot(run, server) }, now)
	// Who the agent is to the government and to the organisation sets the
	// pace as well.
	r.trace.rate *= tracePace(events, run, r.conn.Target)
	view := r.trace.view(r.meter)
	target := r.conn.Target.Name
	e.mu.Unlock()

	e.out.Publish(account, DeltaTrace, TraceDelta{Trace: view})
	e.out.Publish(account, DeltaAlert, AlertDelta{
		Text: fmt.Sprintf("%s has started working out where you are.", target),
		Kind: KindError,
	})
}

// BreakTrail is the one way out of a trace that is already coming: the logs
// on a hop it has not reached yet are cleared, so the line it would have
// followed back is gone and it stops where it stands.
//
// It reports whether that is what happened. Clearing the log of the hop the
// trace already stands on, or of one it has passed, changes nothing: it has
// read those lines already.
func (e *Engine) BreakTrail(account int64, server string) bool {
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.trace == nil {
		e.mu.Unlock()
		return false
	}
	at := r.trace.at()
	broke := false
	for i, h := range r.trace.hops {
		if h.id == server && i > at {
			broke = true
			break
		}
	}
	if broke {
		r.trace = nil
	}
	e.mu.Unlock()

	if broke {
		e.out.Publish(account, DeltaTrace, TraceDelta{Trace: nil})
		e.out.Publish(account, DeltaAlert, AlertDelta{
			Text: "The trail is broken. Whoever was following it has nothing left to follow.",
			Kind: KindOK,
		})
	}
	return broke
}

// Trace returns a copy of the player's live trace, or nil.
func (e *Engine) Trace(account int64) (*trace, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.live[account]
	if r == nil || r.trace == nil {
		return nil, false
	}
	copied := *r.trace
	return &copied, r.meter
}

// TraceView is what the browser is told about the trace.
func (e *Engine) TraceView(account int64) *TraceView {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.live[account]
	if r == nil || r.trace == nil {
		return nil
	}
	return r.trace.view(r.meter)
}

// flush writes the counted online time to the database. Accounts that owe the
// same number of seconds are updated in one statement, which is the usual
// case: everyone online for the whole window owes the same.
//
// A failed write loses the seconds it carried, deliberately: they are worth
// less than a loop that grows a backlog it can never clear.
func (e *Engine) flush(ctx context.Context) []int64 {
	var counted []int64
	for seconds, accounts := range e.takeOwed() {
		if err := e.env.Store.AddExposure(ctx, accounts, seconds); err != nil && ctx.Err() == nil {
			e.log.Error("count online time", "err", err, "accounts", len(accounts), "seconds", seconds)
			continue
		}
		counted = append(counted, accounts...)
	}
	return counted
}

// refreshDeadlines sends the run state again to the players whose online time
// was just written down and who hold a contract with a deadline: the time
// left on it is counted in that online time, and nothing else would tell the
// browser it went down. A contract that ran out of it is closed there and
// then, and the player told.
func (e *Engine) refreshDeadlines(ctx context.Context, accounts []int64) {
	holding, err := e.env.Store.HoldingDeadlines(ctx, accounts)
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("read who holds a deadline", "err", err)
		}
		return
	}
	for _, account := range holding {
		lines, err := e.env.CloseOverdue(ctx, account)
		if err != nil && ctx.Err() == nil {
			e.log.Error("close the contracts past their deadline", "account", account, "err", err)
		}
		for _, l := range lines {
			e.out.Publish(account, DeltaAlert, AlertDelta{Text: l.Text, Kind: l.Kind})
		}
		e.publishRun(ctx, account)
	}
}

// refreshBackups deals the board again and sends the run state to the players
// whose online time was just written down and brought back a file they
// destroyed or a criminal record they cleared: it is there again, and work
// may be offered on it. Either counts as just back for a few flushes, so a
// slow one does not miss it.
func (e *Engine) refreshBackups(ctx context.Context, accounts []int64) {
	back, err := e.env.Store.BackFromBackups(ctx, accounts, BackupAfter, int64(3*exposureFlush/time.Second))
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("read what came back from backups", "err", err)
		}
		return
	}
	for _, account := range back {
		e.refresh(ctx, account)
	}
}

// dayTurned reports the players online when a new day of the game's clock has
// begun since the loop last looked, and nobody otherwise. The first look only
// takes note of the day.
func (e *Engine) dayTurned(now time.Time) []int64 {
	day := gameDay(e.env.Clock.Now(now))
	e.mu.Lock()
	defer e.mu.Unlock()
	if day.Equal(e.worldDay) {
		return nil
	}
	first := e.worldDay.IsZero()
	e.worldDay = day
	if first {
		return nil
	}
	return e.onlineLocked()
}

// online are the players online.
func (e *Engine) online() []int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.onlineLocked()
}

// onlineLocked is online for a caller that holds the lock.
func (e *Engine) onlineLocked() []int64 {
	var online []int64
	for account, r := range e.live {
		if r.streams > 0 {
			online = append(online, account)
		}
	}
	slices.Sort(online)
	return online
}

// refresh brings the player's run up to date and sends it to them, for a
// change that time made rather than a command.
func (e *Engine) refresh(ctx context.Context, account int64) {
	if err := e.env.CatchUp(ctx, account); err != nil && ctx.Err() == nil {
		e.log.Error("bring a run up to date", "account", account, "err", err)
	}
	e.publishRun(ctx, account)
}

// refreshRoots sends the run state again to the players whose online time was
// just written down and whose root on a server ran out with it: the servers
// they know say where they hold root, and nothing else would tell the browser
// it is gone. A root counts as just lapsed for a few flushes, so a slow one
// does not miss it; sending the state twice changes nothing.
func (e *Engine) refreshRoots(ctx context.Context, accounts []int64) {
	lapsed, err := e.env.Store.RootsLapsing(ctx, accounts, RootLasts, int64(3*exposureFlush/time.Second))
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("read whose root lapsed", "err", err)
		}
		return
	}
	for _, account := range lapsed {
		e.publishRun(ctx, account)
	}
}

// takeOwed empties the counters and returns the accounts grouped by the
// seconds they owe. Forgetting an account that has stopped playing is the
// loop's own work, in step, because only it knows what is still live.
func (e *Engine) takeOwed() map[int64][]int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	var bySeconds map[int64][]int64
	for account, r := range e.live {
		if r.owed > 0 {
			if bySeconds == nil {
				bySeconds = map[int64][]int64{}
			}
			bySeconds[r.owed] = append(bySeconds[r.owed], account)
			r.owed = 0
		}
	}
	return bySeconds
}
