// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Factions. Four factions keep a view of every agent, from -100 to +100: the
// corporations, the government, the underground and the universities. Work
// moves it. A contract done against an organisation of one kind costs the
// agent with its faction and pleases another, and a client with a faction
// thinks better of the agent who did its work. An entry on the agent's record
// costs them with the government.

// How far a faction's view of an agent has to go before it acts on it.
const (
	// HostileBelow is the view below which a faction is hostile.
	HostileBelow = -20
	// FriendlyAbove is the view above which a faction is friendly.
	FriendlyAbove = 20
	// AlliedAbove is the view above which a faction is allied.
	AlliedAbove = 50
	// ClientRegard is how much better a client with a faction thinks of the
	// agent who did its work.
	ClientRegard = 5
)

// factionOrder is the factions in the order the game names them.
var factionOrder = []world.Faction{world.FactionCorporate, world.FactionGovernment, world.FactionUnderground, world.FactionAcademic}

// factionNames are the factions as the game names them.
var factionNames = map[world.Faction]string{
	world.FactionCorporate:   "Corporate",
	world.FactionGovernment:  "Government",
	world.FactionUnderground: "Underground",
	world.FactionAcademic:    "Academic",
}

// relation is what a faction's view of an agent comes to.
type relation int

const (
	neutral relation = iota
	hostile
	friendly
	allied
)

// relationOf is what a view comes to.
func relationOf(view int) relation {
	switch {
	case view < HostileBelow:
		return hostile
	case view > AlliedAbove:
		return allied
	case view > FriendlyAbove:
		return friendly
	}
	return neutral
}

func (r relation) String() string {
	return [...]string{"neutral", "hostile", "friendly", "allied"}[r]
}

// targetMoves is what a contract done against a server of a kind does to how
// each faction sees the agent.
var targetMoves = map[world.ServerType]map[world.Faction]int{
	world.TypeCorporate:        {world.FactionCorporate: -3, world.FactionUnderground: 2},
	world.TypeGovernment:       {world.FactionGovernment: -5, world.FactionUnderground: 3},
	world.TypeSocialSecurity:   {world.FactionGovernment: -5, world.FactionUnderground: 3},
	world.TypeCriminalDatabase: {world.FactionGovernment: -5, world.FactionUnderground: 3},
	world.TypeUniversity:       {world.FactionAcademic: -3},
	world.TypeBank:             {world.FactionCorporate: -2, world.FactionGovernment: -2},
}

// contractMoves is what a contract done now does to how each faction sees the
// agent: by the kind of server it was against, and by its client's faction,
// twice over for a faction at war. A faction whose two moves cancel out is
// left out.
func (e *Env) contractMoves(m store.Mission) map[string]int {
	moves := map[string]int{}
	if s, ok := e.World.ServerByID(m.Target); ok {
		for f, move := range targetMoves[s.Type()] {
			moves[string(f)] += move
		}
	}
	if f := e.clientFaction(m.Client); f != world.FactionNone {
		moves[string(f)] += ClientRegard
	}
	maps.DeleteFunc(moves, func(_ string, move int) bool { return move == 0 })
	events := e.events()
	for f := range moves {
		if atWar(events, world.Faction(f)) {
			moves[f] *= 2
		}
	}
	return moves
}

// warText says which of the moves a contract made counted twice, for the
// factions at war now; empty when none did.
func (e *Env) warText(moves map[string]int) string {
	events := e.events()
	var names []string
	for _, f := range factionOrder {
		if moves[string(f)] != 0 && atWar(events, f) {
			names = append(names, factionNames[f])
		}
	}
	if len(names) == 0 {
		return ""
	}
	verb := "is"
	if len(names) > 1 {
		verb = "are"
	}
	return fmt.Sprintf("  %s %s at war, so that counted twice.", joinNames(names), verb)
}

// clientFaction is the faction of the organisation a client is, or none for
// a client of no faction, and for one who gave no name.
func (e *Env) clientFaction(client string) world.Faction {
	for _, org := range e.World.Orgs {
		if org.Name == client {
			return org.Faction
		}
	}
	return world.FactionNone
}

// How the government's view of an agent changes its own servers, by what the
// view comes to: how fast a trace runs there, against its own rate, and how
// long a break-in there takes to be noticed, in percent of the time it would.
// A neutral government changes neither.
var (
	stateTracePace = map[relation]float64{hostile: 1.3, friendly: 0.8, allied: 0.6}
	stateNotice    = map[relation]int64{hostile: 70, friendly: 120, allied: 140}
)

