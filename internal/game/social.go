// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Social engineering. The staff a server lists can be worked on for its
// password instead of breaking it: `social` names them with the chance each
// approach has, `social analyze` finds what somebody is like and what they
// fall for, and a phishing e-mail or a pretext call tries them, once the
// layers in front of the password are open. The dice of each try are fixed
// by the run and the try's number. A success opens the password as if it
// were broken; a failure costs what the person is like: nothing for the
// gullible, a line in the log and a day's silence for the cautious, and for
// the paranoid a report that cuts the connection, so that the walk back
// begins at once.

// The approaches a try takes: a phishing e-mail, and a pretext call.
const (
	approachPhish   = "phish"
	approachPretext = "pretext"
)

// ErrSocialBusy says the player is on to somebody already on this
// connection: one analysis or try at a time.
var ErrSocialBusy = errors.New("social engineering already at work")

// socialWork is social engineering at work on a connection: a look into
// somebody, or a try at them whose outcome was decided when it began.
type socialWork struct {
	person   world.Person
	approach string // empty for a look into them
	success  bool
}

// weakNames are the weak points as the game names them.
var weakNames = map[string]string{
	"curious": "curious", "trusts_it": "trusts IT", "overworked": "overworked", "new": "new", "talkative": "talkative",
}

// socialChance is the chance, in points of percent, that somebody falls for
// an approach: from what they are like and what they fall for, more once the
// run has looked into them, less for every try before.
func socialChance(p world.Person, approach string, analyzed bool, tries int) int {
	chance := SocialBase[p.Personality]
	for _, w := range p.Weak {
		if approach == approachPhish {
			chance += SocialWeak[w][0]
		} else {
			chance += SocialWeak[w][1]
		}
	}
	if analyzed {
		chance += SocialAnalysisBonus
	}
	chance -= SocialTryPenalty * tries
	return min(max(chance, SocialChanceFloor), SocialChanceCeiling)
}

// socialRoll is the dice of a try, from 0 to 99: fixed by the run, the
// server, the person and the try's number, so that nothing rolls again.
func socialRoll(runID int64, server, person string, try int) int {
	h := fnv.New64a()
	h.Write([]byte(server + "\x00" + strings.ToLower(person)))
	return rand.New(rand.NewPCG(uint64(runID), h.Sum64()+uint64(try))).IntN(100)
}

// drawnPerson is somebody as a run meets them: what they are like and fall
// for, drawn with the run's own dice and leaning on what the world's data
// says of them — their written personality half the time, either of the
// other two a quarter, and one to three weak points, the written ones twice
// as likely as the rest. The same run always meets the same person.
func drawnPerson(runID int64, server string, p world.Person) world.Person {
	h := fnv.New64a()
	h.Write([]byte(server + "\x00" + strings.ToLower(p.Name) + "\x00who"))
	dice := rand.New(rand.NewPCG(uint64(runID), h.Sum64()))
	others := slices.DeleteFunc([]string{world.Gullible, world.Cautious, world.Paranoid}, func(s string) bool { return s == p.Personality })
	if r := dice.IntN(4); r >= 2 {
		p.Personality = others[r-2]
	}
	pool := world.WeakPoints()
	weight := func(w string) int {
		if slices.Contains(p.Weak, w) {
			return 2
		}
		return 1
	}
	var weak []string
	for range 1 + dice.IntN(3) {
		total := 0
		for _, w := range pool {
			total += weight(w)
		}
		r := dice.IntN(total)
		for i, w := range pool {
			if r -= weight(w); r < 0 {
				weak = append(weak, w)
				pool = slices.Delete(pool, i, i+1)
				break
			}
		}
	}
	p.Weak = weak
	return p
}

// staffOf are the people of a server who can be worked on.
func staffOf(s *world.Server) []world.Person {
	var out []world.Person
	for _, p := range s.People {
		if p.Personality != "" {
			out = append(out, p)
		}
	}
	return out
}

