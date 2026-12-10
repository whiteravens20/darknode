// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// acme is the test world's small company: an office server with only a
// password in the way, and staff of every personality, besides somebody
// nobody can work on. Untried and unlooked into, Gil Gull falls for a
// phishing e-mail 95% and a pretext call 80%; Cara Care 45% and 60%; Pam
// Para 15% and 35%.
const acme = `
id: acme
name: Acme Supplies
type: CORPORATE
location: { x: 60, y: 90 }
servers:
  - id: acme-main
    name: Acme Supplies, Office
    ip: 172.16.60.1
    security: 2
    files:
      - { path: /home/ggull/todo.txt, size_mb: 1, content: "Lunch." }
      - { path: /home/ccare/todo.txt, size_mb: 1, content: "Read the policy." }
      - { path: /home/ppara/todo.txt, size_mb: 1, content: "Change every password." }
      - { path: /home/ndriver/todo.txt, size_mb: 1, content: "The van." }
    people:
      - { name: Gil Gull, role: clerk, home: /home/ggull, personality: gullible, weak: [curious] }
      - { name: Cara Care, role: office manager, home: /home/ccare, personality: cautious, weak: [trusts_it] }
      - { name: Pam Para, role: administrator, home: /home/ppara, personality: paranoid, weak: [new, talkative] }
      - { name: Ned Driver, role: driver, home: /home/ndriver }
`

