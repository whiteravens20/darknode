// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// World events. Every half a day or so of the game's clock something happens
// in the world that is the same for every player, and changes the rules while
// it lasts: an organisation updates its security or loses its monitoring, a
// relay goes down, somebody pays for root on a server, two factions go to
// war, or the government pays for tips about the agents it is hostile to.
//
// Nothing of it is stored. What happens, when, and what it is about are drawn
// from dice of the instance's own, so that every player sees the same and a
// restart changes nothing. A trace or a program already running when an event
// begins or ends goes on as it started.

// The kinds of world event.
const (
	// EventUpdate is an organisation updating its security: traces run and
	// programs work on its servers as if they were one level stronger.
	EventUpdate = "SECURITY_UPDATE"
	// EventMonitoring is an organisation's monitoring failing: its monitors
	// watch nothing.
	EventMonitoring = "MONITORING_DOWN"
	// EventRelay is an operator's relay going down: it answers nothing.
	EventRelay = "RELAY_DOWN"
	// EventBounty is somebody paying for root on a server.
	EventBounty = "BOUNTY"
	// EventWar is two factions at war: what a contract does to an agent's
	// standing with either counts twice.
	EventWar = "FACTION_WAR"
	// EventManhunt is the government paying for tips: a trace on an agent it
	// is hostile to runs faster.
	EventManhunt = "MANHUNT"
)

// eventKinds are the kinds of event. Each has its turn before any comes round
// again.
var eventKinds = []string{EventUpdate, EventMonitoring, EventRelay, EventBounty, EventWar, EventManhunt}

// Event is one thing that happens in the world for a while.
type Event struct {
	// ID is the event's number, counted from the instance's first start.
	ID   int64
	Kind string
	// Start and End are on the game's clock.
	Start, End time.Time
	// Org is the organisation updating its security, or without its
	// monitoring.
	Org *world.Org
	// Server is the relay that is down, or the server somebody pays for root
	// on, and Reward what they pay.
	Server *world.Server
	Reward int64
	// Between are the factions at war.
	Between [2]world.Faction
}

// Schedule is what happens in the world, and when.
type Schedule struct {
	// seed sets the instance's dice apart from every other instance's.
	seed  uint64
	epoch time.Time
	// What an event of a kind may be about, in the catalogue's order.
	updates, monitored []*world.Org
	relays             []*world.Server
	// bounties are the servers somebody may pay for root on, by the band of
	// the contracts that would be on them.
	bounties []bountyBand
}

// bountyBand is a band of contracts, and its servers a bounty may be on.
type bountyBand struct {
	difficulty
	servers []*world.Server
}

// The streams of numbers the events are drawn from, apart from each other: an
// event's own, and the order the kinds take their turns in.
const (
	eventDice = 0x6576656e_00000000
	turnDice  = 0x7475726e_00000000
)

// NewSchedule works out what the events of an instance may be about. Work
// that no contract asks for — on a public service, somebody's home computer,
// or the archive of a criminal database — is nobody's to pay for either.
func NewSchedule(w *world.World, c Clock) *Schedule {
	s := &Schedule{seed: uint64(c.Launched.UnixMicro()), epoch: c.Epoch}
	for _, org := range w.Orgs {
		if org.Type == world.TypeISP {
			s.relays = append(s.relays, org.Servers...)
			continue
		}
		if slices.ContainsFunc(org.Servers, forHire) {
			s.updates = append(s.updates, org)
		}
		if slices.ContainsFunc(org.Servers, func(srv *world.Server) bool { return forHire(srv) && srv.Monitor }) {
			s.monitored = append(s.monitored, org)
		}
	}
	// From the second band up: what the first pays is no news.
	for _, d := range difficulties[1:] {
		band := bountyBand{difficulty: d}
		for _, srv := range w.Servers {
			if forHire(srv) && srv.Type() != world.TypeISP && srv.Security >= d.minSecurity && srv.Security <= d.maxSecurity {
				band.servers = append(band.servers, srv)
			}
		}
		if len(band.servers) > 0 {
			s.bounties = append(s.bounties, band)
		}
	}
	return s
}

// place is the number of the event whose half day a moment falls in.
func (s *Schedule) place(t time.Time) int64 {
	return (t.Unix() - s.epoch.Unix()) / int64(EventEvery/time.Second)
}

// reach is how many events before a moment's own may still be going on.
func reach() int64 {
	longest := time.Duration(0)
	for _, lasts := range eventLasts {
		longest = max(longest, lasts)
	}
	return int64((longest+EventSpread)/EventEvery) + 1
}

