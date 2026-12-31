// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// clean is the clean money in the player's account.
func clean(t *testing.T, env *Env, p Player) int64 {
	t.Helper()
	return balance(mustRun(t, env, p.AccountID))
}

// knownAs is a server among the ones the player knows, or false.
func knownAs(t *testing.T, env *Env, p Player, name string) (KnownView, bool) {
	t.Helper()
	for _, k := range stateOf(t, env, p).Known {
		if k.Name == name {
			return k, true
		}
	}
	return KnownView{}, false
}

// broadcasts are the texts of the alerts everybody was sent.
func broadcasts(out *recorder) []string {
	var texts []string
	for _, s := range out.all() {
		if a, ok := s.delta.(AlertDelta); ok && s.account == 0 {
			texts = append(texts, a.Text)
		}
	}
	return texts
}

// visit leaves lines of what was done on a server in its log, through two
// relays, opens the walk the visit deserves and lets it take its first step,
// which is a fine at most.
func visit(t *testing.T, env *Env, e *Engine, p Player, target string, acts ...string) {
	t.Helper()
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	s, _ := env.World.ServerByID(target)
	lines := []store.LogEntry{{Server: target, WorldTime: env.Clock.Now(env.Now()), Action: ActionConnect, SourceIP: "203.0.113.50"}}
	for _, act := range acts {
		lines = append(lines, store.LogEntry{Server: target, WorldTime: env.Clock.Now(env.Now()), Action: act, Severity: severityOf(act, true)})
	}
	if err := env.Store.AddLogs(ctx, run.ID, lines); err != nil {
		t.Fatal(err)
	}
	near, _ := env.World.ServerByID("relay-2")
	far, _ := env.World.ServerByID("relay-1")
	if opened, err := env.OpenInvestigation(ctx, run, s, []*world.Server{near, far}); err != nil || !opened {
		t.Fatalf("no walk was opened: %v", err)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, investigationStart(s.Type())); err != nil {
		t.Fatal(err)
	}
	e.advanceInvestigations(ctx)
}

