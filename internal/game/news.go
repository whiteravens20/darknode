// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// The news. It is the same for every player: what is going on in the world,
// what is over, and the break-ins organisations noticed. A break-in is news
// when something loud was done, never with a name to it. The organisation is
// then on its guard for a day of play, against the agent who did it alone.

// headlines are what the news makes of an offence. It does not know that
// evidence found somewhere was planted there.
var headlines = map[string]string{
	"break-in":            "A break-in at %s.",
	"data theft":          "Data stolen from %s.",
	"falsifying records":  "Records falsified at %s.",
	"planting evidence":   "A break-in at %s.",
	"destruction of data": "Data destroyed at %s.",
	"sabotage":            "Sabotage at %s.",
	"fraud":               "Fraud at %s.",
}

// NewsView is the news as every player reads it.
type NewsView struct {
	// Now is what is going on, what ends first at the top.
	Now []EventView `json:"now"`
	// Earlier is what has been, the newest first.
	Earlier []HeadlineView `json:"earlier"`
}

// EventView is something going on in the world.
type EventView struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Text  string `json:"text"`
	// Until is when it ends, on the game's clock.
	Until time.Time `json:"until"`
	// Server is the server somebody pays for root on: its address is in the
	// news. Null for anything else.
	Server *ServerView `json:"server"`
}

// HeadlineView is a line of the news about what has been.
type HeadlineView struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// RunNewsView is what the news means for one run.
type RunNewsView struct {
	// Notes say what something going on is to the run, where there is
	// anything to say.
	Notes []EventNoteView `json:"notes"`
	// Guards are the organisations on their guard against the run.
	Guards []GuardView `json:"guards"`
}

// EventNoteView is what an event is to a run. Kind colours it as a line of
// the terminal is coloured.
type EventNoteView struct {
	Event int64  `json:"event"`
	Text  string `json:"text"`
	Kind  string `json:"kind"`
}

// GuardView is an organisation on its guard against the run: what that comes
// to, and how much longer it lasts, in the game's time.
type GuardView struct {
	Org  string `json:"org"`
	Text string `json:"text"`
	Left string `json:"left"`
}

// MarkView is something going on at a server the run knows: the few words the
// map writes beside its name, and the whole of it.
type MarkView struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Text  string `json:"text"`
}

// markGuard is the kind of mark an organisation's guard leaves on its
// servers. Every other mark is of its event's kind.
const markGuard = "GUARD"

// NewsDelta is the news after something in it changed.
type NewsDelta struct {
	Seq  uint64   `json:"seq"`
	News NewsView `json:"news"`
}

// WithSeq returns a copy of the delta numbered seq.
func (d NewsDelta) WithSeq(seq uint64) Delta { d.Seq = seq; return d }

// newsView is the news as it stands now.
func (e *Env) newsView(ctx context.Context) (NewsView, error) {
	now := e.Clock.Now(e.Now()).UTC()
	v := NewsView{Now: []EventView{}, Earlier: []HeadlineView{}}
	for _, ev := range e.goingOn() {
		view := EventView{ID: ev.ID, Kind: ev.Kind, Title: ev.title(), Text: ev.text(), Until: ev.End}
		if ev.Kind == EventBounty {
			server := serverView(ev.Server)
			view.Server = &server
		}
		v.Now = append(v.Now, view)
	}
	since := now.Add(-NewsKept)
	written, err := e.Store.Headlines(ctx, since, NewsShown)
	if err != nil {
		return v, err
	}
	for _, h := range written {
		s, ok := e.World.ServerByID(h.Server)
		if !ok {
			continue // a server the catalogue has dropped since
		}
		v.Earlier = append(v.Earlier, HeadlineView{At: h.At.UTC(), Text: fmt.Sprintf(headlines[h.Offence], s.Org.Name)})
	}
	for _, ev := range e.Schedule.Over(since, now) {
		v.Earlier = append(v.Earlier, HeadlineView{At: ev.End, Text: ev.after()})
	}
	slices.SortStableFunc(v.Earlier, func(a, b HeadlineView) int { return b.At.Compare(a.At) })
	v.Earlier = v.Earlier[:min(len(v.Earlier), NewsShown)]
	return v, nil
}

