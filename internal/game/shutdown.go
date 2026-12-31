// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Taking a server down. With root, a player stops the services the server
// runs, one at a time or a few at once, each taking a while of the
// processor's time while the trace runs; the server goes down with its last
// one, for an hour of the game's clock, and the connection goes with it. A
// watchdog starts again whatever is stopped while it runs, so it goes first.
// From security 7 two watchdogs start each other again, and a watchdog with a
// kill at work on it starts nothing: both are stopped at once. What is
// stopped starts again when the player leaves: the whole job is one
// connection's.
//
// While the server is down it answers nothing: no connection to it, no route
// through it, no probe. A contract to take a server down is done once it has
// been down that hour, after the contract was taken on. A public service is
// not the player's to take down.

// DownTime is how long a server stays down, in seconds of play: an hour of
// the game's clock.
const DownTime = GameHour

// watchdogsFrom is the security from which a server runs two watchdogs.
const watchdogsFrom = 7

// servicesByType are the services a server runs besides its watchdogs, by
// the kind of server it is.
var servicesByType = map[world.ServerType][]string{
	world.TypeBank:             {"ledger", "auth", "web"},
	world.TypeCorporate:        {"mail", "files", "web"},
	world.TypeGovernment:       {"records", "auth", "mail"},
	world.TypeSocialSecurity:   {"records", "payments", "auth"},
	world.TypeISP:              {"routing", "dns"},
	world.TypeUniversity:       {"library", "mail", "web"},
	world.TypeLANHost:          {"desktop", "sync"},
	world.TypeDarkNodeTest:     {"practice", "web"},
	world.TypeCriminalDatabase: {"records", "auth", "search"},
	world.TypeStockMarket:      {"exchange", "feed", "auth"},
}

// servicesOf are the services a server runs, its watchdogs first.
func servicesOf(s *world.Server) []string {
	out := []string{"watchdog"}
	if s.Security >= watchdogsFrom {
		out = []string{"watchdog-1", "watchdog-2"}
	}
	rest, ok := servicesByType[s.Type()]
	if !ok {
		rest = []string{"files", "web"}
	}
	return append(out, rest...)
}

// isWatchdog reports whether a service is one of a server's watchdogs.
func isWatchdog(service string) bool {
	return strings.HasPrefix(service, "watchdog")
}

// killWork is the processor time stopping one service takes, in MHz·seconds:
// half of what breaking the server's password takes.
func killWork(security int) float64 {
	return layerWork(LayerPassword, security) / 2
}

// Errors a kill can be refused with.
var (
	ErrNoService      = errors.New("no such service")
	ErrServiceStopped = errors.New("the service is stopped")
)

// StartKill sets the stopping of a service of the server the player is on
// to work, as a program would be, sharing the processor with what else is
// at work.
func (e *Engine) StartKill(account int64, run *store.Run, service string) (*running, error) {
	events := e.env.events()
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		e.mu.Unlock()
		return nil, ErrNoConnection
	}
	conn := r.conn
	switch {
	case !slices.Contains(servicesOf(conn.Target), service):
		e.mu.Unlock()
		return nil, ErrNoService
	case conn.stopped[service]:
		e.mu.Unlock()
		return nil, ErrServiceStopped
	case slices.ContainsFunc(conn.tools, func(t *running) bool { return t.kill == service }):
		e.mu.Unlock()
		return nil, ErrToolRunning
	case len(conn.tools) >= maxParallel(run.Gateway):
		e.mu.Unlock()
		return nil, ErrTooManyTools
	}
	tool := &running{
		Software: "kill:" + service, Name: "kill " + service,
		work: workOn(events, conn.Target, killWork(conn.Target.Security)), kill: service,
	}
	conn.tools = append(conn.tools, tool)
	conn.reported = e.env.Now()
	view := conn.viewWithCPU(conn.cpuMHz)
	started := *tool
	e.mu.Unlock()

	e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
	return &started, nil
}

