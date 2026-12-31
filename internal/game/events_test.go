// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// worldEpoch is where the game's clock starts in these tests.
var worldEpoch = time.Date(2049, 1, 1, 0, 0, 0, 0, time.UTC)

// launch is the clock of an instance first started some minutes after noon.
func launch(minutes int) Clock {
	return Clock{Epoch: worldEpoch, Launched: time.Date(2026, 12, 31, 12, minutes, 0, 0, time.UTC)}
}

// eventSetup is an agent online in a world where things happen, and its loop.
func eventSetup(t *testing.T, names ...string) (*Env, *Engine, *time.Time, []Player, *recorder) {
	t.Helper()
	if len(names) == 0 {
		names = []string{"agent"}
	}
	env, now, accounts := engineEnvIn(t, factionWorld(t), names...)
	env.Schedule = NewSchedule(env.World, env.Clock)
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	var players []Player
	for i, account := range accounts {
		e.Join(account)
		players = append(players, Player{AccountID: account, Username: names[i]})
	}
	return env, e, now, players, out
}

// setWorld moves the real clock to where the game's clock reads at.
func setWorld(env *Env, now *time.Time, at time.Time) {
	*now = env.Clock.Launched.Add(at.Sub(env.Clock.Epoch) / WorldScale)
}

// subject is what an event is about: the id of its organisation or server.
func subject(ev Event) string {
	switch {
	case ev.Org != nil:
		return ev.Org.ID
	case ev.Server != nil:
		return ev.Server.ID
	}
	return ""
}

// during moves the clock on to a moment when an event of a kind is the only
// thing going on, about the organisation or the server named, with an hour of
// it yet to go. An empty kind is a quiet moment.
func during(t *testing.T, env *Env, now *time.Time, kind, about string) Event {
	t.Helper()
	from := env.Clock.Now(*now)
	for h := 1; h < 200_000; h++ {
		at := from.Truncate(time.Hour).Add(time.Duration(h) * time.Hour)
		events := env.Schedule.At(at)
		later := env.Schedule.At(at.Add(time.Hour))
		switch {
		case kind == "" && len(events) == 0 && len(later) == 0:
			setWorld(env, now, at)
			return Event{}
		case kind != "" && len(events) == 1 && len(later) == 1 && events[0].ID == later[0].ID &&
			events[0].Kind == kind && (about == "" || subject(events[0]) == about):
			setWorld(env, now, at)
			return events[0]
		}
	}
	t.Fatalf("no %s about %q ever goes on alone", kind, about)
	return Event{}
}

// TestEventsTakeTurnsOnTheClock pins when things happen: nothing in the first
// half day, then one thing for every half day, beginning within its first six
// hours; each kind once in every round of them and none twice in a row, each
// for as long as its kind goes on.
func TestEventsTakeTurnsOnTheClock(t *testing.T) {
	w := factionWorld(t)
	want := map[string]time.Duration{
		EventUpdate: 12 * time.Hour, EventMonitoring: 12 * time.Hour, EventRelay: 8 * time.Hour,
		EventBounty: 24 * time.Hour, EventWar: 24 * time.Hour, EventManhunt: 12 * time.Hour,
	}
	for minutes := range 5 {
		s := NewSchedule(w, launch(minutes))
		for n := int64(-3); n < 1; n++ {
			if ev, ok := s.event(n); ok {
				t.Errorf("event %d is a %s: the first half day is quiet", n, ev.Kind)
			}
		}
		seen := map[string]int{}
		var before Event
		for n := int64(1); n <= 1200; n++ {
			ev, ok := s.event(n)
			if !ok {
				t.Fatalf("there is no event %d", n)
			}
			half := worldEpoch.Add(time.Duration(n) * 12 * time.Hour)
			if ev.ID != n || ev.Start.Before(half) || !ev.Start.Before(half.Add(6*time.Hour)) {
				t.Fatalf("event %d is numbered %d and begins at %v, in the half day from %v", n, ev.ID, ev.Start, half)
			}
			if got := ev.End.Sub(ev.Start); got != want[ev.Kind] {
				t.Fatalf("a %s goes on for %v, want %v", ev.Kind, got, want[ev.Kind])
			}
			if ev.Kind == before.Kind {
				t.Fatalf("events %d and %d are both a %s", n-1, n, ev.Kind)
			}
			before = ev
			seen[ev.Kind]++
			if n%6 == 0 {
				for kind := range want {
					if seen[kind] != int(n/6) {
						t.Fatalf("after %d events there were %d of %s", n, seen[kind], kind)
					}
				}
			}
		}
	}
}