// socialOn is what the run has made of a server's staff, by name in lower
// case.
func (e *Env) socialOn(ctx context.Context, run *store.Run, s *world.Server) (map[string]store.Social, error) {
	all, err := e.Store.SocialOf(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	out := map[string]store.Social{}
	for _, o := range all {
		if o.Server == s.ID {
			out[strings.ToLower(o.Person)] = o
		}
	}
	return out, nil
}

// weakText are somebody's weak points as the game names them.
func weakText(p world.Person) string {
	names := make([]string, 0, len(p.Weak))
	for _, w := range p.Weak {
		names = append(names, weakNames[w])
	}
	return strings.Join(names, ", ")
}

// staffLines are a server's staff as `social` lists them: each person, and
// once the run has looked into them, what they are like and fall for and the
// chance each approach has now.
func staffLines(run *store.Run, s *world.Server, staff []world.Person, known map[string]store.Social) []Line {
	var rows [][]string
	var silent []Line
	for _, p := range staff {
		o := known[strings.ToLower(p.Name)]
		row := []string{p.Name, p.Role, "?", "?", "?", "?"}
		if o.Analyzed {
			p = drawnPerson(run.ID, s.ID, p)
			row = []string{p.Name, p.Role, p.Personality, weakText(p),
				fmt.Sprintf("%d%%", socialChance(p, approachPhish, true, o.Tries)),
				fmt.Sprintf("%d%%", socialChance(p, approachPretext, true, o.Tries))}
		}
		rows = append(rows, row)
		if left := o.SilentUntil - run.ExposureSeconds; left > 0 {
			silent = append(silent, Line{Text: fmt.Sprintf("  %s will not talk to you for %s of play.", p.Name, FormatGameDuration(left)), Kind: KindDim})
		}
	}
	lines := tableLines([]string{"NAME", "ROLE", "PERSONALITY", "WEAK POINTS", "PHISH", "PRETEXT"}, KindHead, rows)
	lines = append(lines, silent...)
	return append(lines, Line{
		Text: "  `social analyze <name>` finds what somebody is like this time, and their chances; `social phish <name>` or `social pretext <name>` tries them for the password.",
		Kind: KindDim,
	})
}

// StaffView is somebody on the server the player may work on, as the panel
// shows them.
type StaffView struct {
	Name string `json:"name"`
	Role string `json:"role"`
	// Analyzed says the run has looked into them: Personality and Weak are
	// what the look found, and Phish and Pretext the chance each approach
	// has now, in points of percent — all of them empty before.
	Analyzed    bool     `json:"analyzed"`
	Personality string   `json:"personality,omitempty"`
	Weak        []string `json:"weak,omitempty"`
	Phish       int      `json:"phish,omitempty"`
	Pretext     int      `json:"pretext,omitempty"`
	// Silent is how long they will not talk to the player, in the game's
	// time; empty when they will.
	Silent string `json:"silent,omitempty"`
}

// staffView is a server's staff as the panel shows them, as `social` lists
// them.
func (e *Env) staffView(ctx context.Context, run *store.Run, s *world.Server) ([]StaffView, error) {
	staff := staffOf(s)
	if len(staff) == 0 {
		return nil, nil
	}
	known, err := e.socialOn(ctx, run, s)
	if err != nil {
		return nil, err
	}
	out := make([]StaffView, 0, len(staff))
	for _, p := range staff {
		o := known[strings.ToLower(p.Name)]
		v := StaffView{Name: p.Name, Role: p.Role, Analyzed: o.Analyzed}
		if o.Analyzed {
			p = drawnPerson(run.ID, s.ID, p)
			v.Personality, v.Phish, v.Pretext = p.Personality,
				socialChance(p, approachPhish, true, o.Tries), socialChance(p, approachPretext, true, o.Tries)
			for _, w := range p.Weak {
				v.Weak = append(v.Weak, weakNames[w])
			}
		}
		if left := o.SilentUntil - run.ExposureSeconds; left > 0 {
			v.Silent = FormatGameDuration(left)
		}
		out = append(out, v)
	}
	return out, nil
}

// social works on the staff of the server the player is on.
func (e *Env) social(ctx context.Context, c cmd) (Result, error) {
	if c.conn.State != StateConnected {
		return errorResult("The connection is still coming up."), nil
	}
	target := c.conn.Target
	staff := staffOf(target)
	if len(staff) == 0 {
		return errorResult(fmt.Sprintf("Nobody on %s is there to be worked on.", target.Name)), nil
	}
	known, err := e.socialOn(ctx, c.run, target)
	if err != nil {
		return Result{}, err
	}
	if len(c.args) == 0 {
		return Result{Lines: staffLines(c.run, target, staff, known)}, nil
	}
	verb, name := strings.ToLower(c.args[0]), strings.Join(c.args[1:], " ")
	if (verb != "analyze" && verb != approachPhish && verb != approachPretext) || name == "" {
		return errorResult("Usage: social, social analyze <name>, social phish <name> or social pretext <name>"), nil
	}
	i := slices.IndexFunc(staff, func(p world.Person) bool { return strings.EqualFold(p.Name, name) })
	if i < 0 {
		return errorResult(fmt.Sprintf("Nobody called %s works on %s. `social` lists the staff.", name, target.Name)), nil
	}
	p := drawnPerson(c.run.ID, target.ID, staff[i])
	o := known[strings.ToLower(p.Name)]
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}

	if verb == "analyze" {
		if o.Analyzed {
			return Result{Lines: []Line{profileLine(p, o)}}, nil
		}
		started, err := live.StartSocial(c.p.AccountID, c.run, socialWork{person: p})
		if refused, ok := socialRefusal(c, err); ok {
			return refused, nil
		}
		return Result{Lines: []Line{{
			Text: fmt.Sprintf("Looking into %s: what they post, who they talk to — about %.1f s.", p.Name, started.work/float64(c.run.Gateway.CPUMHz)),
			Kind: KindOK,
		}}}, nil
	}

	switch {
	case o.SilentUntil > c.run.ExposureSeconds:
		return errorResult(fmt.Sprintf("%s will not talk to you: try again in %s of play.",
			p.Name, FormatGameDuration(o.SilentUntil-c.run.ExposureSeconds))), nil
	case c.conn.Root:
		return errorResult("You hold root here already."), nil
	}
	switch next := c.conn.nextLayer(); next {
	case LayerPassword:
	case "", LayerKey:
		return errorResult("The password is open already."), nil
	default:
		return errorResult(fmt.Sprintf("The %s stands in the way still: open it first.", next)), nil
	}
	chance := socialChance(p, verb, o.Analyzed, o.Tries)
	success := socialRoll(c.run.ID, target.ID, p.Name, o.Tries) < chance
	started, err := live.StartSocial(c.p.AccountID, c.run, socialWork{person: p, approach: verb, success: success})
	if refused, ok := socialRefusal(c, err); ok {
		return refused, nil
	}
	if _, err := e.Store.Try(ctx, c.run.ID, target.ID, p.Name); err != nil {
		return Result{}, err
	}
	what := fmt.Sprintf("An e-mail to %s that should not be opened: %d%% that it is", p.Name, chance)
	if verb == approachPretext {
		what = fmt.Sprintf("A call to %s as somebody they would trust: %d%% that they believe it", p.Name, chance)
	}
	return Result{Lines: []Line{{
		Text: fmt.Sprintf("%s — about %.1f s.", what, started.work/float64(c.run.Gateway.CPUMHz)), Kind: KindOK,
	}}}, nil
}