// stopServices settles what the kills that finished this tick did: each one
// stopped its service, unless a watchdog still running, with no kill at work
// on it, starts the service again — a watchdog started again included, which
// may start others. It reports whether every service is stopped now: the
// server is down. The caller holds the engine's lock.
func (c *Connection) stopServices(finished []*running) bool {
	var kills []*running
	for _, t := range finished {
		if t.kill != "" {
			kills = append(kills, t)
		}
	}
	if len(kills) == 0 {
		return false
	}
	if c.stopped == nil {
		c.stopped = map[string]bool{}
	}
	for _, t := range kills {
		c.stopped[t.kill] = true
	}
	for changed := true; changed; {
		changed = false
		for _, t := range kills {
			if c.stopped[t.kill] && c.watched(t.kill) {
				delete(c.stopped, t.kill)
				t.restarted, changed = true, true
			}
		}
	}
	for _, s := range servicesOf(c.Target) {
		if !c.stopped[s] {
			return false
		}
	}
	kills[len(kills)-1].downed = true
	return true
}

// watched reports whether a watchdog runs, with no kill at work on it, to
// start the service again — the service itself, stopped by then, being
// none. The caller holds the engine's lock.
func (c *Connection) watched(service string) bool {
	for _, s := range servicesOf(c.Target) {
		if !isWatchdog(s) || c.stopped[s] {
			continue
		}
		if !slices.ContainsFunc(c.tools, func(t *running) bool { return t.kill == s }) {
			return true
		}
	}
	return false
}

// serviceViews are the services of the server, as `services` lists them.
func (c *Connection) serviceViews() []ServiceView {
	var out []ServiceView
	for _, s := range servicesOf(c.Target) {
		state := "running"
		switch {
		case c.stopped[s]:
			state = "stopped"
		case slices.ContainsFunc(c.tools, func(t *running) bool { return t.kill == s }):
			state = "stopping"
		}
		out = append(out, ServiceView{Name: s, State: state})
	}
	return out
}

// ServiceView is a service of the server the player is on, and whether it
// runs, is being stopped, or is stopped.
type ServiceView struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// killDone writes down what a kill did — a service stopped, or started again
// by a watchdog — and, with the last service, the server going down. The
// connection is gone by then, and the logs are read as after any leaving.
func (e *Engine) killDone(ctx context.Context, f finishedTool) {
	t := f.tool
	name := f.server
	if s, ok := e.env.World.ServerByID(f.server); ok {
		name = s.Name
	}
	lines := []store.LogEntry{{
		Server: f.server, WorldTime: e.env.Clock.Now(f.at), Action: ActionKill, SourceIP: f.source,
		Severity: severityOf(ActionKill, false),
	}}
	if t.downed {
		lines = append(lines, store.LogEntry{
			Server: f.server, WorldTime: e.env.Clock.Now(f.at), Action: ActionShutdown, SourceIP: f.source,
			Severity: severityOf(ActionShutdown, false),
		})
	}
	if err := e.env.Store.AddLogs(ctx, f.runID, lines); err != nil && ctx.Err() == nil {
		e.log.Error("write down a service stopped", "run", f.runID, "server", f.server, "err", err)
	}
	switch {
	case t.restarted:
		e.out.Publish(f.account, DeltaAlert, AlertDelta{
			Text: fmt.Sprintf("A watchdog on %s started %s again.", name, t.kill), Kind: KindError,
		})
	case t.downed:
		run := e.runOf(ctx, f.account)
		if run == nil {
			return
		}
		if err := e.env.Store.ShutDown(ctx, f.runID, store.Shutdown{
			Server: f.server, MadeAt: f.at, Down: run.ExposureSeconds, Back: run.ExposureSeconds + DownTime,
		}); err != nil {
			if ctx.Err() == nil {
				e.log.Error("write down a server taken down", "run", f.runID, "server", f.server, "err", err)
			}
			return
		}
		e.out.Publish(f.account, DeltaAlert, AlertDelta{
			Text: fmt.Sprintf("%s stopped, the last of them: %s goes down, and your connection with it. It is back in %s of play.",
				t.kill, name, FormatGameDuration(DownTime)),
			Kind: KindOK,
		})
	default:
		e.out.Publish(f.account, DeltaAlert, AlertDelta{
			Text: fmt.Sprintf("%s stopped on %s.", t.kill, name), Kind: KindOK,
		})
	}
}