// TestWhatIsGoingOnIsEverythingBegunAndNotOver: what the world says is going
// on at any moment is every event that has begun and has not ended, from the
// very moment it begins until the very moment it ends, and no other. Never
// more than three things go on at once, and mostly one or two.
func TestWhatIsGoingOnIsEverythingBegunAndNotOver(t *testing.T) {
	s := NewSchedule(factionWorld(t), launch(0))
	var all []Event
	for n := int64(1); n <= 400; n++ {
		ev, _ := s.event(n)
		all = append(all, ev)
		for _, c := range []struct {
			at time.Time
			on bool
		}{{ev.Start.Add(-1), false}, {ev.Start, true}, {ev.End.Add(-1), true}, {ev.End, false}} {
			if got := slices.ContainsFunc(s.At(c.at), func(o Event) bool { return o.ID == n }); got != c.on {
				t.Fatalf("event %d, from %v to %v, is on at %v: %v", n, ev.Start, ev.End, c.at, got)
			}
		}
	}
	total, most := 0, 0
	for h := range 12 * 390 {
		at := worldEpoch.Add(time.Duration(h) * time.Hour)
		var want []Event
		for _, ev := range all {
			if !at.Before(ev.Start) && at.Before(ev.End) {
				want = append(want, ev)
			}
		}
		if got := s.At(at); !reflect.DeepEqual(got, want) {
			t.Fatalf("at %v the world says %v is going on, want %v", at, got, want)
		}
		total, most = total+len(want), max(most, len(want))
	}
	if most != 3 {
		t.Errorf("at most %d things go on at once, want 3", most)
	}
	if mean := float64(total) / (12 * 390); mean < 1.2 || mean > 1.4 {
		t.Errorf("%.2f things go on at once on average", mean)
	}
	if got := s.At(worldEpoch.Add(-time.Hour)); len(got) != 0 {
		t.Errorf("before the world began %v was going on", got)
	}
}

// TestWhatIsOverIsWhatEndedInBetween: the news of what is over is what ended
// after one moment and by another, in the order it ended.
func TestWhatIsOverIsWhatEndedInBetween(t *testing.T) {
	s := NewSchedule(factionWorld(t), launch(0))
	after, by := worldEpoch.Add(100*24*time.Hour), worldEpoch.Add(103*24*time.Hour)
	var want []Event
	for n := int64(1); n <= 400; n++ {
		if ev, _ := s.event(n); ev.End.After(after) && !ev.End.After(by) {
			want = append(want, ev)
		}
	}
	slices.SortStableFunc(want, func(a, b Event) int { return a.End.Compare(b.End) })
	got := s.Over(after, by)
	if len(want) < 4 || !reflect.DeepEqual(got, want) {
		t.Fatalf("over between the two: %v, want %v", got, want)
	}
	// The very end counts for the later moment and not for the earlier.
	first := want[0]
	if got := s.Over(first.End, by); slices.ContainsFunc(got, func(ev Event) bool { return ev.ID == first.ID }) {
		t.Error("an event that ended at the earlier moment is over after it")
	}
	if got := s.Over(after, first.End); len(got) != 1 || got[0].ID != first.ID {
		t.Errorf("an event that ended at the later moment is not over by it: %v", got)
	}
}

