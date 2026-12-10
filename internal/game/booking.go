// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// An agent's own record. Caught at a small offence — by the trace at the
// gateway, or by a walk that follows the logs home — an agent is not taken:
// the police book them, an entry on the record their records terminal keeps
// under the agent's name. An entry stands until it is cleared there and on
// the terminal's archive, as anybody's record is; while entries stand, what
// the agent takes on pays less, the best paid work from MEDIUM up goes to
// somebody cleaner, and the state's clients will not hire them at all. Each
// entry costs the agent reputation, and standing with the government, the
// moment it is written. The third entry is prison.
//
// Anything bigger — a server above SmallSecurity, or the state's own — ends
// the run as it always did, and a world with no police has nobody to book
// an agent. Nobody books an agent for the practice machine: there a catch
// costs the connection, and the lesson.

// catch is what being caught at a server comes to.
type catch int

const (
	// catchEnds ends the run.
	catchEnds catch = iota
	// catchBooks writes an entry on the agent's record; the run goes on.
	catchBooks
	// catchPractice costs the connection and nothing else.
	catchPractice
)

// catchAt is what being caught at a server comes to.
func (e *Env) catchAt(s *world.Server) catch {
	switch {
	case s.Type() == world.TypeDarkNodeTest:
		return catchPractice
	case e.World.Police != nil && s.Security <= SmallSecurity && !federal(s.Type()):
		return catchBooks
	}
	return catchEnds
}

// offences are what a record says was done, from the least to the worst, for
// acts that weigh the same.
var offences = []string{"break-in", "data theft", "falsifying records", "planting evidence", "destruction of data", "sabotage", "fraud"}

// offence is what an act is called on a record.
func offence(action string) string {
	switch action {
	case ActionCopy:
		return "data theft"
	case ActionEdit, ActionClear:
		return "falsifying records"
	case ActionPlant:
		return "planting evidence"
	case ActionDelete, ActionPurge:
		return "destruction of data"
	case ActionKill, ActionShutdown:
		return "sabotage"
	case ActionSocial, ActionTransfer:
		return "fraud"
	}
	return "break-in"
}

// offenceOf is what a visit is booked for: the heaviest of the acts its lines
// stand for, and of acts that weigh the same, the worse offence. Getting in is
// a break-in whatever else was done.
func offenceOf(lines []store.LogEntry) string {
	worst, weight := offences[0], -1
	for _, l := range lines {
		o := offence(l.Action)
		if l.Severity > weight || (l.Severity == weight && slices.Index(offences, o) > slices.Index(offences, worst)) {
			worst, weight = o, l.Severity
		}
	}
	return worst
}

// ownEntry is an entry of the agent's own record, and where it stands on the
// records terminal that keeps it and on its archive.
type ownEntry struct {
	store.Booking
	state recordState
}

// gone reports whether a record is cleared for good: on the server that keeps
// it, and on its backup before the backup put it back.
func (st recordState) gone() bool { return st.cleared && st.back == 0 }

