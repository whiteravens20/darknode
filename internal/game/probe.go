// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/whiteravens20/darknode/internal/world"
)

// Why AddressProbe is refused.
var (
	ErrProbeBusy = errors.New("AddressProbe is looking at another server")
	ErrProbeIdle = errors.New("AddressProbe is not looking at anything")
)

// probing is AddressProbe at work: looking at one server at a time, for
// ProbeTime each, the rest of a `probe all` waiting their turn. It belongs to
// the run it was started for, so that one outliving its run marks nothing.
type probing struct {
	runID   int64
	current *world.Server
	queue   []*world.Server
	elapsed time.Duration
	// reported is when the browser was last told how far it has got.
	reported time.Time
}

// view is what the browser is told of the probe.
func (p *probing) view() *ProbingView {
	return &ProbingView{
		IP: p.current.IP.String(), Name: p.current.Name,
		Progress: math.Round(math.Min(p.elapsed.Seconds()/ProbeTime.Seconds(), 1)*1000) / 1000,
		Queued:   len(p.queue),
	}
}

// ProbingView is AddressProbe at work, as the browser is told it.
type ProbingView struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
	// Progress is how far it has got with this server, from 0 to 1.
	Progress float64 `json:"progress"`
	// Queued is how many servers of a `probe all` wait after this one.
	Queued int `json:"queued"`
}

// ProbeDelta is AddressProbe at work, or null once it is not.
type ProbeDelta struct {
	Seq   uint64       `json:"seq"`
	Probe *ProbingView `json:"probe"`
}

// WithSeq returns a copy of the delta numbered seq.
func (d ProbeDelta) WithSeq(seq uint64) Delta { d.Seq = seq; return d }

// probedServer is a server AddressProbe finished looking at in a step.
type probedServer struct {
	account, runID int64
	server         *world.Server
}

// StartProbe sets AddressProbe to look at the servers given, one after
// another. It is refused while it looks at anything else, and deciding that
// and starting happen under one lock, so two at once cannot both start.
func (e *Engine) StartProbe(account, runID int64, servers []*world.Server) error {
	if len(servers) == 0 {
		return nil
	}
	e.mu.Lock()
	r := e.liveLocked(account)
	if r.probe != nil {
		e.mu.Unlock()
		return ErrProbeBusy
	}
	r.probe = &probing{runID: runID, current: servers[0], queue: servers[1:], reported: e.env.Now()}
	view := r.probe.view()
	e.mu.Unlock()
	e.out.Publish(account, DeltaProbe, ProbeDelta{Probe: view})
	return nil
}

// StopProbe stops AddressProbe and reports how many servers it left unlooked
// at, the one it was on included.
func (e *Engine) StopProbe(account int64) (int, error) {
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.probe == nil {
		e.mu.Unlock()
		return 0, ErrProbeIdle
	}
	left := 1 + len(r.probe.queue)
	r.probe = nil
	e.mu.Unlock()
	e.out.Publish(account, DeltaProbe, ProbeDelta{Probe: nil})
	return left, nil
}

// ProbingView returns AddressProbe at work for the account, or nil.
func (e *Engine) ProbingView(account int64) *ProbingView {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.live[account]
	if r == nil || r.probe == nil {
		return nil
	}
	return r.probe.view()
}

// advanceProbe gives AddressProbe dt of time and reports a server it finished
// with, if it did, and whether the browser is due to hear of it. The caller
// holds the engine's lock.
func (r *liveRun) advanceProbe(dt time.Duration, now time.Time) (*probedServer, bool) {
	p := r.probe
	if p == nil {
		return nil, false
	}
	p.elapsed += dt
	if p.elapsed < ProbeTime {
		if now.Sub(p.reported) >= liveReport {
			p.reported = now
			return nil, true
		}
		return nil, false
	}
	done := &probedServer{runID: p.runID, server: p.current}
	if len(p.queue) > 0 {
		p.current, p.queue, p.elapsed, p.reported = p.queue[0], p.queue[1:], 0, now
	} else {
		r.probe = nil
	}
	return done, true
}

// probeDone writes down what AddressProbe found and tells the player — unless
// the run it was started for is over, when it marks nothing and says nothing.
func (e *Engine) probeDone(ctx context.Context, p probedServer) {
	run, err := e.env.Store.ActiveRun(ctx, p.account)
	if err != nil || run == nil || run.ID != p.runID {
		if err != nil && ctx.Err() == nil {
			e.log.Error("read the run a probe belonged to", "account", p.account, "err", err)
		}
		return
	}
	if _, err := e.env.Store.MarkProbed(ctx, p.runID, p.server.ID); err != nil {
		if ctx.Err() == nil {
			e.log.Error("write down a probe", "run", p.runID, "server", p.server.ID, "err", err)
		}
		return
	}
	// What is going on there is told as to somebody who has probed it.
	for i := range run.Known {
		run.Known[i].Probed = run.Known[i].Probed || run.Known[i].Server == p.server.ID
	}
	going, err := e.env.marksAt(ctx, run, p.server)
	if err != nil && ctx.Err() == nil {
		e.log.Error("read what is going on at a probed server", "run", p.runID, "server", p.server.ID, "err", err)
	}
	for _, line := range append(probeLines(p.server), going...) {
		e.out.Publish(p.account, DeltaAlert, AlertDelta{Text: line.Text, Kind: line.Kind})
	}
	e.publishRun(ctx, p.account)
}

// probeLines are what a probe shows of a server.
func probeLines(s *world.Server) []Line {
	row := func(label, value string) Line { return Line{Text: fmt.Sprintf("  %-10s %s", label, value)} }
	return []Line{
		{Text: fmt.Sprintf("PROBE %s", s.IP), Kind: KindHead},
		row("Name", s.Name),
		row("Owner", s.Org.Name),
		row("Type", string(s.Type())),
		row("Security", fmt.Sprint(s.Security)),
		row("Layers", probeView(s).layersText()),
	}
}