// TestEveryPlayerMeetsTheSameEvents: the events are worked out from when the
// instance was first started and the catalogue, so working them out again
// gives the same, and another instance has its own.
func TestEveryPlayerMeetsTheSameEvents(t *testing.T) {
	w := factionWorld(t)
	one, again, other := NewSchedule(w, launch(0)), NewSchedule(w, launch(0)), NewSchedule(w, launch(1))
	same := 0
	for n := int64(1); n <= 300; n++ {
		a, _ := one.event(n)
		b, _ := again.event(n)
		c, _ := other.event(n)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("event %d is %v, and worked out again %v", n, a, b)
		}
		if a.Kind == c.Kind && a.Start.Equal(c.Start) && subject(a) == subject(c) {
			same++
		}
	}
	if same > 10 {
		t.Errorf("two instances share %d of 300 events", same)
	}
}

// TestWhatEventsMayBeAbout, in the world that ships and in the test's: an
// update is at an organisation contracts are made against, never at a relay's
// operator or somebody's home; monitoring fails where there is some; it is a
// relay that goes down; a bounty is on a server of the second band or above,
// pays what a contract there does, in whole hundreds, and never on a public
// service, a relay, a home computer or the archive of a criminal database;
// and it is two different factions that go to war. Everything any of them may
// be about has its turn.
func TestWhatEventsMayBeAbout(t *testing.T) {
	shipped, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	for name, w := range map[string]*world.World{"the shipped world": shipped, "the test world": factionWorld(t)} {
		s := NewSchedule(w, launch(0))
		turns := map[string]map[string]int{}
		bands := map[string]int{}
		for n := int64(1); n <= 6000; n++ {
			ev, ok := s.event(n)
			if !ok {
				t.Fatalf("%s: there is no event %d", name, n)
			}
			if turns[ev.Kind] == nil {
				turns[ev.Kind] = map[string]int{}
			}
			about := subject(ev)
			switch ev.Kind {
			case EventUpdate, EventMonitoring:
				if ev.Org == nil || ev.Org.Type == world.TypeISP || ev.Org.Type.Public() || ev.Org.Type == world.TypeLANHost || ev.Org.Type == world.TypeDarkNodeTest {
					t.Fatalf("%s: a %s about %v", name, ev.Kind, ev.Org)
				}
				if ev.Kind == EventMonitoring && !slices.ContainsFunc(ev.Org.Servers, func(s *world.Server) bool { return s.Monitor }) {
					t.Fatalf("%s: monitoring fails at %s, which has none", name, ev.Org.Name)
				}
			case EventRelay:
				if ev.Server.Type() != world.TypeISP {
					t.Fatalf("%s: the relay that goes down is %s", name, ev.Server.Name)
				}
			case EventBounty:
				srv := ev.Server
				i := slices.IndexFunc(difficulties, func(d difficulty) bool {
					return srv.Security >= d.minSecurity && srv.Security <= d.maxSecurity
				})
				if i < 1 || !forHire(srv) || srv.Type() == world.TypeISP {
					t.Fatalf("%s: a bounty on %s, of security %d", name, srv.Name, srv.Security)
				}
				if d := difficulties[i]; ev.Reward < d.minReward || ev.Reward > d.maxReward || ev.Reward%100 != 0 {
					t.Fatalf("%s: a bounty of %d on %s, where a contract pays from %d to %d", name, ev.Reward, srv.Name, d.minReward, d.maxReward)
				}
				bands[difficulties[i].name]++
			case EventWar:
				if ev.Between[0] == ev.Between[1] || !slices.Contains(factionOrder, ev.Between[0]) || !slices.Contains(factionOrder, ev.Between[1]) ||
					slices.Index(factionOrder, ev.Between[0]) > slices.Index(factionOrder, ev.Between[1]) {
					t.Fatalf("%s: a war between %q and %q", name, ev.Between[0], ev.Between[1])
				}
				about = string(ev.Between[0]) + "/" + string(ev.Between[1])
			}
			turns[ev.Kind][about]++
		}
		if len(turns[EventWar]) != 6 {
			t.Errorf("%s: wars between %v, want each of the six pairs", name, turns[EventWar])
		}
		for _, srv := range w.Servers {
			relay := srv.Type() == world.TypeISP
			if relay != (turns[EventRelay][srv.ID] > 0) {
				t.Errorf("%s: %s went down %d times", name, srv.Name, turns[EventRelay][srv.ID])
			}
			wanted := forHire(srv) && !relay && srv.Security >= 3
			if wanted != (turns[EventBounty][srv.ID] > 0) {
				t.Errorf("%s: %d bounties on %s, of security %d", name, turns[EventBounty][srv.ID], srv.Name, srv.Security)
			}
		}
		// The bands take their turns alike, however many servers each has.
		for band, n := range bands {
			if share := float64(n) / 1000 * float64(len(bands)); share < 0.8 || share > 1.2 {
				t.Errorf("%s: %d of 1000 bounties are %s, one of %d bands", name, n, band, len(bands))
			}
		}
	}
}

