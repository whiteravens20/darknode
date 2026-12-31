// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/whiteravens20/darknode/internal/world"
)

// worldEpoch is where the game's clock starts in these tests.
var worldEpoch = time.Date(2049, 1, 1, 0, 0, 0, 0, time.UTC)

// launch is the clock of an instance first started some minutes after noon.
func launch(minutes int) Clock {
	return Clock{Epoch: worldEpoch, Launched: time.Date(2026, 12, 31, 12, minutes, 0, 0, time.UTC)}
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