// statePace is how much faster than its own rate a trace runs on a server,
// by how the government sees the run: on the state's own servers alone.
func statePace(run *store.Run, s *world.Server) float64 {
	if pace, ok := stateTracePace[relationOf(viewOf(run, world.FactionGovernment))]; ok && s.Type().State() {
		return pace
	}
	return 1
}

// stateStart is how long a break-in at a server takes to be noticed, from
// the time it would take, by how the government sees the run: on the state's
// own servers alone, to the nearest exposure-minute.
func stateStart(run *store.Run, s *world.Server, start int64) int64 {
	if pct, ok := stateNotice[relationOf(viewOf(run, world.FactionGovernment))]; ok && s.Type().State() {
		return (start*pct + 50) / 100
	}
	return start
}

// What the factions do to the shop's prices, in percent: friendly or allied
// corporations take something off what is paid in clean money, hostile ones
// add to the whole price, and friendly or allied universities take something
// off their research paid clean — the better of the two discounts counts.
const (
	CorporateFriendlyOff = 10
	CorporateAlliedOff   = 20
	CorporateHostileMore = 10
	AcademicOff          = 20
)

// researchPrograms are the programs the universities count as their research.
var researchPrograms = map[string]bool{decrypter: true, probeTool: true}

// priced is a price as the factions make it.
type priced struct {
	store.Price
	// Clean is what it comes to paid in clean money alone, when a discount
	// makes that less than the list price; 0 otherwise.
	Clean int64
	// Why says what the factions did to it, a phrase for each.
	Why []string
}

// priceOf is what something the shop sells costs the run, from the
// catalogue's price: dearer when the corporations are hostile to the agent,
// cheaper paid in clean money when they are friendly or allied, and for the
// universities' research, cheaper paid clean when the universities are
// friendly or allied — whichever discount takes more off. An ally of the
// universities is given one research program, once a run: the next version
// up of one, which is what buying it without a version takes.
func priceOf(run *store.Run, list int64, research, next bool) priced {
	p := priced{Price: store.Price{List: list}}
	switch relationOf(viewOf(run, world.FactionCorporate)) {
	case hostile:
		p.List = (list*(100+CorporateHostileMore) + 99) / 100
		p.Why = append(p.Why, fmt.Sprintf("%d%% more: Corporate is hostile to you", CorporateHostileMore))
	case friendly:
		p.CleanOff = CorporateFriendlyOff
	case allied:
		p.CleanOff = CorporateAlliedOff
	}
	by := world.FactionCorporate
	if academic := relationOf(viewOf(run, world.FactionAcademic)); research && (academic == friendly || academic == allied) {
		if AcademicOff > p.CleanOff {
			p.CleanOff, by = AcademicOff, world.FactionAcademic
		}
		if academic == allied && !run.GiftTaken && next {
			p.Gift = true
			p.Why = append(p.Why, "free: the universities give an ally one research program, once")
		}
	}
	if p.CleanOff > 0 {
		p.Clean = p.List * int64(100-p.CleanOff) / 100
		p.Why = append(p.Why, fmt.Sprintf("%d%% off paid clean: %s is %s", p.CleanOff, factionNames[by], relationOf(viewOf(run, by))))
	}
	return p
}

// text is the price as a sentence says it.
func (p priced) text() string {
	switch {
	case p.Gift:
		return "nothing, as the universities' one gift"
	case p.Clean > 0:
		return fmt.Sprintf("$%s, or $%s paid clean", money(p.List), money(p.Clean))
	}
	return "$" + money(p.List)
}

// short is the price as the shop's table writes it.
func (p priced) short() string {
	switch {
	case p.Gift:
		return "free, as the one gift"
	case p.Clean > 0:
		return fmt.Sprintf("$%s ($%s clean)", money(p.List), money(p.Clean))
	}
	return "$" + money(p.List)
}

// FactionView is how a faction sees the agent, as the panel and `factions`
// show it: the standing, from -100 to +100, what it comes to, and what it
// does to the agent now, in a few words — empty for nothing.
type FactionView struct {
	Name     string `json:"name"`
	Standing int    `json:"standing"`
	Relation string `json:"relation"`
	Does     string `json:"does"`
}

