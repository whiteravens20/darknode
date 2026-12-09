// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"net/netip"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Tracing a hacker. A contract to trace one names a server and the moment
// somebody broke into it. Its log says where the visitor came from; the log
// of that server, where they came from before; and so on, back to an
// address no server answers on: their own line. The way they came is drawn
// with the contract, and its lines are written into the logs of the servers
// on it — for this run alone, among other visitors' lines. The time is what
// tells the visitor's line apart: theirs is the one just before they reached
// the next server. The contract is handed in with that last address, and a
// wrong one loses it.

// traceHops is how many servers a traced visitor came through, by band.
var traceHops = map[string]int{"EASY": 1, "MEDIUM": 2, "HARD": 3, "INSANE": 4}

// traceRelay is the most a visitor's line on a server on their way stands
// before their line on the next one, in seconds; traceNoise, the least that
// any other visitor's line stands from the moment, so that no minute the log
// shows is shared.
const (
	traceRelay = 40
	traceNoise = 35 * time.Minute
)

// forHire reports whether a contract may name a server — as the one a
// visitor broke into or came through, or the one to take down: not a public
// service, nor the practice machine, nor anybody's home computer, nor a
// server keeping the backup of somebody's criminal records, which is
// visited for that work alone.
func forHire(s *world.Server) bool {
	t := s.Type()
	return !t.Public() && t != world.TypeDarkNodeTest && t != world.TypeLANHost && s.BacksUp == nil
}

// homeLine draws an address no server answers on: somebody's line at home.
func (e *Env) homeLine(dice *rand.Rand) netip.Addr {
	ranges := [][3]byte{{198, 51, 100}, {203, 0, 113}, {192, 0, 2}}
	for {
		r := ranges[dice.IntN(len(ranges))]
		ip := netip.AddrFrom4([4]byte{r[0], r[1], r[2], byte(20 + dice.IntN(231))})
		if _, taken := e.World.ServerByIP(ip); !taken {
			return ip
		}
	}
}

// traceLines are the lines left in a server's log by the visitors the run's
// contracts to trace one name, and by the other visitors of the servers on
// their way. Each contract's lines are drawn from the contract alone, the same
// every time; a line never takes a second already written on the server, by
// the catalogue or by an earlier contract, so that it keeps its place for the
// LogEditor.
func (e *Env) traceLines(run *store.Run, missions []store.Mission, s *world.Server) []world.LogLine {
	taken := map[int64]bool{}
	for _, l := range s.Log {
		taken[l.When.Unix()] = true
	}
	var out []world.LogLine
	for _, m := range missions {
		if m.Kind != MissionTraceHack || m.Moment == nil {
			continue
		}
		for _, l := range e.traceOf(run, m) {
			if l.server != s.ID {
				continue
			}
			for taken[l.When.Unix()] {
				l.When = l.When.Add(time.Second)
			}
			taken[l.When.Unix()] = true
			out = append(out, l.LogLine)
		}
	}
	return out
}

// tracedLine is a line of a traced visitor's way, or of another visitor of a
// server on it, with the server whose log holds it.
type tracedLine struct {
	world.LogLine
	server string
}

// traceOf is every line a contract to trace a visitor puts in the logs: what
// the visitor did on the target at the moment, a line on each server on their
// way, each just before the one on the next, and other visitors' lines on
// those servers, well away from the moment — and never after the contract
// came, which is as late as anything in these logs can be.
func (e *Env) traceOf(run *store.Run, m store.Mission) []tracedLine {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d\x00%s\x00%d", run.ID, m.Target, m.Moment.Unix())
	dice := rand.New(rand.NewPCG(uint64(run.ID), h.Sum64()))
	origin, ok := addr(m.Value)
	if !ok {
		return nil
	}
	// Where each server on the way says the visitor came from.
	from := make([]netip.Addr, len(m.Route)+1)
	for i := range m.Route {
		s, ok := e.World.ServerByID(m.Route[i])
		if !ok {
			return nil
		}
		from[i] = s.IP
	}
	from[len(m.Route)] = origin

	t0 := m.Moment.Truncate(time.Second)
	later := e.Clock.Now(m.CreatedAt).Sub(t0) - time.Minute
	out := []tracedLine{
		{server: m.Target, LogLine: world.LogLine{When: t0, Action: ActionConnect, From: from[0]}},
		{server: m.Target, LogLine: world.LogLine{When: t0.Add(time.Duration(60+dice.IntN(120)) * time.Second), Action: ActionRoot, From: from[0]}},
		{server: m.Target, LogLine: world.LogLine{When: t0.Add(time.Duration(240+dice.IntN(240)) * time.Second), Action: ActionCopy, From: from[0]}},
	}
	t := t0
	for i, id := range m.Route {
		t = t.Add(-time.Duration(5+dice.IntN(traceRelay-4)) * time.Second)
		out = append(out, tracedLine{server: id, LogLine: world.LogLine{When: t, Action: ActionRelay, From: from[i+1]}})
		// Other people came through the same server, before the visitor and
		// after, up to a day and a half away.
		for range 2 + dice.IntN(2) {
			spread := time.Duration(dice.IntN(int((36*time.Hour-traceNoise)/time.Second))) * time.Second
			off := -(traceNoise + spread)
			if dice.IntN(2) == 0 && later > traceNoise {
				off = traceNoise + spread%(later-traceNoise)
			}
			action := []string{ActionConnect, ActionRead, ActionRelay}[dice.IntN(3)]
			out = append(out, tracedLine{server: id, LogLine: world.LogLine{When: t0.Add(off), Action: action, From: e.homeLine(dice)}})
		}
	}
	return out
}

// noteAddresses notes the addresses of the servers a log's lines come from
// that the run does not know yet, as a staff list notes a home computer, and
// says so.
func (e *Env) noteAddresses(ctx context.Context, run *store.Run, lines []LogLineView) ([]Line, error) {
	var noted []Line
	seen := map[string]bool{}
	for _, l := range lines {
		ip, ok := addr(l.From)
		if !ok {
			continue
		}
		s, ok := e.World.ServerByIP(ip)
		if !ok || run.Knows(s.ID) || seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		if err := e.Store.LearnServer(ctx, run.ID, s.ID); err != nil {
			return nil, err
		}
		noted = append(noted, Line{Text: fmt.Sprintf("You note the address of %s: %s, from its log.", s.Name, s.IP), Kind: KindOK})
	}
	return noted, nil
}

// noteFromLog notes the servers a log's lines came from, once root on the
// server has made the log the player's to read, and tells them.
func (e *Engine) noteFromLog(ctx context.Context, account int64, server string) {
	run := e.runOf(ctx, account)
	s, ok := e.env.World.ServerByID(server)
	if run == nil || !ok {
		return
	}
	lines, err := e.env.logOn(ctx, run, s)
	if err == nil {
		var noted []Line
		if noted, err = e.env.noteAddresses(ctx, run, lines); err == nil {
			for _, l := range noted {
				e.out.Publish(account, DeltaAlert, AlertDelta{Text: l.Text, Kind: l.Kind})
			}
		}
	}
	if err != nil && ctx.Err() == nil {
		e.log.Error("note the servers a log names", "account", account, "server", server, "err", err)
	}
}