// downNow is how long each server that is down for the run is down yet, in
// seconds of play for somebody who stays online: one it took down itself, or
// a relay that is down for everybody. A server that is up is not in it.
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
	now := e.Clock.Now(e.Now())
	for _, ev := range e.events() {
		if ev.Kind == EventRelay {
			out[ev.Server.ID] = max(out[ev.Server.ID], ev.left(now))
		}
	}
	return out, nil
}

// downAnswer is what a server that is down answers: nothing, which says
// enough. One the run took down comes back in time played; a relay that is
// down for everybody comes back whether anybody plays or not.
func (e *Env) downAnswer(s *world.Server, left int64) Result {
	counted := " of play"
	if _, ok := about(e.events(), EventRelay, s); ok {
		counted = ""
	}
	return errorResult(fmt.Sprintf("Nothing answers at %s: %s is down, back in %s%s.", s.IP, s.Name, FormatGameDuration(left), counted))
}

// takingDown says why the services of the server the player is on are not
// theirs to stop, or nothing when they are.
func takingDown(c cmd) (Result, bool) {
	switch {
	case c.conn.State != StateConnected:
		return errorResult("The connection is still coming up."), false
	case c.conn.Target.Type().Public():
		return errorResult("A public service is not yours to take down."), false
	case !c.conn.Root:
		return errorResult("Not without root here. Open the password layer first."), false
	}
	return Result{}, true
}

// services lists what runs on the server the player is on.
func (e *Env) services(_ context.Context, c cmd) (Result, error) {
	if len(c.args) != 0 {
		return errorResult("Usage: services"), nil
	}
	if out, ok := takingDown(c); !ok {
		return out, nil
	}
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	view := live.ConnectionView(c.p.AccountID)
	if view == nil {
		return errorResult("You are not connected to anything."), nil
	}
	var rows [][]string
	for _, s := range view.Services {
		rows = append(rows, []string{s.Name, s.State})
	}
	out := Result{Lines: tableLines([]string{"SERVICE", "STATE"}, KindHead, rows)}
	return Result{Lines: append(out.Lines, Line{
		Text: "  `kill <service>` stops one; the server goes down with the last. A watchdog starts again what you stop while it runs.",
		Kind: KindDim,
	})}, nil
}

// kill sets the stopping of a service of the server the player is on to
// work.
func (e *Env) kill(_ context.Context, c cmd) (Result, error) {
	if len(c.args) != 1 {
		return errorResult("Usage: kill <service>"), nil
	}
	if out, ok := takingDown(c); !ok {
		return out, nil
	}
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	service := strings.ToLower(c.args[0])
	target := c.conn.Target
	started, err := live.StartKill(c.p.AccountID, c.run, service)
	switch {
	case errors.Is(err, ErrNoService):
		return errorResult(fmt.Sprintf("%s runs no %q. `services` lists what it runs.", target.Name, c.args[0])), nil
	case errors.Is(err, ErrServiceStopped):
		return errorResult(fmt.Sprintf("%s is stopped already.", service)), nil
	case errors.Is(err, ErrToolRunning):
		return errorResult(fmt.Sprintf("%s is being stopped already.", service)), nil
	case errors.Is(err, ErrTooManyTools):
		return errorResult(fmt.Sprintf("Only %d program(s) fit in this gateway's memory at once.", maxParallel(c.run.Gateway))), nil
	case errors.Is(err, ErrNoConnection):
		return errorResult("You are not connected to anything. Type `connect <ip>`."), nil
	case err != nil:
		return Result{}, err
	}
	// Stopping a service is an act against the server, and it starts the
	// trace like any other.
	live.ArmTrace(c.p.AccountID, c.run)
	running := 1
	if conn := live.Connection(c.p.AccountID); conn != nil {
		running = len(conn.tools)
	}
	return Result{Lines: []Line{{
		Text: fmt.Sprintf("Stopping %s on %s — about %s.", service, target.Name,
			roundSeconds(workTime(started.work, c.conn.cpuMHz, running))),
		Kind: KindOK,
	}}}, nil
}