// acmeWorldWith is the test world with Acme Supplies, its file changed by
// edit.
func acmeWorldWith(t *testing.T, edit func(string) string) *world.World {
	t.Helper()
	files := testCatalogue()
	files["orgs/acme.yaml"] = &fstest.MapFile{Data: []byte(edit(acme))}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// acmeSetup is an agent connected to Acme's office without root, and what
// was sent to their browser.
func acmeSetup(t *testing.T, edit func(string) string) (*Env, *Engine, *time.Time, Player, *recorder) {
	t.Helper()
	env, now, accounts := engineEnvIn(t, acmeWorldWith(t, edit), "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	if err := env.Store.LearnServer(context.Background(), mustRun(t, env, p.AccountID).ID, "acme-main"); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "172.16.60.1")
	return env, e, now, p, out
}

func same(s string) string { return s }

// alertTexts are the alerts an account was sent, a line each.
func alertTexts(out *recorder, account int64) string {
	var b strings.Builder
	for _, s := range out.all() {
		if a, ok := s.delta.(AlertDelta); ok && s.account == account {
			b.WriteString(a.Text + "\n")
		}
	}
	return b.String()
}

// work lets the play go on for long enough to finish what social
// engineering is at.
func work(e *Engine, now *time.Time, d time.Duration) {
	*now = now.Add(d)
	e.tick(context.Background(), d, *now)
}

// triesFor is how many earlier tries at somebody make the next one go the
// way a test wants it to — a success or a failure — with the dice the run
// rolls; those tries are written down before it.
func triesFor(t *testing.T, env *Env, run *store.Run, p world.Person, approach string, analyzed, success bool) int {
	t.Helper()
	for k := range 12 {
		if (socialRoll(run.ID, "acme-main", p.Name, k) < socialChance(p, approach, analyzed, k)) == success {
			for range k {
				if _, err := env.Store.Try(context.Background(), run.ID, "acme-main", p.Name); err != nil {
					t.Fatal(err)
				}
			}
			return k
		}
	}
	t.Fatalf("no try of the first twelve at %s goes the way wanted", p.Name)
	return 0
}

// TestSocialChance: a try's chance is the personality's, with what the
// person's weak points add to the approach, 15 more once looked into, 15
// less for every try before, never under 5 or over 95.
func TestSocialChance(t *testing.T) {
	gil := world.Person{Personality: world.Gullible, Weak: []string{"curious"}}
	pam := world.Person{Personality: world.Paranoid, Weak: []string{"new", "talkative"}}
	over := world.Person{Personality: world.Cautious, Weak: []string{"overworked"}}
	for _, c := range []struct {
		p        world.Person
		approach string
		analyzed bool
		tries    int
		want     int
	}{
		{gil, approachPhish, false, 0, 95}, {gil, approachPretext, false, 0, 80},
		{gil, approachPhish, true, 0, 95}, {gil, approachPretext, true, 0, 95},
		{pam, approachPhish, false, 0, 15}, {pam, approachPretext, false, 0, 35},
		{pam, approachPretext, true, 0, 50}, {pam, approachPretext, true, 1, 35},
		{pam, approachPhish, false, 1, 5}, {pam, approachPhish, false, 3, 5},
		{over, approachPhish, false, 0, 55}, {over, approachPretext, false, 0, 50},
	} {
		if got := socialChance(c.p, c.approach, c.analyzed, c.tries); got != c.want {
			t.Errorf("%s %s, looked into %v, after %d: %d%%, want %d%%", c.p.Personality, c.approach, c.analyzed, c.tries, got, c.want)
		}
	}
}

// TestTheDiceOfATryAreFixed: the same try at the same person rolls the
// same; another try, another person or another run rolls anew.
func TestTheDiceOfATryAreFixed(t *testing.T) {
	first := socialRoll(7, "acme-main", "Pam Para", 0)
	if socialRoll(7, "acme-main", "pam para", 0) != first {
		t.Error("the same try rolled twice")
	}
	rolls := map[int]bool{}
	for k := range 10 {
		r := socialRoll(7, "acme-main", "Pam Para", k)
		if r < 0 || r > 99 {
			t.Fatalf("try %d rolled %d", k, r)
		}
		rolls[r] = true
	}
	if len(rolls) < 5 {
		t.Errorf("ten tries rolled %v", rolls)
	}
	if socialRoll(8, "acme-main", "Pam Para", 0) == first && socialRoll(7, "acme-main", "Gil Gull", 0) == first &&
		socialRoll(7, "acme-desk", "Pam Para", 0) == first {
		t.Error("another run, person and server all roll the same")
	}
}

// TestTheStaffAreListedWithTheirChances: `social` lists the people of the
// server who can be worked on, with the chance each approach has, what
// they are like being unknown until looked into.
func TestTheStaffAreListedWithTheirChances(t *testing.T) {
	env, e, now, p, _ := acmeSetup(t, same)
	ctx := context.Background()
	out := say(t, env, p, ctx, "social")
	for name, role := range map[string]string{"Gil Gull": "clerk", "Cara Care": "office manager", "Pam Para": "administrator"} {
		if cols := strings.Fields(strings.TrimPrefix(rowOf(out, name), name)); !strings.HasPrefix(rowOf(out, name), name) ||
			!strings.Contains(rowOf(out, name), role) || strings.Count(rowOf(out, name), "?") != 4 || strings.Contains(rowOf(out, name), "%") {
			t.Errorf("%s's row before a look: %q", name, cols)
		}
	}
	if strings.Contains(out, "Ned Driver") {
		t.Errorf("somebody nobody works on is listed:\n%s", out)
	}
	for line, want := range map[string]string{
		"social call Gil Gull":    "Usage: social, social analyze <name>, social phish <name> or social pretext <name>",
		"social phish":            "Usage: social",
		"social phish Ned Driver": "Nobody called Ned Driver works on Acme Supplies, Office. `social` lists the staff.",
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s:\n%s\nwant %q", line, out, want)
		}
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.0.9")
	if out := say(t, env, p, ctx, "social"); !strings.Contains(out, "Nobody on Fort Holdings is there to be worked on.") {
		t.Errorf("on a server with no staff:\n%s", out)
	}
}

// TestALookIntoSomebody: a look into somebody takes three seconds on the
// gateway a run starts with, one thing at a time; then what they are like
// and fall for is known, and every approach has 15 more.
func TestALookIntoSomebody(t *testing.T) {
	env, e, now, p, rec := acmeSetup(t, same)
	ctx := context.Background()
	if out := say(t, env, p, ctx, "social analyze pam para"); !strings.Contains(out, "Looking into Pam Para: what they post, who they talk to — about 3.0 s.") {
		t.Fatalf("a look begun:\n%s", out)
	}
	if out := say(t, env, p, ctx, "social analyze Gil Gull"); !strings.Contains(out, "You are on to somebody already. Wait for it.") {
		t.Errorf("a second look at once:\n%s", out)
	}
	work(e, now, 3*time.Second)
	office, _ := env.World.ServerByID("acme-main")
	written, _ := office.Person("Pam Para")
	pam := drawnPerson(mustRun(t, env, p.AccountID).ID, "acme-main", written)
	phish, pretext := socialChance(pam, approachPhish, true, 0), socialChance(pam, approachPretext, true, 0)
	found := fmt.Sprintf("Pam Para is %s; weak points: %s. Phishing %d%%, a pretext call %d%%.", pam.Personality, weakText(pam), phish, pretext)
	if got := alertTexts(rec, p.AccountID); !strings.Contains(got, found) {
		t.Errorf("what the look found:\n%s\nwant %q", got, found)
	}
	line := rowOf(say(t, env, p, ctx, "social"), "Pam Para")
	for _, col := range []string{pam.Personality, weakText(pam), fmt.Sprintf("%d%%", phish), fmt.Sprintf("%d%%", pretext)} {
		if !strings.Contains(line, col) {
			t.Errorf("Pam Para's row lacks %q: %q", col, line)
		}
	}
	if out := say(t, env, p, ctx, "social analyze Pam Para"); !strings.Contains(out, found) || strings.Contains(out, "Looking into") {
		t.Errorf("a second look at somebody known:\n%s", out)
	}
	if tr, _ := e.Trace(p.AccountID); tr != nil {
		t.Error("a look into somebody started the trace")
	}
}

// TestATryNeedsTheWayClear: a try is for the password: not while a layer in
// front of it stands, nor with root held already.
func TestATryNeedsTheWayClear(t *testing.T) {
	env, e, now, p, _ := acmeSetup(t, func(s string) string {
		return strings.Replace(s, "    security: 2\n", "    security: 2\n    firewall: true\n", 1)
	})
	ctx := context.Background()
	if out := say(t, env, p, ctx, "social phish Gil Gull"); !strings.Contains(out, "The firewall stands in the way still: open it first.") {
		t.Errorf("a try behind the firewall:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")
	rootOn(t, env, p, "acme-main")
	connectTo(t, env, e, now, p, "172.16.60.1")
	if out := say(t, env, p, ctx, "social pretext Gil Gull"); !strings.Contains(out, "You hold root here already.") {
		t.Errorf("a try with root held:\n%s", out)
	}
	if social, err := env.Store.SocialOf(ctx, mustRun(t, env, p.AccountID).ID); err != nil || len(social) != 0 {
		t.Errorf("refused tries were counted: %+v (%v)", social, err)
	}
}

// TestASuccessGivesThePassword: a try that comes off opens the password as
// if it were broken: root, written down and in the log, and nothing about
// the try itself there.
func TestASuccessGivesThePassword(t *testing.T) {
	env, e, now, p, rec := acmeSetup(t, same)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	office, _ := env.World.ServerByID("acme-main")
	// Whoever of the staff, by whichever approach, falls for it soonest in
	// this run.
	var who world.Person
	approach, k := "", -1
	for _, name := range []string{"Gil Gull", "Cara Care", "Pam Para"} {
		written, _ := office.Person(name)
		drawn := drawnPerson(run.ID, "acme-main", written)
		for _, a := range []string{approachPhish, approachPretext} {
			for try := range 12 {
				if socialRoll(run.ID, "acme-main", drawn.Name, try) < socialChance(drawn, a, false, try) && (k < 0 || try < k) {
					who, approach, k = drawn, a, try
				}
			}
		}
	}
	if k < 0 {
		t.Fatal("nobody falls for anything in this run")
	}
	for range k {
		if _, err := env.Store.Try(ctx, run.ID, "acme-main", who.Name); err != nil {
			t.Fatal(err)
		}
	}
	chance := socialChance(who, approach, false, k)
	want := fmt.Sprintf("A call to %s as somebody they would trust: %d%% that they believe it — about 4.0 s.", who.Name, chance)
	if approach == approachPhish {
		want = fmt.Sprintf("An e-mail to %s that should not be opened: %d%% that it is — about 4.0 s.", who.Name, chance)
	}
	if out := say(t, env, p, ctx, "social "+approach+" "+who.Name); !strings.Contains(out, want) {
		t.Fatalf("a try begun:\n%s\nwant %q", out, want)
	}
	work(e, now, 4*time.Second)
	if got := alertTexts(rec, p.AccountID); !strings.Contains(got, who.Name+" gave you the password.") {
		t.Fatalf("the try's end:\n%s", got)
	}
	if out := say(t, env, p, ctx, "cat /home/ggull/todo.txt"); !strings.Contains(out, "Lunch.") {
		t.Errorf("reading with the password given:\n%s", out)
	}
	if !holdsRoot(mustRun(t, env, p.AccountID), "acme-main") {
		t.Error("the root the password gave was not written down")
	}
	lines, err := env.Store.LogsOn(ctx, run.ID, "acme-main")
	if err != nil || !slices.ContainsFunc(lines, func(l store.LogEntry) bool { return l.Action == ActionRoot }) ||
		slices.ContainsFunc(lines, func(l store.LogEntry) bool { return l.Action == ActionSocial }) {
		t.Errorf("the log holds %+v (%v)", lines, err)
	}
}

// TestAFailedTryCounts: a try through the command is counted, whatever it
// cost: the next one has less.
func TestAFailedTryCounts(t *testing.T) {
	env, e, now, p, _ := acmeSetup(t, same)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	office, _ := env.World.ServerByID("acme-main")
	written, _ := office.Person("Gil Gull")
	gil := drawnPerson(run.ID, "acme-main", written)
	k := triesFor(t, env, run, gil, approachPretext, false, false)
	say(t, env, p, ctx, "social pretext Gil Gull")
	work(e, now, 4*time.Second)
	social, err := env.Store.SocialOf(ctx, run.ID)
	if err != nil || len(social) != 1 || social[0].Tries != k+1 {
		t.Errorf("after %d tries and one more: %+v (%v)", k, social, err)
	}
}

// TestAFailureCostsWhatThePersonIsLike: somebody gullible who does not fall
// for it costs nothing but a lower chance; somebody cautious writes it down
// and will not talk for a day; somebody paranoid reports it, which cuts the
// connection and starts the walk back. What somebody is like is set here,
// not drawn.
func TestAFailureCostsWhatThePersonIsLike(t *testing.T) {
	fail := func(t *testing.T, name, personality string) (*Env, *Engine, *time.Time, Player, *recorder, *store.Run) {
		t.Helper()
		env, e, now, p, rec := acmeSetup(t, same)
		run := mustRun(t, env, p.AccountID)
		office, _ := env.World.ServerByID("acme-main")
		who, _ := office.Person(name)
		who.Personality = personality
		if _, err := e.StartSocial(p.AccountID, run, socialWork{person: who, approach: approachPhish}); err != nil {
			t.Fatal(err)
		}
		work(e, now, 4*time.Second)
		return env, e, now, p, rec, run
	}
	socialLines := func(t *testing.T, env *Env, run *store.Run) int {
		t.Helper()
		lines, err := env.Store.LogsOn(context.Background(), run.ID, "acme-main")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, l := range lines {
			if l.Action == ActionSocial {
				n++
				if l.Severity != 2 {
					t.Errorf("a SOCIAL line weighs %d", l.Severity)
				}
			}
		}
		return n
	}

	t.Run("gullible", func(t *testing.T) {
		env, _, _, p, rec, run := fail(t, "Gil Gull", world.Gullible)
		if got := alertTexts(rec, p.AccountID); !strings.Contains(got, "Gil Gull did not fall for it. Every try makes the next less likely.") {
			t.Errorf("the try's end:\n%s", got)
		}
		if n := socialLines(t, env, run); n != 0 {
			t.Errorf("%d SOCIAL lines in the log", n)
		}
		if out := say(t, env, p, context.Background(), "social phish Gil Gull"); strings.Contains(out, "will not talk") {
			t.Errorf("somebody gullible went silent:\n%s", out)
		}
	})

	t.Run("cautious", func(t *testing.T) {
		env, e, _, p, rec, run := fail(t, "Cara Care", world.Cautious)
		ctx := context.Background()
		if got := alertTexts(rec, p.AccountID); !strings.Contains(got, "Cara Care saw through it, and will not talk to you for a day of play. It is in the log.") {
			t.Errorf("the try's end:\n%s", got)
		}
		if n := socialLines(t, env, run); n != 1 {
			t.Errorf("%d SOCIAL lines in the log, want 1", n)
		}
		if out := say(t, env, p, ctx, "social pretext Cara Care"); !strings.Contains(out, "Cara Care will not talk to you: try again in 1d 00h 00m of play.") {
			t.Errorf("a try at somebody silent:\n%s", out)
		}
		if out := say(t, env, p, ctx, "social"); !strings.Contains(out, "Cara Care will not talk to you for 1d 00h 00m of play.") {
			t.Errorf("the staff with somebody silent:\n%s", out)
		}
		if c := e.Connection(p.AccountID); c == nil {
			t.Error("somebody cautious cut the connection")
		}
		if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, SocialSilence); err != nil {
			t.Fatal(err)
		}
		if out := say(t, env, p, ctx, "social pretext Cara Care"); strings.Contains(out, "will not talk") {
			t.Errorf("a day on, still silent:\n%s", out)
		}
	})

	t.Run("paranoid", func(t *testing.T) {
		env, e, now, p, rec, run := fail(t, "Pam Para", world.Paranoid)
		ctx := context.Background()
		got := alertTexts(rec, p.AccountID)
		if !strings.Contains(got, "Pam Para reported you. The administrator of Acme Supplies, Office cut your connection.") ||
			!strings.Contains(got, "It is in the log, and the walk back has begun.") {
			t.Errorf("the try's end:\n%s", got)
		}
		if c := e.Connection(p.AccountID); c != nil {
			t.Error("the report left the connection standing")
		}
		if n := socialLines(t, env, run); n != 1 {
			t.Errorf("%d SOCIAL lines in the log, want 1", n)
		}
		walks, err := env.Store.InvestigationsOfRun(ctx, run.ID)
		if err != nil || len(walks) != 1 || walks[0].Target != "acme-main" {
			t.Errorf("the walks after the report: %+v (%v)", walks, err)
		}
		connectTo(t, env, e, now, p, "172.16.60.1")
		if out := say(t, env, p, ctx, "social pretext Pam Para"); !strings.Contains(out, "Pam Para will not talk to you") {
			t.Errorf("a try at somebody who reported you:\n%s", out)
		}
	})
}

// TestEveryRunMeetsItsOwnStaff: what somebody is like is drawn for each run,
// the same every time in one run, leaning on what the world's data says:
// their written personality about half the time, and one to three weak
// points of the five, none twice, the written ones the likelier.
func TestEveryRunMeetsItsOwnStaff(t *testing.T) {
	pam := world.Person{Name: "Pam Para", Personality: world.Paranoid, Weak: []string{"new", "talkative"}}
	if a, b := drawnPerson(3, "acme-main", pam), drawnPerson(3, "acme-main", pam); a.Personality != b.Personality || !slices.Equal(a.Weak, b.Weak) {
		t.Errorf("one run met %+v and %+v", a, b)
	}
	personalities, weak, sizes := map[string]int{}, map[string]int{}, map[int]int{}
	const runs = 2000
	for run := range int64(runs) {
		d := drawnPerson(run+1, "acme-main", pam)
		personalities[d.Personality]++
		if len(d.Weak) < 1 || len(d.Weak) > 3 {
			t.Fatalf("run %d: weak points %v", run+1, d.Weak)
		}
		sizes[len(d.Weak)]++
		for i, w := range d.Weak {
			if !world.WeakPoint(w) || slices.Contains(d.Weak[:i], w) {
				t.Fatalf("run %d: weak points %v", run+1, d.Weak)
			}
			weak[w]++
		}
	}
	if n := personalities[world.Paranoid]; n < runs*4/10 || n > runs*6/10 {
		t.Errorf("paranoid in %d of %d runs, want about half: %v", n, runs, personalities)
	}
	if personalities[world.Gullible] < runs/6 || personalities[world.Cautious] < runs/6 {
		t.Errorf("the others too rarely: %v", personalities)
	}
	if sizes[1] < runs/5 || sizes[2] < runs/5 || sizes[3] < runs/5 {
		t.Errorf("one, two and three weak points drawn %v times", sizes)
	}
	if weak["new"] <= weak["curious"] || weak["talkative"] <= weak["overworked"] {
		t.Errorf("the written weak points are not the likelier: %v", weak)
	}
	if pam.Personality != world.Paranoid || !slices.Equal(pam.Weak, []string{"new", "talkative"}) {
		t.Errorf("drawing changed the world's data: %+v", pam)
	}
}

// TestTheStaffShowInThePanel: the panel is given the staff of the server the
// player is on, root or not, with what a look found and the chances after
// it, and how long somebody will not talk; nothing known before a look.
func TestTheStaffShowInThePanel(t *testing.T) {
	env, e, now, p, _ := acmeSetup(t, same)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	staff := func() []StaffView {
		t.Helper()
		v, err := env.RunState(ctx, p)
		if err != nil || v.Target == nil {
			t.Fatalf("no target in the panel: %+v (%v)", v, err)
		}
		return v.Target.Staff
	}
	want := []StaffView{{Name: "Gil Gull", Role: "clerk"}, {Name: "Cara Care", Role: "office manager"}, {Name: "Pam Para", Role: "administrator"}}
	if got := staff(); !reflect.DeepEqual(got, want) {
		t.Errorf("before any look the panel is given %+v", got)
	}
	say(t, env, p, ctx, "social analyze Pam Para")
	work(e, now, 3*time.Second)
	office, _ := env.World.ServerByID("acme-main")
	written, _ := office.Person("Pam Para")
	pam := drawnPerson(run.ID, "acme-main", written)
	var weak []string
	for _, w := range pam.Weak {
		weak = append(weak, weakNames[w])
	}
	got := staff()
	if len(got) != 3 || !got[2].Analyzed || got[2].Personality != pam.Personality || !slices.Equal(got[2].Weak, weak) ||
		got[2].Phish != socialChance(pam, approachPhish, true, 0) || got[2].Pretext != socialChance(pam, approachPretext, true, 0) {
		t.Errorf("after a look into Pam Para the panel is given %+v, she being %+v", got, pam)
	}
	cara, _ := office.Person("Cara Care")
	cara.Personality = world.Cautious
	if _, err := e.StartSocial(p.AccountID, run, socialWork{person: cara, approach: approachPhish}); err != nil {
		t.Fatal(err)
	}
	work(e, now, 4*time.Second)
	if got := staff(); got[1].Silent != "1d 00h 00m" || got[1].Analyzed {
		t.Errorf("after Cara Care saw through a try the panel is given %+v", got[1])
	}
	say(t, env, p, ctx, "disconnect")
	rootOn(t, env, p, "acme-main")
	connectTo(t, env, e, now, p, "172.16.60.1")
	if got := staff(); len(got) != 3 {
		t.Errorf("with root the panel is given %+v", got)
	}
}