// socialRefusal is what the player is told when social engineering cannot
// start, and whether it could not.
func socialRefusal(c cmd, err error) (Result, bool) {
	switch {
	case err == nil:
		return Result{}, false
	case errors.Is(err, ErrSocialBusy):
		return errorResult("You are on to somebody already. Wait for it."), true
	case errors.Is(err, ErrTooManyTools):
		return errorResult(fmt.Sprintf("Only %d program(s) fit in this gateway's memory at once.", maxParallel(c.run.Gateway))), true
	}
	return errorResult("You are not connected to anything. Type `connect <ip>`."), true
}

// profileLine is what a look into somebody found, and the chance each
// approach has now.
func profileLine(p world.Person, o store.Social) Line {
	return Line{
		Text: fmt.Sprintf("%s is %s; weak points: %s. Phishing %d%%, a pretext call %d%%.",
			p.Name, p.Personality, weakText(p),
			socialChance(p, approachPhish, true, o.Tries), socialChance(p, approachPretext, true, o.Tries)),
		Kind: KindOK,
	}
}

// StartSocial sets social engineering to work on the connection, as a
// program would be, sharing the processor with what else is at work: one at
// a time. Nothing of it shows how a try will end.
func (e *Engine) StartSocial(account int64, run *store.Run, w socialWork) (*running, error) {
	e.mu.Lock()
	r := e.live[account]
	if r == nil || r.conn == nil {
		e.mu.Unlock()
		return nil, ErrNoConnection
	}
	conn := r.conn
	switch {
	case slices.ContainsFunc(conn.tools, func(t *running) bool { return t.social != nil }):
		e.mu.Unlock()
		return nil, ErrSocialBusy
	case len(conn.tools) >= maxParallel(run.Gateway):
		e.mu.Unlock()
		return nil, ErrTooManyTools
	}
	tool := &running{Software: "social", Name: "looking into " + w.person.Name, work: SocialAnalysisWork, social: &w}
	switch w.approach {
	case approachPhish:
		tool.Name, tool.work = "phishing "+w.person.Name, SocialTryWork
	case approachPretext:
		tool.Name, tool.work = "calling "+w.person.Name, SocialTryWork
	}
	conn.tools = append(conn.tools, tool)
	conn.reported = e.env.Now()
	view := conn.viewWithCPU(conn.cpuMHz)
	started := *tool
	e.mu.Unlock()

	e.out.Publish(account, DeltaConnection, ConnectionDelta{Connection: view})
	return &started, nil
}