// ownRecord is the agent's own record as the run stands: every entry, oldest
// first, and where each stands. A clearing covers only the entries written
// before it.
func (e *Env) ownRecord(ctx context.Context, run *store.Run) ([]ownEntry, error) {
	police := e.World.Police
	if police == nil {
		return nil, nil
	}
	bookings, err := e.Store.Bookings(ctx, run.ID)
	if err != nil || len(bookings) == 0 {
		return nil, err
	}
	clears, err := e.Store.RecordClears(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	out := make([]ownEntry, 0, len(bookings))
	for _, b := range bookings {
		out = append(out, ownEntry{Booking: b, state: recordSince(run, police, run.Agent, clears, b.Exposure)})
	}
	return out, nil
}

// standingOf counts the entries that stand: every one not cleared for good.
func standingOf(entries []ownEntry) int {
	n := 0
	for _, en := range entries {
		if !en.state.gone() {
			n++
		}
	}
	return n
}

// standingEntries is how many entries of the agent's own record stand.
func (e *Env) standingEntries(ctx context.Context, run *store.Run) (int, error) {
	entries, err := e.ownRecord(ctx, run)
	return standingOf(entries), err
}

// entryText is an entry as the record writes it: when, what was done, and
// where.
func (e *Env) entryText(b store.Booking) string {
	where := b.Server
	if s, ok := e.World.ServerByID(b.Server); ok {
		where = s.Org.Name
	}
	return fmt.Sprintf("%s %s at %s", b.Month, b.Offence, where)
}

// book writes an entry on the agent's own record for a small offence at a
// server — the worst of what the run's lines there stand for, up to the line
// given, or every line with 0 — gives the run the address of the records
// terminal that keeps it, and reports the entry and how many stand now.
func (e *Env) book(ctx context.Context, run *store.Run, s *world.Server, upTo int64) (store.Booking, int, error) {
	lines, err := e.Store.LogsOn(ctx, run.ID, s.ID)
	if err != nil {
		return store.Booking{}, 0, err
	}
	if upTo > 0 {
		lines = slices.DeleteFunc(lines, func(l store.LogEntry) bool { return l.ID > upTo })
	}
	b := store.Booking{Server: s.ID, Offence: offenceOf(lines), Month: e.Clock.Now(e.Now()).Format("2006-01")}
	if err := e.Store.Book(ctx, run.ID, b, store.Repute{
		Reputation: -EntryReputation,
		Factions:   map[string]int{string(world.FactionGovernment): -EntryGovernment},
	}); err != nil {
		return store.Booking{}, 0, err
	}
	if err := e.Store.LearnServer(ctx, run.ID, e.World.Police.ID); err != nil {
		return store.Booking{}, 0, err
	}
	n, err := e.standingEntries(ctx, run)
	return b, n, err
}

// EntryReputation is the reputation an entry costs the agent when it is
// written, and EntryGovernment what it costs them with the government.
// Neither comes back when the entry is cleared: the police knew.
const (
	EntryReputation = 5
	EntryGovernment = 5
)

// bookedLines are what the player is told of an entry the police wrote: what
// for, where the record is kept, what it cost the run as it stood before it,
// and what the entries that stand cost — or, with the third, that it is over.
func (e *Env) bookedLines(run *store.Run, b store.Booking, n int) []string {
	police := e.World.Police
	lines := []string{fmt.Sprintf("%s booked you: %s. Your record is kept at %s (%s).",
		police.Org.Name, e.entryText(b), police.Name, police.IP)}
	if n >= PrisonEntries {
		return append(lines, fmt.Sprintf("That is entry number %d on your record. %s came for you.", n, police.Org.Name))
	}
	if fall := entryFalls(run); fall != "" {
		lines = append(lines, fall)
	}
	stand, jobs, next := "One entry stands", "one of the best paid jobs goes", "at three they lock you up"
	if n > 1 {
		stand, jobs, next = fmt.Sprintf("%d entries stand", n), fmt.Sprintf("%d of the best paid jobs go", n), "one more and they lock you up"
	}
	return append(lines, fmt.Sprintf(
		"%s on your record: what you take on pays %d%% less, the state's clients will not hire you, and %s to somebody cleaner. Clear it at %s and on its archive; %s.",
		stand, n*BookedPayCut, jobs, police.Name, next))
}

// entryFalls says what an entry cost the agent's name, against the run as it
// stood before it: reputation, which never falls below nothing, and standing
// with the government, which never falls below FactionMin.
func entryFalls(run *store.Run) string {
	rep := min(max(run.Reputation, 0), EntryReputation)
	gov := run.Factions[string(world.FactionGovernment)]
	govFall := gov - max(gov-EntryGovernment, store.FactionMin)
	switch {
	case rep > 0 && govFall > 0:
		return fmt.Sprintf("Your reputation falls by %d, to %d, and your standing with the government by %d, to %d.",
			rep, run.Reputation-rep, govFall, gov-govFall)
	case rep > 0:
		return fmt.Sprintf("Your reputation falls by %d, to %d.", rep, run.Reputation-rep)
	case govFall > 0:
		return fmt.Sprintf("Your standing with the government falls by %d, to %d.", govFall, gov-govFall)
	}
	return ""
}

// paid is what a contract taken on now pays an agent with entries standing on
// their record.
func paid(reward int64, standing int) int64 {
	return reward * int64(100-BookedPayCut*standing) / 100
}

// hold is why an offer is kept from the agent, when it is.
type hold int

const (
	// offered is an offer nothing keeps from the agent.
	offered hold = iota
	// heldByFaction is one a faction hostile to the agent keeps from them.
	heldByFaction
	// heldByRecord is one the agent's record keeps from them.
	heldByRecord
)

// holds says, for each of the contracts given, whether it is an offer kept
// from the agent, and by what. A faction hostile to the agent gives them no
// work from MEDIUM up; the work below it is their way back into its favour.
// Then, with any entry standing on the agent's record, every offer a client
// of the state's makes is kept from them, and for each entry one of the best
// paid of what is left from MEDIUM up. Offers kept keep their places on the
// board, and are offered again the moment what keeps them is gone.
func (e *Env) holds(run *store.Run, missions []store.Mission, entries int) []hold {
	out := make([]hold, len(missions))
	var high []int
	for i, m := range missions {
		if m.State != store.MissionAvailable || e.lapsed(m) {
			continue // not on offer: taken, closed, or withdrawn at the next deal
		}
		switch {
		case highBand(m.Difficulty) && relationOf(viewOf(run, e.clientFaction(m.Client))) == hostile:
			out[i] = heldByFaction
		case entries > 0 && e.stateClient(m.Client):
			out[i] = heldByRecord
		case entries > 0 && highBand(m.Difficulty):
			high = append(high, i)
		}
	}
	// The best paid first; of two that pay the same, the one dealt first.
	slices.SortStableFunc(high, func(a, b int) int { return cmp.Compare(missions[b].Reward, missions[a].Reward) })
	for _, i := range high[:min(entries, len(high))] {
		out[i] = heldByRecord
	}
	return out
}

// kept is how many of the holds given are kept by what is given.
func kept(holds []hold, by hold) int {
	n := 0
	for _, h := range holds {
		if h == by {
			n++
		}
	}
	return n
}

// stateClient reports whether a client is one of the state's organisations.
func (e *Env) stateClient(name string) bool {
	return slices.ContainsFunc(e.World.Orgs, func(org *world.Org) bool { return org.Name == name && federal(org.Type) })
}

// highBand reports whether a band is MEDIUM or above.
func highBand(name string) bool {
	return slices.IndexFunc(difficulties, func(d difficulty) bool { return d.name == name }) >= 2
}

// entriesText is a number of entries, as a sentence says it.
func entriesText(n int) string {
	if n == 1 {
		return "one entry"
	}
	return fmt.Sprintf("%d entries", n)
}

// OwnRecordView is the agent's own record as the panel shows it: where it is
// kept, every entry and where it stands there, and what the entries that
// stand cost — how much less a contract taken on pays, in percent, and how
// many offers on the board they keep from the agent. Prison is how many
// entries are prison.
type OwnRecordView struct {
	Keeper   string         `json:"keeper"`
	Org      string         `json:"org"`
	Address  string         `json:"address"`
	Entries  []OwnEntryView `json:"entries"`
	Standing int            `json:"standing"`
	Prison   int            `json:"prison"`
	Cut      int            `json:"cut"`
	Kept     int            `json:"kept"`
}

// OwnEntryView is an entry of the agent's own record. Cleared says it is
// cleared on the records terminal, and Back how long until the archive puts it
// back there; empty for one cleared for good.
type OwnEntryView struct {
	Text    string `json:"text"`
	Cleared bool   `json:"cleared"`
	Back    string `json:"back,omitempty"`
}

// ownRecordView is the agent's own record for the panel, with the board it
// is read against; nil while the police hold no entry on the agent at all.
func (e *Env) ownRecordView(ctx context.Context, run *store.Run, missions []store.Mission) (*OwnRecordView, error) {
	own, err := e.ownRecord(ctx, run)
	if err != nil || len(own) == 0 {
		return nil, err
	}
	police := e.World.Police
	n := standingOf(own)
	v := &OwnRecordView{
		Keeper: police.Name, Org: police.Org.Name, Address: police.IP.String(),
		Standing: n, Prison: PrisonEntries, Cut: n * BookedPayCut,
	}
	v.Kept = kept(e.holds(run, missions, n), heldByRecord)
	for _, en := range own {
		ev := OwnEntryView{Text: e.entryText(en.Booking)}
		var back int64
		if ev.Cleared, back = en.state.shown(false); back > 0 {
			ev.Back = FormatGameDuration(back)
		}
		v.Entries = append(v.Entries, ev)
	}
	return v, nil
}