// TestAWorldWithNothingForAnEventIsQuiet: where the catalogue has nothing an
// event of a kind could be about, nothing happens in its turn; a game without
// a schedule is quiet altogether.
func TestAWorldWithNothingForAnEventIsQuiet(t *testing.T) {
	s := NewSchedule(&world.World{}, launch(0))
	for n := int64(1); n <= 60; n++ {
		if ev, ok := s.event(n); ok && ev.Kind != EventWar && ev.Kind != EventManhunt {
			t.Errorf("an empty world has a %s", ev.Kind)
		}
	}
	env := &Env{World: &world.World{}}
	if got := env.events(); got != nil {
		t.Errorf("a game without a schedule has %v going on", got)
	}
	var none *Schedule
	if none.At(worldEpoch) != nil || none.Over(worldEpoch, worldEpoch.AddDate(1, 0, 0)) != nil {
		t.Error("no schedule has events")
	}
}

// TestAGameIsMadeWithItsEvents: the game the server plays has its events from
// the start, the ones of its own launch.
func TestAGameIsMadeWithItsEvents(t *testing.T) {
	w := factionWorld(t)
	clock := launch(0)
	env := NewEnv(nil, w, clock.Launched, time.Now)
	if env.Clock.Launched != clock.Launched || env.Clock.Epoch != w.Epoch {
		t.Fatalf("the game's clock is %+v", env.Clock)
	}
	want, _ := NewSchedule(w, env.Clock).event(5)
	if got, ok := env.Schedule.event(5); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("the game's fifth event is %v, want %v", got, want)
	}
}