// goingOn is what is going on in the world now, what ends first at the top.
func (e *Env) goingOn() []Event {
	events := e.events()
	slices.SortStableFunc(events, func(a, b Event) int { return a.End.Compare(b.End) })
	return events
}

// runNews is what the news means for the run, with the events whose bounty it
// was paid.
func (e *Env) runNews(run *store.Run, paid map[int64]bool) RunNewsView {
	v := RunNewsView{Notes: []EventNoteView{}, Guards: []GuardView{}}
	for _, ev := range e.goingOn() {
		note := EventNoteView{Event: ev.ID}
		switch {
		case ev.Kind == EventBounty && paid[ev.ID]:
			note.Text, note.Kind = "Paid to you.", KindOK
		case ev.Kind == EventBounty && holdsRoot(run, ev.Server.ID):
			note.Text, note.Kind = "You hold root there: connect to it to be paid.", KindOK
		case ev.Kind == EventManhunt && hunted([]Event{ev}, run):
			note.Text, note.Kind = "Government is hostile to you: you are one of them.", KindError
		case ev.Kind == EventManhunt:
			note.Text, note.Kind = "Government is not hostile to you: you are not one of them.", KindDim
		default:
			continue
		}
		v.Notes = append(v.Notes, note)
	}
	for _, org := range e.World.Orgs {
		if left := guardLeft(run, org); left > 0 {
			v.Guards = append(v.Guards, GuardView{Org: org.Name, Text: guardPaceText, Left: FormatGameDuration(left)})
		}
	}
	return v
}

// bountiesPaid are the events whose bounty the run was paid, read only while
// there is one to be paid.
func (e *Env) bountiesPaid(ctx context.Context, run *store.Run) (map[int64]bool, error) {
	if !slices.ContainsFunc(e.events(), func(ev Event) bool { return ev.Kind == EventBounty }) {
		return nil, nil
	}
	return e.Store.BountiesPaid(ctx, run.ID)
}

// marksOf is what is going on at a server the run knows. What a probe would
// have to find out is left for it: until then the mark says what the news
// does.
func marksOf(events []Event, run *store.Run, paid map[int64]bool, s *world.Server, probed bool) []MarkView {
	var out []MarkView
	if ev, ok := about(events, EventUpdate, s); ok && !s.Type().Public() {
		as := "as if it were one level stronger"
		if probed {
			as = fmt.Sprintf("as on security %d", s.Security+1)
		}
		out = append(out, MarkView{Kind: ev.Kind, Label: "security +1",
			Text: fmt.Sprintf("Security update until %s: traces run and programs work %s.", FormatWorldTime(ev.End), as)})
	}
	if ev, ok := about(events, EventMonitoring, s); ok && (s.Monitor || !probed) {
		out = append(out, MarkView{Kind: ev.Kind, Label: "monitoring down",
			Text: fmt.Sprintf("The monitoring here is down until %s.", FormatWorldTime(ev.End))})
	}
	if ev, ok := about(events, EventBounty, s); ok && !paid[ev.ID] {
		out = append(out, MarkView{Kind: ev.Kind, Label: dollars(ev.Reward),
			Text: fmt.Sprintf("Somebody pays %s for root here, until %s.", dollars(ev.Reward), FormatWorldTime(ev.End))})
	}
	if left := guardLeft(run, s.Org); left > 0 {
		out = append(out, MarkView{Kind: markGuard, Label: "on guard",
			Text: fmt.Sprintf("On guard against you for %s of play yet: a trace here runs %.0f%% faster.", FormatGameDuration(left), (GuardPace-1)*100)})
	}
	return out
}

// marksAt are the lines a player reads about what is going on at a server they
// have just looked at.
func (e *Env) marksAt(ctx context.Context, run *store.Run, s *world.Server) ([]Line, error) {
	paid, err := e.bountiesPaid(ctx, run)
	if err != nil {
		return nil, err
	}
	probed := slices.ContainsFunc(run.Known, func(k store.Known) bool { return k.Server == s.ID && k.Probed })
	var out []Line
	for _, m := range marksOf(e.events(), run, paid, s, probed) {
		out = append(out, Line{Text: "  " + m.Text, Kind: KindDim})
	}
	return out, nil
}