// At is what is going on at a moment of the game's clock, the oldest first. A
// world without a schedule is quiet.
func (s *Schedule) At(t time.Time) []Event {
	if s == nil {
		return nil
	}
	var out []Event
	for n := s.place(t) - reach(); n <= s.place(t); n++ {
		if ev, ok := s.event(n); ok && !t.Before(ev.Start) && t.Before(ev.End) {
			out = append(out, ev)
		}
	}
	return out
}

// Over is what ended after one moment and by another, the oldest first.
func (s *Schedule) Over(after, by time.Time) []Event {
	if s == nil {
		return nil
	}
	var out []Event
	for n := s.place(after) - reach(); n <= s.place(by); n++ {
		if ev, ok := s.event(n); ok && ev.End.After(after) && !ev.End.After(by) {
			out = append(out, ev)
		}
	}
	slices.SortStableFunc(out, func(a, b Event) int { return a.End.Compare(b.End) })
	return out
}

// event is the nth event of the instance, or false where there is none: in
// the first half day, which is quiet, and where the world has nothing an
// event of its kind could be about.
func (s *Schedule) event(n int64) (Event, bool) {
	if n < 1 {
		return Event{}, false
	}
	dice := rand.New(rand.NewPCG(s.seed, eventDice+uint64(n)))
	ev := Event{ID: n, Kind: s.kind(n)}
	begins := s.epoch.Unix() + n*int64(EventEvery/time.Second) + 60*dice.Int64N(int64(EventSpread/time.Minute))
	ev.Start = time.Unix(begins, 0).UTC()
	ev.End = ev.Start.Add(eventLasts[ev.Kind])
	switch ev.Kind {
	case EventUpdate:
		if len(s.updates) == 0 {
			return Event{}, false
		}
		ev.Org = s.updates[dice.IntN(len(s.updates))]
	case EventMonitoring:
		if len(s.monitored) == 0 {
			return Event{}, false
		}
		ev.Org = s.monitored[dice.IntN(len(s.monitored))]
	case EventRelay:
		if len(s.relays) == 0 {
			return Event{}, false
		}
		ev.Server = s.relays[dice.IntN(len(s.relays))]
	case EventBounty:
		if len(s.bounties) == 0 {
			return Event{}, false
		}
		// A band first, and then a server of it, so that the servers there
		// are many of do not take every turn. It pays what a contract of the
		// band pays, in whole hundreds.
		band := s.bounties[dice.IntN(len(s.bounties))]
		ev.Server = band.servers[dice.IntN(len(band.servers))]
		ev.Reward = band.minReward + 100*dice.Int64N((band.maxReward-band.minReward)/100+1)
	case EventWar:
		one := dice.IntN(len(factionOrder))
		other := dice.IntN(len(factionOrder) - 1)
		if other >= one {
			other++
		}
		ev.Between = [2]world.Faction{factionOrder[min(one, other)], factionOrder[max(one, other)]}
	}
	return ev, true
}

// kind is the kind of the nth event. The kinds take turns, in an order drawn
// anew for each round of them, and none comes twice in a row.
func (s *Schedule) kind(n int64) string {
	round, turn := (n-1)/int64(len(eventKinds)), (n-1)%int64(len(eventKinds))
	order := s.round(round)
	if round > 0 && order[0] == s.round(round - 1)[len(eventKinds)-1] {
		order[0], order[1] = order[1], order[0]
	}
	return order[turn]
}

// round is the order the dice give a round of the kinds.
func (s *Schedule) round(n int64) []string {
	order := slices.Clone(eventKinds)
	dice := rand.New(rand.NewPCG(s.seed, turnDice+uint64(n)))
	dice.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	return order
}

// events is what is going on in the world now, the oldest first.
func (e *Env) events() []Event {
	if e.Schedule == nil {
		return nil
	}
	return e.Schedule.At(e.Clock.Now(e.Now()))
}

// about is the event of a kind that is about a server now: its organisation's
// update or failed monitoring, its own outage, or a bounty on it.
func about(events []Event, kind string, s *world.Server) (Event, bool) {
	for _, ev := range events {
		if ev.Kind == kind && (ev.Server == s || (ev.Org != nil && ev.Org == s.Org)) {
			return ev, true
		}
	}
	return Event{}, false
}

// stance is how a server stands now, as far as the pace of what goes on there
// is concerned: its security with what an update adds, and whether a monitor
// watches it. The programs' reach, and what a catch there comes to, go by the
// security the catalogue gives it.
type stance struct {
	security int
	watched  bool
}