// stateOf is the run as the panels show it.
func stateOf(t *testing.T, env *Env, p Player) *RunView {
	t.Helper()
	v, err := env.RunState(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// armed connects the player to a server, arms its trace and returns it, and
// leaves again.
func armed(t *testing.T, env *Env, e *Engine, now *time.Time, p Player, id string) trace {
	t.Helper()
	ctx := context.Background()
	s, ok := env.World.ServerByID(id)
	if !ok {
		t.Fatalf("no server %q", id)
	}
	run := mustRun(t, env, p.AccountID)
	if !run.Knows(id) {
		if err := env.Store.LearnServer(ctx, run.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	connectTo(t, env, e, now, p, s.IP.String())
	e.ArmTrace(p.AccountID, mustRun(t, env, p.AccountID))
	tr, _ := e.Trace(p.AccountID)
	if tr == nil {
		t.Fatalf("no trace armed on %s", id)
	}
	if _, err := e.Disconnect(p.AccountID); err != nil {
		t.Fatal(err)
	}
	return *tr
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// TestASecurityUpdateSetsThePace: while an organisation updates its security,
// a trace on its servers runs and a program there works as if they were one
// level stronger, and stopping a service takes as much longer. Which versions
// reach them stays as it is, and so do other organisations; when it is over,
// everything is as it was.
func TestASecurityUpdateSetsThePace(t *testing.T) {
	env, e, now, players, _ := eventSetup(t)
	p := players[0]
	ctx := context.Background()
	fort, _ := env.World.ServerByID("fort-main") // security 2, with a monitor
	annex, _ := env.World.ServerByID("fort-annex")
	bank, _ := env.World.ServerByID("home-bank")

	during(t, env, now, "", "")
	calm := map[string]trace{}
	for _, id := range []string{"fort-main", "fort-annex", "home-bank"} {
		calm[id] = armed(t, env, e, now, p, id)
	}
	if want := 2 / SecDiv * MonitorRate; !near(calm["fort-main"].rate, want) {
		t.Fatalf("on a quiet day the trace runs at %v, want %v", calm["fort-main"].rate, want)
	}

	during(t, env, now, EventUpdate, "fort")
	if got, want := armed(t, env, e, now, p, "fort-main").rate, 3/SecDiv*MonitorRate; !near(got, want) {
		t.Errorf("during the update a trace on %s runs at %v, want %v", fort.Name, got, want)
	}
	if got, want := armed(t, env, e, now, p, "fort-annex").rate, 4/SecDiv; !near(got, want) {
		t.Errorf("during the update a trace on %s runs at %v, want %v", annex.Name, got, want)
	}
	if got := armed(t, env, e, now, p, "home-bank").rate; !near(got, calm["home-bank"].rate) {
		t.Errorf("the update of another organisation moved the trace on %s to %v", bank.Name, got)
	}
	// Whoever watches the annex is no more anybody than before: that goes by
	// the security it has.
	if armed(t, env, e, now, p, "fort-annex").admin {
		t.Error("the update brought an administrator to the annex")
	}

	connectTo(t, env, e, now, p, fort.IP.String())
	out := say(t, env, p, ctx, "run proxy_bypass")
	if want := "about 6.0 s"; !strings.Contains(out, want) {
		t.Errorf("a program on security 2 during the update takes:\n%s\nwant %s", out, want)
	}
	if left := e.ConnectionView(p.AccountID).Tools[0].Left; left != 6 {
		t.Errorf("the panel says the program has %v s left, want 6", left)
	}
	say(t, env, p, ctx, "disconnect")
	rootOn(t, env, p, "fort-main")
	connectTo(t, env, e, now, p, fort.IP.String())
	if out := say(t, env, p, ctx, "kill watchdog"); !strings.Contains(out, "about 3.0 s") {
		t.Errorf("stopping a service there during the update takes:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")

	during(t, env, now, "", "")
	if got := armed(t, env, e, now, p, "fort-main").rate; !near(got, calm["fort-main"].rate) {
		t.Errorf("after the update the trace runs at %v, want %v again", got, calm["fort-main"].rate)
	}
}

// TestAnUpdateLeavesTheReachAlone: a version that reaches a server's own
// security works there through an update, although the server stands a level
// higher for the pace.
func TestAnUpdateLeavesTheReachAlone(t *testing.T) {
	w := cappedWorld(t)
	env, now, accounts := engineEnvIn(t, w, "agent")
	env.Schedule = NewSchedule(w, env.Clock)
	e := NewEngine(env, &recorder{}, quietLogger())
	e.Join(accounts[0])
	p := Player{AccountID: accounts[0], Username: "agent"}
	ctx := context.Background()

	// The strongest server the first PassBreaker reaches, exactly.
	sw, _ := w.SoftwareByID("pass_breaker")
	v1, _ := sw.Version(1)
	var target *world.Server
	for _, s := range w.Servers {
		if s.Security == v1.Reach && forHire(s) && s.Type() != world.TypeISP && !s.Proxy && !s.Firewall && !s.Encryption {
			target = s
		}
	}
	if target == nil {
		t.Fatalf("no server of security %d with a bare password in the capped world", v1.Reach)
	}
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, target.ID); err != nil {
		t.Fatal(err)
	}
	during(t, env, now, EventUpdate, target.Org.ID)
	connectTo(t, env, e, now, p, target.IP.String())
	if out := say(t, env, p, ctx, "run pass_breaker"); !strings.Contains(out, "running against") {
		t.Errorf("a version that reaches security %d is refused during an update:\n%s", v1.Reach, out)
	}
}

// TestAFailedMonitorWatchesNothing: while an organisation's monitoring is
// down, a trace on its watched server runs as with the monitor masked, and an
// administrator is there only where the security alone would have one.
func TestAFailedMonitorWatchesNothing(t *testing.T) {
	env, e, now, players, _ := eventSetup(t)
	p := players[0]
	during(t, env, now, "", "")
	calm := armed(t, env, e, now, p, "fort-main")
	if !calm.admin || !near(calm.rate, 2/SecDiv*MonitorRate) {
		t.Fatalf("on a quiet day the trace on the watched server is %+v", calm)
	}
	during(t, env, now, EventMonitoring, "fort")
	if got := armed(t, env, e, now, p, "fort-main"); !near(got.rate, 2/SecDiv) || got.admin {
		t.Errorf("with the monitoring down the trace runs at %v, administrator %v; want %v and none", got.rate, got.admin, 2/SecDiv)
	}
	if got := armed(t, env, e, now, p, "fort-annex"); !near(got.rate, 3/SecDiv) {
		t.Errorf("a server without a monitor is traced at %v, want %v", got.rate, 3/SecDiv)
	}

	// A bank's own security keeps somebody on duty, monitor or no monitor.
	strong := server("Vault", world.TypeBank, 6, true, true, true)
	strong.Org = &world.Org{ID: "vault", Type: world.TypeBank, Servers: []*world.Server{strong}}
	events := []Event{{Kind: EventMonitoring, Org: strong.Org}}
	c := &Connection{Target: strong, open: map[Layer]bool{}}
	if tr := newTrace(c, stanceOf(events, strong), 1, func(string) bool { return false }, time.Time{}); !tr.admin || !near(tr.rate, 6/SecDiv) {
		t.Errorf("at security 6 with the monitoring down the trace is at %v, administrator %v", tr.rate, tr.admin)
	}
}

// TestWhatIsUnderWayKeepsItsPace: a trace and a program under way
// when an event begins go on as they started, and so do ones that started
// during it when it ends.
func TestWhatIsUnderWayKeepsItsPace(t *testing.T) {
	env, e, now, players, _ := eventSetup(t)
	p := players[0]
	ctx := context.Background()
	ev := during(t, env, now, EventUpdate, "fort")
	setWorld(env, now, ev.Start.Add(-2*time.Hour))
	if slices.ContainsFunc(env.events(), func(o Event) bool { return o.Kind == EventMonitoring }) {
		t.Fatal("something else is going on at the fort just before")
	}
	fort, _ := env.World.ServerByID("fort-main")
	connectTo(t, env, e, now, p, fort.IP.String())
	say(t, env, p, ctx, "run proxy_bypass")
	before, _ := e.Trace(p.AccountID)
	work := e.Connection(p.AccountID).tools[0].work
	setWorld(env, now, ev.Start.Add(time.Minute))
	if _, ok := about(env.events(), EventUpdate, fort); !ok {
		t.Fatal("the update has not begun")
	}
	e.tick(ctx, Tick, env.Now())
	after, _ := e.Trace(p.AccountID)
	if after == nil || after.rate != before.rate {
		t.Errorf("a trace under way changed its pace from %v to %+v as the update began", before.rate, after)
	}
	if got := e.Connection(p.AccountID).tools[0].work; got != work {
		t.Errorf("a program under way needs %v now, it needed %v", got, work)
	}
}

// TestARelayThatIsDownAnswersNobody: while an operator's relay is down, every
// player finds it down: no connection to it, no route through it, no probe,
// and no work offered on it. A connection already going through it holds. It
// is back when the event is over, whether anybody played in between or not.
func TestARelayThatIsDownAnswersNobody(t *testing.T) {
	env, e, now, players, _ := eventSetup(t, "one", "two")
	ctx := context.Background()
	relay, _ := env.World.ServerByID("relay-2")
	fort, _ := env.World.ServerByID("fort-main")
	known := func(p Player) KnownView {
		t.Helper()
		v, err := env.RunState(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range v.Known {
			if k.IP == relay.IP.String() {
				return k
			}
		}
		t.Fatalf("%s does not know the relay", p.Username)
		return KnownView{}
	}

	// A connection through the relay from just before it goes down.
	ev := during(t, env, now, EventRelay, "relay-2")
	setWorld(env, now, ev.Start.Add(-time.Hour))
	say(t, env, players[1], ctx, "bounce add "+relay.IP.String())
	connectTo(t, env, e, now, players[1], fort.IP.String())
	if e.Connection(players[1].AccountID) == nil {
		t.Fatal("not connected through the relay while it was up")
	}

	setWorld(env, now, ev.Start.Add(time.Hour))
	e.tick(ctx, Tick, env.Now())
	for _, p := range players {
		if got := known(p).Down; got != "0d 07h 00m" {
			t.Errorf("an hour into eight the panel tells %s it is down for %q", p.Username, got)
		}
	}
	if e.Connection(players[1].AccountID) == nil {
		t.Error("the connection through the relay was cut")
	}
	p := players[0]
	for _, line := range []string{"connect " + relay.IP.String(), "probe " + relay.IP.String()} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, "Test Relay Two is down, back in 0d 07h 00m.\n") {
			t.Errorf("%s answers:\n%s", line, out)
		}
	}
	say(t, env, p, ctx, "bounce add "+relay.IP.String())
	if out := say(t, env, p, ctx, "connect "+fort.IP.String()); !strings.Contains(out, "is down, back in") || e.Connection(p.AccountID) != nil {
		t.Errorf("a route through the relay:\n%s", out)
	}
	if out := say(t, env, p, ctx, "servers"); !strings.Contains(out, "down, back in 0d 07h 00m") {
		t.Errorf("`servers` says:\n%s", out)
	}
	run := mustRun(t, env, p.AccountID)
	down, err := env.downNow(ctx, run)
	if err != nil || len(down) != 1 || down["relay-2"] != 7*GameHour {
		t.Errorf("down for the run: %v, %v", down, err)
	}

	setWorld(env, now, ev.End)
	if got := known(p).Down; got != "" {
		t.Errorf("once it is over the relay is down for %q", got)
	}
	if out := say(t, env, p, ctx, "connect "+fort.IP.String()); !strings.Contains(out, "Connected without root") {
		t.Errorf("the route through the relay once it is back:\n%s", out)
	}
}

// TestNoWorkIsOfferedOnARelayThatIsDown: the board leaves a relay that is
// down alone, as it does a server the run took down.
func TestNoWorkIsOfferedOnARelayThatIsDown(t *testing.T) {
	env, _, now, players, _ := eventSetup(t)
	ctx := context.Background()
	during(t, env, now, EventRelay, "relay-1")
	p := players[0]
	for range 12 {
		run := mustRun(t, env, p.AccountID)
		missions, _, err := env.fillBoard(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range missions {
			if m.Target == "relay-1" {
				t.Fatalf("a contract to %s is offered on a relay that is down", m.Kind)
			}
			if err := env.Store.WithdrawMission(ctx, run.ID, m.ID); err != nil && m.State == store.MissionAvailable {
				t.Fatal(err)
			}
		}
	}
}

// TestAWarCountsTwice: while two factions are at war, what a contract does to
// an agent's standing with either counts twice, up and down, and the player is
// told; the other factions count it once, and so does everybody when it is
// over.
func TestAWarCountsTwice(t *testing.T) {
	env, _, now, players, _ := eventSetup(t)
	ctx := context.Background()
	p := players[0]
	// Against the bank, for the college: Corporate -2, Government -2,
	// Academic +5.
	job := store.Mission{Target: "home-bank", Client: "Test College"}
	during(t, env, now, "", "")
	calm := env.contractMoves(job)
	if !reflect.DeepEqual(calm, map[string]int{"CORPORATE": -2, "GOVERNMENT": -2, "ACADEMIC": 5}) {
		t.Fatalf("on a quiet day the contract moves %v", calm)
	}
	for {
		ev := during(t, env, now, EventWar, "")
		if ev.Between != [2]world.Faction{world.FactionCorporate, world.FactionAcademic} {
			continue
		}
		break
	}
	if got := env.contractMoves(job); !reflect.DeepEqual(got, map[string]int{"CORPORATE": -4, "GOVERNMENT": -2, "ACADEMIC": 10}) {
		t.Errorf("during the war the contract moves %v", got)
	}
	// What is said of the war is said of the factions the contract moved.
	for want, moves := range map[string]map[string]int{
		"  Corporate is at war, so that counted twice.": {"CORPORATE": -6, "UNDERGROUND": 2},
		"  Academic is at war, so that counted twice.":  {"ACADEMIC": 10},
		"": {"GOVERNMENT": -5},
	} {
		if got := env.warText(moves); got != want {
			t.Errorf("of the moves %v the war says %q, want %q", moves, got, want)
		}
	}
	for _, f := range stateOf(t, env, p).Factions {
		atWar := f.Name == "Corporate" || f.Name == "Academic"
		if strings.Contains(f.Does, "at war, so a contract counts twice with it") != atWar {
			t.Errorf("the panel says of %s: %q", f.Name, f.Does)
		}
	}
	if out := say(t, env, p, ctx, "factions"); strings.Count(out, "at war, so a contract counts twice with it") != 2 {
		t.Errorf("`factions` during the war:\n%s", out)
	}

	run := mustRun(t, env, p.AccountID)
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-main", File: "/data/ledger.db", Client: "Test College",
		Difficulty: "TRIVIAL", Reward: 900, ReputationGain: 1, State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	if err := env.Store.CopyToGateway(ctx, run.ID, store.GatewayFile{
		Server: "fort-main", Path: "/data/ledger.db", SizeMB: 50000, CopiedAt: env.Now().Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(2 * time.Second)
	out := say(t, env, p, ctx, "mission submit 1")
	// Against a corporation: Corporate -3 and Underground +2; for the college +5.
	for _, want := range []string{"Standing: Corporate -6, to -6; Underground +2, to 2; Academic +10, to 10.",
		"Corporate and Academic are at war, so that counted twice."} {
		if !strings.Contains(out, want) {
			t.Errorf("handing the contract in during the war does not say %q:\n%s", want, out)
		}
	}
	if got := mustRun(t, env, p.AccountID).Factions; got["CORPORATE"] != -6 || got["UNDERGROUND"] != 2 || got["ACADEMIC"] != 10 {
		t.Errorf("the factions see the agent at %v", got)
	}
	during(t, env, now, "", "")
	if got := env.contractMoves(job); !reflect.DeepEqual(got, calm) {
		t.Errorf("after the war the contract moves %v, want %v", got, calm)
	}
}

// TestTheGovernmentHuntsTheAgentsItIsHostileTo: while it pays for tips, a
// trace on an agent it is hostile to runs 30% faster on any server — on the
// state's own no faster than its hostility makes it anyway — and one on any
// other agent runs as ever.
func TestTheGovernmentHuntsTheAgentsItIsHostileTo(t *testing.T) {
	env, e, now, players, _ := eventSetup(t, "calm", "wanted")
	favour(t, env, players[1].AccountID, store.Repute{Factions: map[string]int{"GOVERNMENT": HostileBelow - 1}})
	during(t, env, now, "", "")
	rates := func() (out [2][2]float64) {
		t.Helper()
		for i, p := range players {
			for j, id := range []string{"fort-main", "office-main"} {
				out[i][j] = armed(t, env, e, now, p, id).rate
			}
		}
		return out
	}
	quiet := rates()
	if quiet[1][0] != quiet[0][0] || !near(quiet[1][1], quiet[0][1]*1.3) {
		t.Fatalf("on a quiet day the traces run at %v", quiet)
	}
	during(t, env, now, EventManhunt, "")
	got := rates()
	if got[0] != quiet[0] {
		t.Errorf("the hunt moved the traces on an agent it is not after from %v to %v", quiet[0], got[0])
	}
	if !near(got[1][0], quiet[1][0]*1.3) {
		t.Errorf("a trace on a hunted agent runs at %v at a corporation, want %v", got[1][0], quiet[1][0]*1.3)
	}
	if !near(got[1][1], quiet[1][1]) {
		t.Errorf("a trace on a hunted agent runs at %v on the state's own server, want %v as before", got[1][1], quiet[1][1])
	}
}