// reportedBy is the paranoid person among what finished on a connection who
// saw through a try, and reports it; empty when nobody does.
func reportedBy(finished []*running) string {
	for _, t := range finished {
		if s := t.social; s != nil && s.approach != "" && !s.success && s.person.Personality == world.Paranoid {
			return s.person.Name
		}
	}
	return ""
}

// socialDone settles social engineering that finished, and reports whether
// it won the password, which is then written down as any password broken
// is. A look into somebody is written down and told; a failed try costs
// what the person is like.
func (e *Engine) socialDone(ctx context.Context, f finishedTool) bool {
	w := f.tool.social
	tell := func(text, kind string) {
		e.out.Publish(f.account, DeltaAlert, AlertDelta{Text: text, Kind: kind})
	}
	if w.approach == "" {
		if err := e.env.Store.Analyze(ctx, f.runID, f.server, w.person.Name); err != nil {
			if ctx.Err() == nil {
				e.log.Error("write down a look into somebody", "run", f.runID, "err", err)
			}
			return false
		}
		run, err := e.env.Store.ActiveRun(ctx, f.account)
		if err != nil || run == nil {
			return false
		}
		s, _ := e.env.World.ServerByID(f.server)
		known, err := e.env.socialOn(ctx, run, s)
		if err != nil {
			return false
		}
		tell(profileLine(w.person, known[strings.ToLower(w.person.Name)]).Text, KindOK)
		e.publishRun(ctx, f.account)
		return false
	}
	if w.success {
		tell(fmt.Sprintf("%s gave you the password.", w.person.Name), KindOK)
		return true
	}
	switch w.person.Personality {
	case world.Gullible:
		tell(fmt.Sprintf("%s did not fall for it. Every try makes the next less likely.", w.person.Name), KindError)
		return false
	case world.Cautious:
		tell(fmt.Sprintf("%s saw through it, and will not talk to you for a day of play. It is in the log.", w.person.Name), KindError)
	default:
		tell("It is in the log, and the walk back has begun.", KindError)
	}
	if err := e.env.Store.AddLogs(ctx, f.runID, []store.LogEntry{{
		Server: f.server, HopIndex: 0, WorldTime: e.env.Clock.Now(f.at),
		Action: ActionSocial, SourceIP: f.source, Severity: severityOf(ActionSocial, false),
	}}); err != nil && ctx.Err() == nil {
		e.log.Error("write down a try seen through", "run", f.runID, "err", err)
	}
	if run, err := e.env.Store.ActiveRun(ctx, f.account); err == nil && run != nil {
		if err := e.env.Store.Silence(ctx, f.runID, f.server, w.person.Name, run.ExposureSeconds+SocialSilence); err != nil && ctx.Err() == nil {
			e.log.Error("write down a silence", "run", f.runID, "err", err)
		}
	}
	e.publishRun(ctx, f.account)
	return false
}