// guardLeft is how much longer an organisation is on its guard against the
// run, in seconds of play, 0 when it is not.
func guardLeft(run *store.Run, org *world.Org) int64 {
	var left int64
	for _, s := range org.Servers {
		if at, ok := run.Noticed[s.ID]; ok {
			left = max(left, at+GuardLasts-run.ExposureSeconds)
		}
	}
	return left
}

// guardPaceText is what an organisation's guard comes to for the agent it is
// against.
var guardPaceText = fmt.Sprintf("A trace there runs %.0f%% faster on you.", (GuardPace-1)*100)

// guardText says that an organisation is on its guard against the agent, why,
// and what that comes to.
func guardText(org *world.Org) string {
	return org.Name + " noticed what you did there, and is on its guard against you. " + guardPaceText
}

// newsCmd prints the news, and what it means for the player's run when they
// have one.
func (e *Env) newsCmd(ctx context.Context, c cmd) (Result, error) {
	news, err := e.newsView(ctx)
	if err != nil {
		return Result{}, err
	}
	run, err := e.Store.ActiveRun(ctx, c.p.AccountID)
	if err != nil {
		return Result{}, err
	}
	var own RunNewsView
	if run != nil {
		paid, err := e.bountiesPaid(ctx, run)
		if err != nil {
			return Result{}, err
		}
		own = e.runNews(run, paid)
	}
	now := e.Clock.Now(e.Now())
	lines := []Line{{Text: "NOW", Kind: KindHead}}
	for _, ev := range news.Now {
		lines = append(lines, Line{Text: fmt.Sprintf("  %s, until %s, %s left", ev.Title, FormatWorldTime(ev.Until),
			FormatGameDuration(Event{End: ev.Until}.left(now)))},
			Line{Text: "    " + ev.Text, Kind: KindDim})
		for _, note := range own.Notes {
			if note.Event == ev.ID {
				lines = append(lines, Line{Text: "    " + note.Text, Kind: note.Kind})
			}
		}
	}
	for _, g := range own.Guards {
		lines = append(lines, Line{Text: fmt.Sprintf("  %s, on guard against you, %s of play left", g.Org, g.Left)},
			Line{Text: "    " + g.Text, Kind: KindDim})
	}
	if len(lines) == 1 {
		lines = append(lines, Line{Text: "  Nothing out of the ordinary is going on.", Kind: KindDim})
	}
	lines = append(lines, Line{Text: "EARLIER", Kind: KindHead})
	if len(news.Earlier) == 0 {
		lines = append(lines, Line{Text: "  No news.", Kind: KindDim})
	}
	for _, h := range news.Earlier {
		lines = append(lines, Line{Text: fmt.Sprintf("  %s  %s", FormatWorldTime(h.At), h.Text)})
	}
	return Result{Lines: lines}, nil
}

// notice is an organisation noticing what a visit left behind. Something loud
// done there since the last time it noticed anything is news, and puts it on
// its guard against the run; nothing new, or nothing loud, is neither.
func (e *Env) notice(ctx context.Context, in *store.Investigation, run *store.Run, target *world.Server, lines []store.LogEntry) (*store.Headline, error) {
	upTo, err := e.Store.NoticedUpTo(ctx, run.ID, target.ID)
	if err != nil {
		return nil, err
	}
	fresh := slices.DeleteFunc(slices.Clone(lines), func(l store.LogEntry) bool { return l.ID <= upTo })
	if weightOf(target, fresh) < LoudAct {
		return nil, nil
	}
	at := run.ExposureSeconds
	in.Noticed = &at
	return &store.Headline{At: e.Clock.Now(e.Now()).UTC(), Server: target.ID, Offence: offenceOf(fresh)}, nil
}