// TestALoudBreakInIsNews: a break-in with something loud in it is news the
// moment the organisation notices, for everybody to read and with nobody's
// name. The organisation is on its guard from then on for a day of play,
// against that agent alone: a trace there runs 25% faster, on every server it
// has. The same visit is news once; something loud done since is news again.
func TestALoudBreakInIsNews(t *testing.T) {
	env, e, now, players, out := eventSetup(t, "Vesper", "Quill")
	ctx := context.Background()
	during(t, env, now, "", "")
	e.tick(ctx, Tick, env.Now())
	vesper, quill := players[0], players[1]
	calm := armed(t, env, e, now, vesper, "fort-main").rate
	calmBank := armed(t, env, e, now, vesper, "home-bank").rate

	visit(t, env, e, vesper, "fort-main", ActionCopy)
	news, err := env.newsView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(news.Earlier) == 0 || news.Earlier[0].Text != "Data stolen from Fort Holdings." || !news.Earlier[0].At.Equal(env.Clock.Now(env.Now())) {
		t.Fatalf("the news reads %+v", news.Earlier)
	}
	if want := "Fort Holdings noticed what you did there, and is on its guard against you. A trace there runs 25% faster on you. It is in the news, without your name."; !alerted(out, vesper.AccountID, want) {
		t.Errorf("the agent was not told %q:\n%s", want, alertTexts(out, vesper.AccountID))
	}
	sent := 0
	for _, s := range out.all() {
		if s.kind != DeltaNews {
			continue
		}
		sent++
		body, err := json.Marshal(s.delta)
		if err != nil {
			t.Fatal(err)
		}
		if s.account != 0 || strings.Contains(string(body), "Vesper") {
			t.Errorf("the news went to account %d: %s", s.account, body)
		}
	}
	if sent != 1 {
		t.Errorf("the news went out %d times", sent)
	}
	if got := alertTexts(out, quill.AccountID); got != "" {
		t.Errorf("another agent was told:\n%s", got)
	}

	// On its guard, against this agent and on all it has.
	for _, c := range []struct {
		p    Player
		id   string
		want float64
	}{
		{vesper, "fort-main", calm * 1.25}, {vesper, "fort-annex", 3 / SecDiv * 1.25},
		{vesper, "home-bank", calmBank}, {quill, "fort-main", calm},
	} {
		if got := armed(t, env, e, now, c.p, c.id).rate; !near(got, c.want) {
			t.Errorf("a trace on %s at %s runs at %v, want %v", c.p.Username, c.id, got, c.want)
		}
	}
	v := stateOf(t, env, vesper)
	if want := (GuardView{Org: "Fort Holdings", Text: "A trace there runs 25% faster on you.", Left: "1d 00h 00m"}); len(v.News.Guards) != 1 || v.News.Guards[0] != want {
		t.Errorf("the panel says on guard: %+v, want %+v", v.News.Guards, want)
	}
	if out := say(t, env, vesper, ctx, "news"); !strings.Contains(out, "  Fort Holdings, on guard against you, 1d 00h 00m of play left\n    A trace there runs 25% faster on you.\n") {
		t.Errorf("`news` says:\n%s", out)
	}
	if k, _ := knownAs(t, env, vesper, "Fort Holdings"); len(k.Marks) != 1 || k.Marks[0].Label != "on guard" {
		t.Errorf("the map marks it %+v", k.Marks)
	}
	if got := stateOf(t, env, quill).News.Guards; len(got) != 0 {
		t.Errorf("another agent finds %+v on guard", got)
	}

	// A walk that finds nothing new is no news, and changes nothing.
	play(t, env, vesper.AccountID, 600)
	headlinesNow := func() int {
		t.Helper()
		all, err := env.Store.Headlines(ctx, worldEpoch, 100)
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	visit(t, env, e, vesper, "fort-main")
	if got := headlinesNow(); got != 1 {
		t.Errorf("a quiet visit after a loud one made %d headlines", got)
	}
	fort, _ := env.World.ServerByID("fort-main")
	if got, want := guardLeft(mustRun(t, env, vesper.AccountID), fort.Org), int64(GuardLasts-600-40); got != want {
		t.Errorf("on guard for %d s yet, want %d", got, want)
	}
	// Something loud is, and the guard starts over.
	visit(t, env, e, vesper, "fort-main", ActionDelete)
	if news, err = env.newsView(ctx); err != nil {
		t.Fatal(err)
	}
	if got := headlinesNow(); got != 2 || news.Earlier[0].Text != "Data destroyed at Fort Holdings." {
		t.Errorf("after another loud act the news has %d headlines and reads %+v", got, news.Earlier[0])
	}
	if got := guardLeft(mustRun(t, env, vesper.AccountID), fort.Org); got != GuardLasts {
		t.Errorf("on guard for %d s, want a whole day", got)
	}

	// The day is one of play: what passes offline does not count.
	*now = now.Add(48 * time.Hour)
	play(t, env, vesper.AccountID, GuardLasts-1)
	if got := guardLeft(mustRun(t, env, vesper.AccountID), fort.Org); got != 1 {
		t.Errorf("a second before a day of play is over the guard has %d s left", got)
	}
	play(t, env, vesper.AccountID, 1)
	during(t, env, now, "", "")
	if got := armed(t, env, e, now, vesper, "fort-main").rate; !near(got, calm) {
		t.Errorf("after a day of play a trace there runs at %v, want %v again", got, calm)
	}
}

// TestAQuietBreakInIsNoNews: a visit that did nothing loud is looked into, as
// ever, and is no news; on the state's own servers the same act weighs twice,
// and is.
func TestAQuietBreakInIsNoNews(t *testing.T) {
	env, e, now, players, _ := eventSetup(t)
	ctx := context.Background()
	during(t, env, now, "", "")
	visit(t, env, e, players[0], "fort-main", ActionRead)
	visit(t, env, e, players[0], "ssn-register", ActionRead)
	all, err := env.Store.Headlines(ctx, worldEpoch, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].Server != "ssn-register" || all[0].Offence != "break-in" {
		t.Errorf("reading a secret at a corporation and at the register made %+v", all)
	}
	if got := mustRun(t, env, players[0].AccountID).Noticed; len(got) != 1 {
		t.Errorf("noticed at %v", got)
	}
}

// TestARelayIsNotWhatWasBrokenInto: a walk that comes to a relay where the
// agent did something loud of their own reads it as a relay: the visit it
// follows was a quiet one, and stays no news.
func TestARelayIsNotWhatWasBrokenInto(t *testing.T) {
	env, e, now, players, _ := eventSetup(t)
	ctx := context.Background()
	p := players[0]
	during(t, env, now, "", "")
	runID := mustRun(t, env, p.AccountID).ID
	if err := env.Store.AddLogs(ctx, runID, []store.LogEntry{
		{Server: "relay-1", WorldTime: env.Clock.Now(env.Now()), Action: ActionDelete, Severity: severityOf(ActionDelete, true)},
		{Server: "relay-2", WorldTime: env.Clock.Now(env.Now()), Action: ActionCopy, Severity: severityOf(ActionCopy, true)},
	}); err != nil {
		t.Fatal(err)
	}
	visit(t, env, e, p, "fort-main", ActionRead)
	for range 2 {
		play(t, env, p.AccountID, 100*InvestigationHop)
		e.advanceInvestigations(ctx)
	}
	walks, err := env.Store.InvestigationsOfRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if walks[0].Position < 2 {
		t.Fatalf("the walk stands at %d, and never came to the relays", walks[0].Position)
	}
	if all, err := env.Store.Headlines(ctx, worldEpoch, 100); err != nil || len(all) != 0 || walks[0].Noticed != nil {
		t.Errorf("a quiet visit through a relay with a past made %+v, noticed at %v (%v)", all, walks[0].Noticed, err)
	}
}

// TestALoudBreakInWithNoTrailIsNewsToo: with every line cleared there is
// nobody to follow and nothing to pay, but what was done is noticed all the
// same: it is news, and the panel has the organisation on its guard at once.
func TestALoudBreakInWithNoTrailIsNewsToo(t *testing.T) {
	env, e, now, players, out := eventSetup(t)
	ctx := context.Background()
	p := players[0]
	during(t, env, now, "", "")
	run, walk := afterTheBreakIn(t, env, p.AccountID, walkSetup{
		target: "fort-main", route: []string{"relay-1", "relay-2"}, wiped: []string{"fort-main"}, severity: 2,
	})
	if walk == nil {
		t.Fatal("no walk was opened")
	}
	before := balance(run)
	play(t, env, p.AccountID, 100)
	e.advanceInvestigations(ctx)
	if got := clean(t, env, p); got != before {
		t.Errorf("a walk with nothing to follow cost %d", before-got)
	}
	v := lastRun(out)
	if v == nil || len(v.News.Guards) != 1 || v.News.Guards[0].Org != "Fort Holdings" {
		t.Errorf("the state sent as it was noticed: %+v", v)
	}
	if all, err := env.Store.Headlines(ctx, worldEpoch, 100); err != nil || len(all) != 1 {
		t.Errorf("the news has %+v (%v)", all, err)
	}
}

// TestEveryOffenceHasItsHeadline: the news has words for every offence a
// visit can be booked for, and never says that evidence was planted.
func TestEveryOffenceHasItsHeadline(t *testing.T) {
	for _, o := range offences {
		if got := headlines[o]; strings.Count(got, "%s") != 1 || strings.Count(got, "%") != 1 {
			t.Errorf("the headline for %s is %q", o, got)
		}
	}
	if len(headlines) != len(offences) {
		t.Errorf("there are %d headlines for %d offences", len(headlines), len(offences))
	}
	if got := headlines[offence(ActionPlant)]; got != headlines["break-in"] {
		t.Errorf("planted evidence is in the news as %q", got)
	}
}

// TestTheNewsIsReadFromTheNewest: what is over and what was noticed come in
// one list, the newest first, three days of it and twenty lines at most; what
// is going on is listed apart, what ends first at the top.
func TestTheNewsIsReadFromTheNewest(t *testing.T) {
	env, _, now, _, _ := eventSetup(t)
	ctx := context.Background()
	// A moment with two things going on, well into the world's life.
	at := worldEpoch.AddDate(0, 2, 0)
	for len(env.Schedule.At(at)) < 2 {
		at = at.Add(time.Hour)
	}
	setWorld(env, now, at)
	write := func(ago time.Duration, offence string) {
		t.Helper()
		if err := env.Store.AddHeadline(ctx, store.Headline{At: at.Add(-ago), Server: "home-bank", Offence: offence}, worldEpoch); err != nil {
			t.Fatal(err)
		}
	}
	const kept = 3 * 24 * time.Hour
	write(kept+time.Minute, "sabotage")
	write(kept, "fraud")
	write(time.Hour, "data theft")
	news, err := env.newsView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(news.Now) < 2 || !slices.IsSortedFunc(news.Now, func(a, b EventView) int { return a.Until.Compare(b.Until) }) {
		t.Errorf("going on: %+v", news.Now)
	}
	for _, ev := range news.Now {
		if !ev.Until.After(at) || ev.Title == "" || ev.Text == "" {
			t.Errorf("going on: %+v", ev)
		}
	}
	over := env.Schedule.Over(at.Add(-kept), at)
	if len(news.Earlier) != len(over)+2 {
		t.Errorf("%d lines of what has been, want %d events over and two break-ins", len(news.Earlier), len(over))
	}
	if !slices.IsSortedFunc(news.Earlier, func(a, b HeadlineView) int { return b.At.Compare(a.At) }) {
		t.Errorf("what has been is out of order: %+v", news.Earlier)
	}
	texts := []string{}
	for _, h := range news.Earlier {
		texts = append(texts, h.Text)
	}
	if !slices.Contains(texts, "Data stolen from Home Bank.") || !slices.Contains(texts, "Fraud at Home Bank.") || slices.Contains(texts, "Sabotage at Home Bank.") {
		t.Errorf("the news reads %q", texts)
	}
	for _, ev := range over {
		if !slices.Contains(texts, ev.after()) {
			t.Errorf("the news leaves out %q", ev.after())
		}
	}

	for i := range 30 {
		write(time.Duration(i)*time.Minute, "break-in")
	}
	if news, err = env.newsView(ctx); err != nil {
		t.Fatal(err)
	}
	if len(news.Earlier) != 20 || !news.Earlier[0].At.Equal(at) {
		t.Errorf("a busy day reads %d lines, from %v", len(news.Earlier), news.Earlier[0].At)
	}
}

// TestTheNewsCommand prints what is going on, what it changes and how long it
// has yet, what it is to the agent, and what has been; it says so when
// there is nothing, and works without a run.
func TestTheNewsCommand(t *testing.T) {
	env, _, now, players, _ := eventSetup(t)
	ctx := context.Background()
	p := players[0]
	if out := say(t, env, p, ctx, "news"); out != "NOW\n  Nothing out of the ordinary is going on.\nEARLIER\n  No news.\n" {
		t.Errorf("on the first day the news says:\n%s", out)
	}
	ev := during(t, env, now, EventUpdate, "fort")
	setWorld(env, now, ev.End.Add(-90*time.Minute))
	out := say(t, env, p, ctx, "news")
	for _, want := range []string{
		fmt.Sprintf("NOW\n  Security update, until %s, 0d 01h 30m left\n", FormatWorldTime(ev.End)),
		"    Fort Holdings is updating its security: traces there run, and programs there work, as if its servers were one level stronger.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the news does not say %q:\n%s", want, out)
		}
	}
	setWorld(env, now, ev.End)
	if out := say(t, env, p, ctx, "news"); !strings.Contains(out, fmt.Sprintf("EARLIER\n  %s  Fort Holdings has finished updating its security.\n", FormatWorldTime(ev.End))) {
		t.Errorf("once it is over the news says:\n%s", out)
	}

	during(t, env, now, EventManhunt, "")
	if out := say(t, env, p, ctx, "news"); !strings.Contains(out, "    Government is not hostile to you: you are not one of them.\n") {
		t.Errorf("to an agent it is not after the news says:\n%s", out)
	}
	favour(t, env, p.AccountID, store.Repute{Factions: map[string]int{"GOVERNMENT": -40}})
	if out := say(t, env, p, ctx, "news"); !strings.Contains(out, "    Government is hostile to you: you are one of them.\n") {
		t.Errorf("to an agent it is after the news says:\n%s", out)
	}

	stranger, err := env.Store.CreateAccount(ctx, store.NewAccount{
		Username: "stranger", PasswordHash: "x", SessionHash: []byte("s2"), SessionStarted: *now, SessionExpires: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, Player{AccountID: stranger.ID, Username: "stranger"}, ctx, "news"); !strings.Contains(out, "Manhunt, until") {
		t.Errorf("without a run the news says:\n%s", out)
	}
}