func stanceOf(events []Event, s *world.Server) stance {
	st := stance{security: s.Security, watched: s.Monitor}
	if _, ok := about(events, EventUpdate, s); ok {
		st.security++
	}
	if _, ok := about(events, EventMonitoring, s); ok {
		st.watched = false
	}
	return st
}

// workOn is the processor time a piece of work on a server needs now, from
// what it needs at the server's own security: while its organisation updates
// that, as much more as one level more adds to breaking a password there.
func workOn(events []Event, s *world.Server, work float64) float64 {
	return work * float64(stanceOf(events, s).security) / float64(s.Security)
}

// tracePace is how much faster than its own rate a trace on the run goes on a
// server now: by how the government sees them on the state's own servers, by
// the tips it pays for anywhere else, and by the guard an organisation keeps
// against somebody whose break-in it noticed.
func tracePace(events []Event, run *store.Run, s *world.Server) float64 {
	pace := statePace(run, s)
	if hunted(events, run) && !s.Type().State() {
		pace *= HuntedPace
	}
	if guardLeft(run, s.Org) > 0 {
		pace *= GuardPace
	}
	return pace
}

// hunted reports whether the government is paying for tips about the run now.
func hunted(events []Event, run *store.Run) bool {
	return relationOf(viewOf(run, world.FactionGovernment)) == hostile &&
		slices.ContainsFunc(events, func(ev Event) bool { return ev.Kind == EventManhunt })
}

// atWar reports whether a faction is at war now.
func atWar(events []Event, f world.Faction) bool {
	return slices.ContainsFunc(events, func(ev Event) bool {
		return ev.Kind == EventWar && slices.Contains(ev.Between[:], f)
	})
}

// left is how long an event goes on yet, in seconds of play for somebody who
// stays online, at a moment of the game's clock.
func (ev Event) left(now time.Time) int64 {
	return int64((ev.End.Sub(now) + (WorldScale-1)*time.Second) / (WorldScale * time.Second))
}

// title names the kind of event it is.
func (ev Event) title() string {
	switch ev.Kind {
	case EventUpdate:
		return "Security update"
	case EventMonitoring:
		return "Monitoring down"
	case EventRelay:
		return "Relay down"
	case EventBounty:
		return "Bounty"
	case EventWar:
		return "Faction war"
	case EventManhunt:
		return "Manhunt"
	}
	return ev.Kind
}

// text says what is going on, and what it changes.
func (ev Event) text() string {
	switch ev.Kind {
	case EventUpdate:
		return fmt.Sprintf("%s is updating its security: traces there run, and programs there work, as if its servers were one level stronger.", ev.Org.Name)
	case EventMonitoring:
		return fmt.Sprintf("The monitoring at %s is down: a trace there runs as slowly as with the monitor masked.", ev.Org.Name)
	case EventRelay:
		return fmt.Sprintf("%s is down: no route goes through it, and nothing answers there.", ev.Server.Name)
	case EventBounty:
		return fmt.Sprintf("%s for root on %s, at %s: paid to every agent who is root there while the offer stands, once.",
			dollars(ev.Reward), ev.Server.Name, ev.Server.IP)
	case EventWar:
		return fmt.Sprintf("%s and %s are at war: what a contract does to your standing with either counts twice.",
			factionNames[ev.Between[0]], factionNames[ev.Between[1]])
	case EventManhunt:
		return fmt.Sprintf("The government pays for tips about the agents it is hostile to: a trace on one of them runs %.0f%% faster, on any server.",
			(HuntedPace-1)*100)
	}
	return ev.Kind
}

// after says that it is over.
func (ev Event) after() string {
	switch ev.Kind {
	case EventUpdate:
		return fmt.Sprintf("%s has finished updating its security.", ev.Org.Name)
	case EventMonitoring:
		return fmt.Sprintf("The monitoring at %s is back.", ev.Org.Name)
	case EventRelay:
		return fmt.Sprintf("%s is back up.", ev.Server.Name)
	case EventBounty:
		return fmt.Sprintf("The offer of %s for root on %s has closed.", dollars(ev.Reward), ev.Server.Name)
	case EventWar:
		return fmt.Sprintf("%s and %s have made peace.", factionNames[ev.Between[0]], factionNames[ev.Between[1]])
	case EventManhunt:
		return "The government has stopped paying for tips."
	}
	return ev.Kind
}