// factionViews are the four factions as they see the run, in the order the
// game names them, with what is going on in the world.
func factionViews(events []Event, run *store.Run) []FactionView {
	out := make([]FactionView, 0, len(factionOrder))
	for _, f := range factionOrder {
		view := viewOf(run, f)
		r := relationOf(view)
		doing := does(run, f, r)
		if atWar(events, f) {
			if doing != "" {
				doing += "; "
			}
			doing += "at war, so a contract counts twice with it"
		}
		out = append(out, FactionView{Name: factionNames[f], Standing: view, Relation: r.String(), Does: doing})
	}
	return out
}

// does says what a faction that sees the run as it does does to the agent
// now: what it keeps from them, and what it changes for them.
func does(run *store.Run, f world.Faction, r relation) string {
	var parts []string
	if r == hostile {
		parts = append(parts, "no work from MEDIUM up")
	}
	switch f {
	case world.FactionCorporate:
		switch r {
		case hostile:
			parts = append(parts, fmt.Sprintf("the shop %d%% dearer", CorporateHostileMore))
		case friendly:
			parts = append(parts, fmt.Sprintf("%d%% off in the shop, paid clean", CorporateFriendlyOff))
		case allied:
			parts = append(parts, fmt.Sprintf("%d%% off in the shop, paid clean", CorporateAlliedOff))
		}
	case world.FactionGovernment:
		if pace, ok := stateTracePace[r]; ok {
			if pace > 1 {
				parts = append(parts, fmt.Sprintf("on its servers a trace runs %.0f%% faster, and a break-in is noticed sooner", (pace-1)*100))
			} else {
				parts = append(parts, fmt.Sprintf("on its servers a trace runs %.0f%% slower, and a break-in is noticed later", (1-pace)*100))
			}
		}
	case world.FactionAcademic:
		if r == friendly || r == allied {
			parts = append(parts, fmt.Sprintf("%d%% off Decrypter and AddressProbe, paid clean", AcademicOff))
		}
		if r == allied && !run.GiftTaken {
			parts = append(parts, "the next version of one of them free, once")
		}
	}
	return strings.Join(parts, "; ")
}

// factionsCmd says how each faction sees the agent, what it comes to, and
// what it does to them now.
func (e *Env) factionsCmd(_ context.Context, c cmd) (Result, error) {
	var rows [][]string
	for _, v := range factionViews(e.events(), c.run) {
		standing := fmt.Sprintf("%+d", v.Standing)
		if v.Standing == 0 {
			standing = "0"
		}
		doing := v.Does
		if doing == "" {
			doing = "—"
		}
		rows = append(rows, []string{v.Name, standing, v.Relation, doing})
	}
	out := Result{Lines: tableLines([]string{"FACTION", "STANDING", "", "WHAT IT DOES"}, KindHead, rows, 1)}
	out.Lines = append(out.Lines, Line{Text: fmt.Sprintf(
		"  Hostile below %d, friendly above %d, allied above %d. A contract done for a faction's client raises it; one against its organisations lowers it.",
		HostileBelow, FriendlyAbove, AlliedAbove), Kind: KindDim})
	return out, nil
}

// hostileTo is the factions hostile to the run, in the order the game names
// them.
func hostileTo(run *store.Run) []world.Faction {
	var out []world.Faction
	for _, f := range factionOrder {
		if relationOf(viewOf(run, f)) == hostile {
			out = append(out, f)
		}
	}
	return out
}

// joinNames joins names as a sentence lists them: "A", "A and B", "A, B and
// C".
func joinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// offersText is a number of offers kept from the agent, as a sentence says it.
func offersText(n int) string {
	if n == 1 {
		return "1 offer is"
	}
	return fmt.Sprintf("%d offers are", n)
}

// viewOf is how a faction sees the run.
func viewOf(run *store.Run, f world.Faction) int {
	return run.Factions[string(f)]
}

// movesText says, as a sentence, how the moves given change the views of the
// run as it stands, each kept within the bounds a view has; empty when none
// changes.
func movesText(run *store.Run, moves map[string]int) string {
	var parts []string
	for _, f := range factionOrder {
		before := viewOf(run, f)
		after := min(max(before+moves[string(f)], store.FactionMin), store.FactionMax)
		if after != before {
			parts = append(parts, fmt.Sprintf("%s %+d, to %d", factionNames[f], after-before, after))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Standing: " + strings.Join(parts, "; ") + "."
}