// TestTheWorldIsToldWhatBegins: when something begins, everybody is told in a
// line and sent the news, and everybody online the state of their run, once;
// when it ends, the same goes out without the line. What is going on when the
// server starts is not announced.
func TestTheWorldIsToldWhatBegins(t *testing.T) {
	env, e, now, players, out := eventSetup(t, "here", "away")
	ctx := context.Background()
	e.Leave(players[1].AccountID)
	ev := during(t, env, now, EventUpdate, "fort")
	e.tick(ctx, Tick, env.Now())
	if got := broadcasts(out); len(got) != 0 {
		t.Errorf("at the start of the server everybody was told %q", got)
	}

	// The same event once more, from just before it began.
	setWorld(env, now, ev.Start.Add(-time.Minute))
	e.tick(ctx, Tick, env.Now())
	begin := len(out.all())
	count := func(kind string, account int64) int {
		n := 0
		for _, s := range out.all()[begin:] {
			if s.kind == kind && s.account == account {
				n++
			}
		}
		return n
	}
	setWorld(env, now, ev.Start)
	e.tick(ctx, Tick, env.Now())
	want := fmt.Sprintf("News: %s Until %s.", ev.text(), FormatWorldTime(ev.End))
	if got := broadcasts(out); len(got) != 1 || got[0] != want {
		t.Errorf("everybody was told %q, want %q once", got, want)
	}
	if count(DeltaNews, 0) != 1 || count(DeltaRun, players[0].AccountID) != 1 || count(DeltaRun, players[1].AccountID) != 0 {
		t.Errorf("sent: the news %d times, the run of the one online %d, of the one away %d",
			count(DeltaNews, 0), count(DeltaRun, players[0].AccountID), count(DeltaRun, players[1].AccountID))
	}
	run := lastRun(out)
	i := slices.IndexFunc(run.Known, func(k KnownView) bool { return k.Name == "Fort Holdings" })
	if len(run.Known[i].Marks) != 1 || run.Known[i].Marks[0].Label != "security +1" {
		t.Errorf("the state sent as it began marks the fort %+v", run.Known[i].Marks)
	}
	tickFor(env, e, now, time.Second)
	if count(DeltaNews, 0) != 1 || len(broadcasts(out)) != 1 {
		t.Errorf("a second later the news went out %d times and %d lines", count(DeltaNews, 0), len(broadcasts(out)))
	}

	setWorld(env, now, ev.End)
	begin = len(out.all())
	e.tick(ctx, Tick, env.Now())
	if count(DeltaNews, 0) != 1 || count(DeltaRun, players[0].AccountID) < 1 {
		t.Errorf("as it ended the news went out %d times, the run %d", count(DeltaNews, 0), count(DeltaRun, players[0].AccountID))
	}
	for _, line := range broadcasts(out)[1:] {
		if strings.Contains(line, "Fort Holdings is updating") {
			t.Errorf("its end was announced as %q", line)
		}
	}
}