// noteNews gives the run the addresses that are in the news, which everybody
// can read.
func (e *Env) noteNews(ctx context.Context, run *store.Run) error {
	for _, s := range e.inTheNews() {
		if !run.Knows(s.ID) {
			if err := e.Store.LearnServer(ctx, run.ID, s.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// inTheNews are the servers whose addresses are in the news.
func (e *Env) inTheNews() []*world.Server {
	var out []*world.Server
	for _, ev := range e.events() {
		if ev.Kind == EventBounty {
			out = append(out, ev.Server)
		}
	}
	return out
}

// CatchUp brings the player's run up to what time has done to the world since
// it last looked: the addresses in the news are noted, and the board is dealt
// again.
func (e *Env) CatchUp(ctx context.Context, account int64) error {
	run, err := e.Store.ActiveRun(ctx, account)
	if err != nil || run == nil {
		return err
	}
	if err := e.noteNews(ctx, run); err != nil {
		return err
	}
	return e.RefreshBoard(ctx, account)
}

// collectBounty pays the run what somebody offers for root on a server it is
// root on now, unless it was paid already, and says so; nothing where nobody
// offers anything.
func (e *Env) collectBounty(ctx context.Context, runID int64, server string) (string, error) {
	s, ok := e.World.ServerByID(server)
	if !ok {
		return "", nil
	}
	ev, ok := about(e.events(), EventBounty, s)
	if !ok {
		return "", nil
	}
	paid, err := e.Store.PayBounty(ctx, runID, ev.ID, ev.Reward, e.Now())
	if err != nil || !paid {
		return "", err
	}
	return fmt.Sprintf("Bounty: %s for root on %s is in your account.", dollars(ev.Reward), s.Name), nil
}

// publishNews sends the news to every browser.
func (e *Engine) publishNews(ctx context.Context) {
	news, err := e.env.newsView(ctx)
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("read the news", "err", err)
		}
		return
	}
	e.out.Broadcast(DeltaNews, NewsDelta{News: news})
}

// eventsTurned reports the world events that have begun since the loop last
// looked, and whether any has begun or ended. The first look only takes note
// of what is going on.
func (e *Engine) eventsTurned(now time.Time) (begun []Event, changed bool) {
	events := e.env.Schedule.At(e.env.Clock.Now(now))
	e.mu.Lock()
	defer e.mu.Unlock()
	was := e.happening
	e.happening = make(map[int64]bool, len(events))
	for _, ev := range events {
		e.happening[ev.ID] = true
	}
	if was == nil {
		return nil, false
	}
	for _, ev := range events {
		if !was[ev.ID] {
			begun = append(begun, ev)
		}
	}
	changed = len(begun) > 0
	for id := range was {
		changed = changed || !e.happening[id]
	}
	return begun, changed
}

// worldMoved tells everybody what has begun, and sends out what it changed:
// the news, and the runs of everybody online, with the servers they know, the
// board and the rest as they stand now.
func (e *Engine) worldMoved(ctx context.Context, begun []Event) {
	for _, ev := range begun {
		e.out.Broadcast(DeltaAlert, AlertDelta{
			Text: fmt.Sprintf("News: %s Until %s.", ev.text(), FormatWorldTime(ev.End)),
		})
	}
	e.publishNews(ctx)
	for _, account := range e.online() {
		run, err := e.env.Store.ActiveRun(ctx, account)
		if err != nil || run == nil {
			if err != nil && ctx.Err() == nil {
				e.log.Error("read a run the world moved under", "account", account, "err", err)
			}
			continue
		}
		if hunted(begun, run) {
			e.out.Publish(account, DeltaAlert, AlertDelta{
				Text: "Government is hostile to you: you are one of them.", Kind: KindError,
			})
		}
		// Somebody at work there as root already is paid where they stand.
		if conn := e.Connection(account); conn != nil && conn.Root {
			e.payBounty(ctx, account, run.ID, conn.Target.ID)
		}
		e.refresh(ctx, account)
	}
}

// payBounty pays the player what somebody offers for root on a server, and
// tells them.
func (e *Engine) payBounty(ctx context.Context, account, runID int64, server string) {
	text, err := e.env.collectBounty(ctx, runID, server)
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("pay a bounty", "run", runID, "server", server, "err", err)
		}
		return
	}
	if text != "" {
		e.out.Publish(account, DeltaAlert, AlertDelta{Text: text, Kind: KindOK})
	}
}