// TestTheHuntedAreTold: as the government begins to pay for tips, the agents
// it is hostile to are told that it is them, and nobody else is.
func TestTheHuntedAreTold(t *testing.T) {
	env, e, now, players, out := eventSetup(t, "calm", "wanted")
	ctx := context.Background()
	favour(t, env, players[1].AccountID, store.Repute{Factions: map[string]int{"GOVERNMENT": -40}})
	during(t, env, now, "", "")
	e.tick(ctx, Tick, env.Now())
	during(t, env, now, EventManhunt, "")
	e.tick(ctx, Tick, env.Now())
	const text = "Government is hostile to you: you are one of them."
	if alerted(out, players[0].AccountID, text) || !alerted(out, players[1].AccountID, text) {
		t.Errorf("told the calm one:\n%s\nand the wanted one:\n%s", alertTexts(out, players[0].AccountID), alertTexts(out, players[1].AccountID))
	}
}

// TestLookingAtAServerSaysWhatIsGoingOnThere: a probe, a login and the list of
// servers say what is going on at a server beside what it is.
func TestLookingAtAServerSaysWhatIsGoingOnThere(t *testing.T) {
	env, e, now, players, out := eventSetup(t)
	ctx := context.Background()
	p := players[0]
	fort, _ := env.World.ServerByID("fort-main")
	ev := during(t, env, now, EventUpdate, "fort")
	until := FormatWorldTime(ev.End)

	if got := say(t, env, p, ctx, "servers"); !strings.Contains(got, "not probed — security +1") {
		t.Errorf("`servers` says:\n%s", got)
	}
	if got := say(t, env, p, ctx, "connect "+fort.IP.String()); !strings.Contains(got, "  Security update until "+until+": traces run and programs work as if it were one level stronger.") {
		t.Errorf("a login says:\n%s", got)
	}
	say(t, env, p, ctx, "disconnect")
	say(t, env, p, ctx, "probe "+fort.IP.String())
	tickFor(env, e, now, ProbeTime+2*Tick)
	if want := "  Security update until " + until + ": traces run and programs work as on security 3."; !alerted(out, p.AccountID, want) {
		t.Errorf("a probe does not say %q:\n%s", want, alertTexts(out, p.AccountID))
	}
	during(t, env, now, "", "")
	if got := say(t, env, p, ctx, "servers"); strings.Contains(got, "security +1") {
		t.Errorf("once it is over `servers` says:\n%s", got)
	}
}
