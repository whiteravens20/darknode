// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Work comes as contracts. The board holds a few at a time, drawn from the
// catalogue for this run alone: the target is always a server the player can
// reach, and what counts as done is read from what they actually did to it,
// never from what the browser says.
const (
	// MaxAvailable is how many contracts stand on the board.
	MaxAvailable = 6
	// MaxAccepted is how many a player may hold at once.
	MaxAccepted = 5
	// GameHour is an hour of the game's clock, in seconds of online time.
	GameHour = 60
)

// The kinds of contract this milestone carries.
const (
	MissionSteal   = "STEAL_FILE"
	MissionDestroy = "DESTROY_FILE"
	// MissionChange asks for a value written into a field of a record.
	MissionChange = "CHANGE_DATA"
	// MissionFrame asks for evidence the client sends planted among
	// somebody's own files.
	MissionFrame = "FRAME_SOMEONE"
	// MissionPlantTrail asks for a line of the player's in a server's log
	// that says it came from another server's address: the client wants
	// that server blamed. The address is the contract's value.
	MissionPlantTrail = "PLANT_TRAIL"
	// MissionClearTrail asks that the lines somebody else left in a
	// server's log stop pointing back to them. Their address is the
	// contract's value.
	MissionClearTrail = "CLEAR_TRAIL"
	// MissionDeliverKey asks for an administrator's private key, taken from
	// their own machine, which is the contract's target; the server the key
	// opens is its value. The contract names the administrator, not the
	// machine: where they keep it is for the player to find out.
	MissionDeliverKey = "DELIVER_KEY"
	// MissionBankHack asks that money be moved out of an account a bank
	// holds — the contract's field, the amount its value — to the client's
	// own account, its to-account. The reward is the player's cut.
	MissionBankHack = "BANK_HACK"
	// MissionTraceHack asks where somebody who broke into the target at a
	// moment came from in the end: an address no server answers on, its
	// value, never shown. The servers they came through are its route.
	MissionTraceHack = "TRACE_HACK"
	// MissionShutdown asks that the target be taken down for an hour of the
	// game's clock.
	MissionShutdown = "DENIAL_OF_SERVICE"
	// MissionClearRecord asks that somebody's criminal record be cleared —
	// the contract's person — on the target, which keeps it, and on its
	// backup, which the target's own files point to.
	MissionClearRecord = "REMOVE_CRIMINAL_RECORD"
)

// trailSecurity is the least security of the servers trail contracts are
// drawn on: the band from MEDIUM up, where a LogEditor is worth buying.
const trailSecurity = 5

// firstDeal is where the numbers of the first board's draws of each kind
// start, far from the board's own, which count its contracts.
const firstDeal = 1 << 40

// boardState is what the board does not offer again: targets already under
// contract, and what the run has done to the world.
type boardState struct {
	// taken are the targets already under contract.
	taken map[string]bool
	// gone are the files the run destroyed, as server\x00path.
	gone map[string]bool
	// holds are the values the run wrote into records, by server\x00path\x00field.
	holds map[string]string
	// framed is the evidence the run planted, as server\x00name.
	framed map[string]bool
	// day is the day of the game's clock whose daily files may be offered,
	// zero for the first board, which a new agent and the handbook count on.
	day time.Time
	// kit, when set, keeps the draw to work the player's programs can do.
	kit *kit
	// cleared are the trails the run has already turned away, as
	// server\x00address: somebody's lines there no longer point back to them.
	cleared map[string]bool
	// records are the criminal records the run has cleared, as
	// server\x00person in lower case.
	records map[string]bool
	// clean, when set, keeps the draw to what an agent with a record is
	// offered: below MEDIUM, from a client who is not the state's.
	clean bool
	// by, when set, keeps the draw to the way back into a hostile faction's
	// favour: below MEDIUM, from a client of that faction.
	by world.Faction
}

// turnedAway are the trails the run has turned away, as server\x00address:
// none of the lines from that address in the server's log points back to it
// any more.
func (e *Env) turnedAway(ctx context.Context, runID int64) (map[string]bool, error) {
	edits, err := e.Store.WorldLogEdits(ctx, runID)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, s := range e.World.Servers {
		pointing := map[string]bool{}
		for _, l := range s.Log {
			if ed, edited := edits[s.ID][l.When.Unix()]; !edited || ed.Source == l.From.String() {
				pointing[l.From.String()] = true
			}
		}
		for _, l := range s.Log {
			if !pointing[l.From.String()] {
				out[s.ID+"\x00"+l.From.String()] = true
			}
		}
	}
	return out, nil
}

// kit is what a run's programs can do, as far as the board is concerned: how
// far each layer in the way opens, and whether what somebody marked
// sensitive can be taken and destroyed. A version the gateway cannot run
// opens nothing.
type kit struct {
	reach            map[Layer]int
	copier, shredder bool
	// disk is the gateway's disk, in MB: a copy bigger than all of it cannot
	// be taken, however much is deleted first.
	disk int
	// editor is the best security the LogEditor works on, 0 without one.
	editor int
}

// kitOf is what the run's programs can do on its gateway.
func (e *Env) kitOf(run *store.Run) kit {
	k := kit{reach: map[Layer]int{}, disk: run.Gateway.StorageMB}
	for _, i := range run.Software {
		sw, ok := e.World.SoftwareByID(i.Software)
		if !ok {
			continue
		}
		v, ok := sw.Version(i.Version)
		if !ok || v.CPUMHz > run.Gateway.CPUMHz || v.RAMMB > run.Gateway.RAMMB {
			continue
		}
		switch sw.ID {
		case fileCopier:
			k.copier = true
		case fileShredder:
			k.shredder = true
		case logEditor:
			reach := v.Reach
			if reach == 0 {
				reach = math.MaxInt // every server
			}
			k.editor = max(k.editor, reach)
		}
		if layer, opens := toolLayer[sw.ID]; opens {
			reach := v.Reach
			if reach == 0 {
				reach = math.MaxInt // every server
			}
			k.reach[layer] = max(k.reach[layer], reach)
		}
	}
	return k
}

// opens reports whether the kit opens every layer in the way into a server.
// A monitor is not in the way.
func (k kit) opens(s *world.Server) bool {
	for _, layer := range entryLayers {
		if hasLayer(s, layer) && k.reach[layer] < s.Security {
			return false
		}
	}
	return true
}

// does reports whether the kit can do a contract's work on its file, as `cp`
// and `rm` decide it.
func (k kit) does(kind string, f world.File) bool {
	switch kind {
	case MissionSteal:
		return (k.copier || !(f.Sensitive || f.Encrypted)) && f.SizeMB <= k.disk
	case MissionDestroy:
		return k.shredder || !f.Sensitive
	}
	return true
}

// workable reports whether an offer is work the player can take on and do:
// their name is enough for it, and their programs open the way in and do
// what it asks. How fast the trace would be does not enter it.
func (e *Env) workable(run *store.Run, k kit, m store.Mission) bool {
	if m.State != store.MissionAvailable || m.ReputationRequired > run.Reputation {
		return false
	}
	s, ok := e.World.ServerByID(m.Target)
	if !ok || !k.opens(s) {
		return false
	}
	if m.Kind == MissionPlantTrail || m.Kind == MissionClearTrail {
		return k.editor >= s.Security
	}
	if m.Kind == MissionClearRecord {
		return s.Criminal != nil && k.opens(s.Criminal.Backup)
	}
	if m.Kind == MissionTraceHack {
		for _, id := range m.Route {
			if h, ok := e.World.ServerByID(id); !ok || !k.opens(h) {
				return false
			}
		}
		return true
	}
	if m.Kind == MissionDeliverKey {
		keyed, ok := e.keyFor(m)
		if !ok || !k.opens(keyed.Key.Issuer) {
			return false
		}
		f, _ := fileAt(s, m.File)
		return k.does(MissionSteal, f)
	}
	if m.Kind != MissionSteal && m.Kind != MissionDestroy {
		return true
	}
	for _, f := range e.worldFiles(s) {
		if f.Path == m.File {
			return k.does(m.Kind, f)
		}
	}
	return false
}

// difficulty is a band of contract: what it pays, what it asks of the
// player's name, and how long they have. The security band is what makes the
// reputation gate mean something — a harder contract is on a harder server.
type difficulty struct {
	name                 string
	minReward, maxReward int64
	reputationRequired   int
	reputationGain       int
	// deadlineHours is on the game's clock, counted from acceptance; zero
	// means there is no deadline.
	deadlineHours int
	// minSecurity and maxSecurity are the servers this band draws from.
	minSecurity, maxSecurity int
}

var difficulties = []difficulty{
	{"TRIVIAL", 300, 1000, 0, 1, 0, 1, 2},
	{"EASY", 1000, 3000, 3, 2, 72, 3, 4},
	{"MEDIUM", 3000, 8000, 8, 4, 48, 5, 6},
	{"HARD", 8000, 15000, 15, 6, 36, 7, 8},
	{"INSANE", 15000, 30000, 25, 8, 24, 9, 10},
}

// fillBoard draws contracts until the board is full, and reports whether it
// changed the board. It is deterministic for a run and a day of the game's
// clock: the same run always draws the same work on the same day, so nothing
// about a contract depends on when in the day a player happens to look. What
// an owner writes every day is new work the next.
//
// An offer on a file its owner no longer keeps is withdrawn first. One the
// player holds is theirs to close, and no longer keeps its target off the
// board.
//
// The board is dealt the first time the player looks at it, and filled again
// after every move of a contract, which is when a contract leaves it or its
// target is free again, and whenever time changes what it may hold — the
// player coming back, a new day of the game's clock, a destroyed file back —
// so that the panel, which only reads it, shows what `missions` would.
func (e *Env) fillBoard(ctx context.Context, run *store.Run) ([]store.Mission, bool, error) {
	missions, err := e.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		return nil, false, err
	}
	withdrawn := false
	for _, m := range missions {
		if m.State == store.MissionAvailable && e.lapsed(m) {
			if err := e.Store.WithdrawMission(ctx, run.ID, m.ID); err != nil && !errors.Is(err, store.ErrMissionMoved) {
				return nil, false, err
			}
			withdrawn = true
		}
	}
	if withdrawn {
		if missions, err = e.Store.MissionsOfRun(ctx, run.ID); err != nil {
			return nil, false, err
		}
	}
	standing := 0
	st := boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}}
	for _, m := range missions {
		if m.State == store.MissionAvailable {
			standing++
		}
		if (m.State == store.MissionAvailable || m.State == store.MissionAccepted) && !e.lapsed(m) {
			st.taken[m.Target] = true
		}
	}
	// Nor a criminal record the run has cleared.
	if st.records, err = e.clearedRecords(ctx, run); err != nil {
		return nil, false, err
	}
	// Nothing is offered on a server that is down: it answers nothing.
	down, err := e.downNow(ctx, run)
	if err != nil {
		return nil, false, err
	}
	for id := range down {
		st.taken[id] = true
	}
	// Nothing is offered on a file this run has already destroyed: it is not
	// there to take or to destroy again.
	if st.gone, err = e.Store.GoneFiles(ctx, run.ID, BackupAfter); err != nil {
		return nil, false, err
	}
	// Nor is a contract asking for a value a field already holds.
	edits, err := e.Store.FieldEdits(ctx, run.ID)
	if err != nil {
		return nil, false, err
	}
	for _, ed := range edits {
		st.holds[ed.Server+"\x00"+ed.Path+"\x00"+ed.Field] = ed.Value
	}
	// Nor a trail the run has turned away already.
	if st.cleared, err = e.turnedAway(ctx, run.ID); err != nil {
		return nil, false, err
	}
	// Nor evidence the run has planted already: it has been used.
	planted, err := e.Store.PlantedEvidence(ctx, run.ID)
	if err != nil {
		return nil, false, err
	}
	for _, pl := range planted {
		st.framed[pl.Server+"\x00"+pl.Evidence] = true
	}

	var fresh []store.Mission
	// The first board a run is dealt shows one contract of each kind of
	// work the first band has, so that a new agent sees what there is to do;
	// the rest of it is drawn like any other. The rarest kind is drawn first,
	// so that its only target is not taken by another kind, and the board
	// lists them in the order of the work. These draws have numbers of their
	// own, so that the board's own draws still count its contracts, and a
	// second look at a full board draws nothing.
	if len(missions) == 0 {
		first := map[string]store.Mission{}
		for k, kind := range []string{MissionFrame, MissionChange, MissionDestroy, MissionSteal} {
			dice := rand.New(rand.NewPCG(uint64(run.ID), firstDeal+uint64(k)))
			if m, ok := e.drawIn(run, dice, st, difficulties[0], kind); ok {
				st.taken[m.Target] = true
				first[kind] = m
			}
		}
		for _, kind := range []string{MissionSteal, MissionDestroy, MissionChange, MissionFrame} {
			if m, ok := first[kind]; ok {
				fresh = append(fresh, m)
				standing++
			}
		}
	}
	st.day = gameDay(e.Clock.Now(e.Now()))
	for i := len(missions) + len(fresh); standing < MaxAvailable; i++ {
		// One stream of numbers per run, per draw: the same run drawing its
		// fourth contract always draws the same one.
		dice := rand.New(rand.NewPCG(uint64(run.ID), uint64(i)))
		m, ok := e.drawMission(run, dice, st)
		if !ok {
			break // the catalogue has nothing left this player could take on
		}
		st.taken[m.Target] = true
		fresh = append(fresh, m)
		standing++
	}

	// A board a player can do nothing from is not a board. The draw reaches a
	// band above their name on purpose, and the work it offers may want
	// programs they do not have; when nothing on it is work they can take on
	// and do, one contract is drawn that is.
	k := e.kitOf(run)
	// An offer an agent's record or a hostile faction keeps from them is no
	// work they can take on, and the one drawn for them is one neither
	// does: below MEDIUM, from a client who still hires them.
	booked, err := e.standingEntries(ctx, run)
	if err != nil {
		return nil, false, err
	}
	// Work the player holds keeps its target; an offer they cannot do does
	// not keep it from one they can.
	safe := st
	safe.taken = map[string]bool{}
	for _, m := range missions {
		if m.State == store.MissionAccepted && !e.lapsed(m) {
			safe.taken[m.Target] = true
		}
	}
	for id := range down {
		safe.taken[id] = true
	}
	// A faction hostile to the agent keeps its harder work from them, and
	// its work below MEDIUM is the way back into its favour: while none of
	// that is on offer, one is dealt. The state's way back starts with a
	// clean record, as with an entry standing none of its work is offered.
	for i, f := range hostileTo(run) {
		all := append(slices.Clone(missions), fresh...)
		if (f == world.FactionGovernment && booked > 0) || e.wayBackOnOffer(run, k, all, e.holds(run, all, booked), f) {
			continue
		}
		way := safe
		way.by = f
		dice := rand.New(rand.NewPCG(uint64(run.ID), uint64(len(missions)+len(fresh)+1)|uint64(i+1)<<40))
		if m, ok := e.drawWorkable(run, dice, way, k); ok {
			fresh = append(fresh, m)
		}
	}
	all := append(slices.Clone(missions), fresh...)
	hidden := e.holds(run, all, booked)
	something := false
	for i, m := range all {
		if hidden[i] == offered && e.workable(run, k, m) {
			something = true
			break
		}
	}
	if !something {
		safe.clean = booked > 0 || len(hostileTo(run)) > 0
		dice := rand.New(rand.NewPCG(uint64(run.ID), uint64(len(missions)+len(fresh)+1)))
		if m, ok := e.drawWorkable(run, dice, safe, k); ok {
			fresh = append(fresh, m)
		}
	}
	if len(fresh) == 0 {
		return missions, withdrawn, nil
	}
	if err := e.Store.AddMissions(ctx, fresh); err != nil {
		return nil, false, err
	}
	missions, err = e.Store.MissionsOfRun(ctx, run.ID)
	return missions, true, err
}

// RefreshBoard deals the board of the player's active run again, for when
// time rather than a move of a contract has changed what it may hold: a file
// its owner no longer keeps, one back from a backup, a new day's work. A
// board nobody has looked at yet is left to be dealt when they do.
func (e *Env) RefreshBoard(ctx context.Context, account int64) error {
	run, err := e.Store.ActiveRun(ctx, account)
	if err != nil || run == nil {
		return err
	}
	missions, err := e.Store.MissionsOfRun(ctx, run.ID)
	if err != nil || len(missions) == 0 {
		return err
	}
	_, _, err = e.fillBoard(ctx, run)
	return err
}

// refillBoard fills the board of the player's active run after a contract
// moved: taken on, done, dropped or out of time.
func (e *Env) refillBoard(ctx context.Context, account int64) error {
	run, err := e.Store.ActiveRun(ctx, account)
	if err != nil || run == nil {
		return err
	}
	_, _, err = e.fillBoard(ctx, run)
	return err
}

// ContractView is a contract as the board shows it. An offer says only what
// the board prints — the work, the target's name, the pay and the reputation
// it asks — and the address and the time left come with taking it on.
type ContractView struct {
	// Number is the contract's number for `mission accept <#>` and the rest.
	Number int `json:"number"`
	// Kind is the kind of work, for a contract that is the player's: one to
	// trace somebody is handed in with the address they came from.
	Kind       string `json:"kind,omitempty"`
	Work       string `json:"work"`
	Target     string `json:"target"`
	Reward     int64  `json:"reward"`
	Reputation int    `json:"reputation"`
	Yours      bool   `json:"yours"`
	Address    string `json:"address,omitempty"`
	Left       string `json:"left,omitempty"`
	// Person is who a contract to frame somebody is against.
	Person string `json:"person,omitempty"`
	// Evidence is what the client sent with a contract to frame somebody,
	// once the player has taken it on.
	Evidence *EvidenceView `json:"evidence,omitempty"`
}

// EvidenceView is the evidence a client sent with a contract to frame
// somebody.
type EvidenceView struct {
	Name   string `json:"name"`
	SizeMB int    `json:"size_mb"`
	// Held says a copy is on the player's gateway, not planted yet.
	Held bool `json:"held"`
	// Price is what another copy costs, once none is.
	Price int64 `json:"price"`
}

// contractViews are the contracts on the board and the player's own, the
// offers first, as `missions` lists them. A contract's number counts every
// contract of the run, the done and the dropped included, so it stays the same
// while the board changes around it.
func (e *Env) contractViews(ctx context.Context, run *store.Run, missions []store.Mission, planted []store.Planted) ([]ContractView, error) {
	held := map[int64]bool{}
	for _, h := range e.heldFrom(missions, planted) {
		held[h.mission.ID] = true
	}
	// An agent with a record is not offered what it keeps from them, and an
	// offer says what it would pay them; their own work pays what was agreed.
	booked, err := e.standingEntries(ctx, run)
	if err != nil {
		return nil, err
	}
	hidden := e.holds(run, missions, booked)
	var onOffer, yours []ContractView
	for i, m := range missions {
		lapsed := e.lapsed(m)
		if (lapsed || hidden[i] != offered) && m.State == store.MissionAvailable {
			continue // withdrawn the next time the board is dealt, or kept from the agent
		}
		v := ContractView{
			Number: i + 1, Work: e.missionWork(m), Target: e.serverName(m.Target),
			Reward: m.Reward, Reputation: m.ReputationRequired, Person: m.Person,
		}
		if m.State == store.MissionAvailable {
			v.Reward = paid(m.Reward, booked)
		}
		// A key is named by the server it opens: the machine it is kept on
		// is for the player to find.
		keyed, delivers := e.keyFor(m)
		if delivers {
			v.Target = keyed.Name
		}
		if s, ok := e.World.ServerByID(m.Target); ok && m.Kind == MissionFrame && m.State == store.MissionAccepted {
			if ev, ok := evidenceOn(s, m.Evidence); ok {
				v.Evidence = &EvidenceView{Name: ev.Name, SizeMB: ev.SizeMB, Held: held[m.ID], Price: evidencePrice(m)}
			}
		}
		switch m.State {
		case store.MissionAvailable:
			onOffer = append(onOffer, v)
		case store.MissionAccepted:
			v.Yours, v.Kind = true, m.Kind
			if s, ok := e.World.ServerByID(m.Target); ok {
				v.Address = s.IP.String()
			}
			if delivers {
				v.Address = keyed.Key.Issuer.IP.String()
			}
			v.Left = e.missionLeft(m, run)
			// Its file or its trail gone, a contract not done by then is
			// withdrawn as soon as the player comes to it; one done in time
			// is still paid.
			if lapsed {
				done, _, err := e.missionDone(ctx, run, m, i+1)
				if err != nil {
					return nil, err
				}
				if !done {
					v.Left = "withdrawn by the client"
				}
			}
			yours = append(yours, v)
		}
	}
	return append(append([]ContractView{}, onOffer...), yours...), nil
}

// wayBackOnOffer reports whether the board offers the agent work below
// MEDIUM from a client of a faction, that they can take on and do.
func (e *Env) wayBackOnOffer(run *store.Run, k kit, missions []store.Mission, holds []hold, f world.Faction) bool {
	for i, m := range missions {
		if m.State == store.MissionAvailable && holds[i] == offered && !highBand(m.Difficulty) &&
			e.clientFaction(m.Client) == f && e.workable(run, k, m) {
			return true
		}
	}
	return false
}

// drawWorkable makes one contract the player can take on and do with the
// programs they have, in the hardest band their name carries that has any.
func (e *Env) drawWorkable(run *store.Run, dice *rand.Rand, st boardState, k kit) (store.Mission, bool) {
	st.kit = &k
	for i := len(difficulties) - 1; i >= 0; i-- {
		if band := difficulties[i]; band.reputationRequired <= run.Reputation && !((st.clean || st.by != world.FactionNone) && highBand(band.name)) {
			if m, ok := e.drawIn(run, dice, st, band, ""); ok {
				return m, true
			}
		}
	}
	return store.Mission{}, false
}

// drawMission makes one contract for the run.
func (e *Env) drawMission(run *store.Run, dice *rand.Rand, st boardState) (store.Mission, bool) {
	// A band the player's name can carry, with a chance of one above it: a
	// board of nothing but easy work is no board at all.
	var bands []difficulty
	for _, d := range difficulties {
		if d.reputationRequired <= run.Reputation {
			bands = append(bands, d)
		}
	}
	if len(bands) == 0 {
		bands = difficulties[:1]
	}
	band := bands[dice.IntN(len(bands))]
	if len(bands) < len(difficulties) && dice.IntN(4) == 0 {
		band = difficulties[len(bands)]
	}
	return e.drawIn(run, dice, st, band, "")
}

// takes reports whether a file can be the work of a draw: always, unless the
// draw is kept to the programs, which then have to take or destroy it.
func (st boardState) takes(f world.File) bool {
	return st.kit == nil || st.kit.does(MissionSteal, f) || st.kit.does(MissionDestroy, f)
}

// drawIn makes one contract in a band: of the kind given, or with none given,
// of any kind the band has work of.
func (e *Env) drawIn(run *store.Run, dice *rand.Rand, st boardState, band difficulty, kind string) (store.Mission, bool) {
	// A target in that band with something worth taking on it.
	type candidate struct {
		server *world.Server
		file   world.File
	}
	var pool []candidate
	// A change asks for one of the values a field may be given, never the
	// one it holds in this run already.
	type change struct {
		server       *world.Server
		file         world.File
		field, value string
	}
	var changes []change
	// A frame names somebody with evidence against them that the run has
	// not used yet.
	type frame struct {
		server   *world.Server
		person   world.Person
		evidence world.Evidence
	}
	var frames []frame
	// A trail is laid in a server's log, to another organisation's server,
	// or one somebody else left there is turned away from them: in a world
	// whose shop sells a LogEditor, from the MEDIUM band up, where one is
	// worth buying, and only where the programs reach.
	type trail struct {
		server  *world.Server
		kind    string
		address string
	}
	var plants, clears []trail
	_, editorSold := e.World.SoftwareByID(logEditor)
	// A key is delivered from the machine it is kept on, in that machine's
	// band. Nothing else is asked of that machine: every contract gives its
	// target's address, and that address is what the hunt is for.
	type delivery struct {
		holder, keyed *world.Server
	}
	var deliveries []delivery
	// Money is moved out of an account a bank holds, in the bank's band.
	type hack struct {
		server  *world.Server
		account world.Account
	}
	var hacks []hack
	// A visitor is traced from a server of the band, from EASY up, through
	// as many servers of the band or below as the band asks — each one the
	// programs open, where the board keeps to them.
	hops := traceHops[band.name]
	var ways []*world.Server
	if hops > 0 {
		for _, s := range e.World.Servers {
			if forHire(s) && s.Security <= band.maxSecurity && (st.kit == nil || st.kit.opens(s)) {
				ways = append(ways, s)
			}
		}
	}
	var traces []*world.Server
	// A server is taken down from the EASY band up.
	var shutdowns []*world.Server
	// A criminal record is cleared where it is kept and on its backup, in
	// the band of the server that keeps it — both opened by the programs,
	// where the board keeps to them.
	type conviction struct {
		keeper *world.Server
		person string
	}
	var records []conviction
	// A student's marks are changed on a university's transcript, the
	// average the client wants drawn from where the run has them now.
	type grading struct {
		server        *world.Server
		file          world.File
		points, count int
	}
	var grades []grading
	keyedBy := map[string][]*world.Server{}
	for _, s := range e.World.Servers {
		if s.Key != nil {
			keyedBy[s.Key.Holder.ID] = append(keyedBy[s.Key.Holder.ID], s)
		}
	}
	for _, s := range e.World.Servers {
		// A server keeping the backup of criminal records is visited for
		// that work alone: nothing is dealt on it.
		if s.Type().Public() || st.taken[s.ID] || s.BacksUp != nil ||
			s.Security < band.minSecurity || s.Security > band.maxSecurity ||
			(st.kit != nil && !st.kit.opens(s)) {
			continue
		}
		if band.name != difficulties[0].name && forHire(s) {
			shutdowns = append(shutdowns, s)
		}
		if c := s.Criminal; c != nil && (st.kit == nil || st.kit.opens(c.Backup)) {
			for _, r := range c.List {
				if !st.records[s.ID+"\x00"+strings.ToLower(r.Person)] {
					records = append(records, conviction{keeper: s, person: r.Person})
				}
			}
		}
		if hops > 0 && forHire(s) {
			others := len(ways)
			if slices.Contains(ways, s) {
				others--
			}
			if others >= hops {
				traces = append(traces, s)
			}
		}
		if s.Accounts != nil {
			for _, a := range s.Accounts.List {
				hacks = append(hacks, hack{server: s, account: a})
			}
		}
		if keyed := keyedBy[s.ID]; len(keyed) > 0 {
			for _, k := range keyed {
				f, _ := fileAt(s, k.Key.Path)
				if st.kit == nil || (st.kit.opens(k.Key.Issuer) && st.kit.does(MissionSteal, f)) {
					deliveries = append(deliveries, delivery{holder: s, keyed: k})
				}
			}
			continue
		}
		for _, person := range s.People {
			for _, ev := range person.Evidence {
				if !st.framed[s.ID+"\x00"+ev.Name] {
					frames = append(frames, frame{server: s, person: person, evidence: ev})
				}
			}
		}
		for _, f := range s.Files {
			if st.gone[s.ID+"\x00"+f.Path] {
				continue
			}
			if f.Sensitive && !f.Encrypted && st.takes(f) {
				pool = append(pool, candidate{server: s, file: f})
			}
			if f.Transcript != "" {
				values := map[string]string{}
				for _, field := range f.Fields {
					now, edited := st.holds[s.ID+"\x00"+f.Path+"\x00"+field.Name]
					if !edited {
						now = field.Value
					}
					values[field.Name] = now
				}
				points, count := marked(values, f)
				grades = append(grades, grading{server: s, file: f, points: points, count: count})
			}
			for _, field := range f.Fields {
				now, edited := st.holds[s.ID+"\x00"+f.Path+"\x00"+field.Name]
				if !edited {
					now = field.Value
				}
				for _, w := range field.Wanted {
					if w != now {
						changes = append(changes, change{server: s, file: f, field: field.Name, value: w})
					}
				}
			}
		}
		// What the owner wrote today is work for the week it is kept.
		if !st.day.IsZero() {
			for _, d := range s.Daily {
				if f := d.On(st.day); f.Sensitive && !st.gone[s.ID+"\x00"+f.Path] && st.takes(f) {
					pool = append(pool, candidate{server: s, file: f})
				}
			}
		}
		if editorSold && s.Security >= trailSecurity && (st.kit == nil || st.kit.editor >= s.Security) {
			// Not to a public service, nor to the practice machine: nobody
			// believes a trail that ends where anybody may go. Nor to
			// anybody's home computer, whose address is nobody's to give.
			for _, y := range e.World.Servers {
				if y.Org != s.Org && !y.Type().Public() && y.Type() != world.TypeDarkNodeTest &&
					y.Type() != world.TypeLANHost && len(keyedBy[y.ID]) == 0 {
					plants = append(plants, trail{server: s, kind: MissionPlantTrail, address: y.IP.String()})
				}
			}
			listed := map[string]bool{}
			for _, l := range s.Log {
				from := l.From.String()
				if !listed[from] && !st.cleared[s.ID+"\x00"+from] {
					listed[from] = true
					clears = append(clears, trail{server: s, kind: MissionClearTrail, address: from})
				}
			}
		}
	}
	if len(pool) == 0 && len(changes) == 0 && len(grades) == 0 && len(frames) == 0 && len(plants) == 0 && len(clears) == 0 &&
		len(deliveries) == 0 && len(hacks) == 0 && len(traces) == 0 && len(shutdowns) == 0 && len(records) == 0 {
		return store.Mission{}, false
	}
	var pick candidate
	var wanted change
	var framed frame
	var laid trail
	var delivered delivery
	var robbed hack
	var amount int64
	var toAccount string
	var traced *world.Server
	var convicted conviction
	var graded grading
	var gradeTo, gradeTarget string
	var route []string
	var origin string
	var moment *time.Time
	switch kind {
	case "":
		// The dice are only asked about a kind of work when there is some of
		// it to offer, so a world without people or records draws exactly
		// the work it drew before.
		kind = MissionSteal
		switch {
		case len(deliveries) > 0 &&
			((len(pool) == 0 && len(changes) == 0 && len(grades) == 0 && len(frames) == 0 && len(plants)+len(clears) == 0 && len(hacks) == 0 &&
				len(traces) == 0 && len(shutdowns) == 0 && len(records) == 0) || dice.IntN(4) == 0):
			kind = MissionDeliverKey
			delivered = deliveries[dice.IntN(len(deliveries))]
			f, _ := fileAt(delivered.holder, delivered.keyed.Key.Path)
			pick = candidate{server: delivered.holder, file: f}
		case len(hacks) > 0 &&
			((len(pool) == 0 && len(changes) == 0 && len(grades) == 0 && len(frames) == 0 && len(plants)+len(clears) == 0 && len(traces) == 0 &&
				len(shutdowns) == 0 && len(records) == 0) || dice.IntN(4) == 0):
			kind = MissionBankHack
			robbed = hacks[dice.IntN(len(hacks))]
			pick = candidate{server: robbed.server}
			// From a third of what the account holds at the start of a day
			// to all of it, in whole hundreds where it holds that much, to
			// an account of the client's own.
			amount = robbed.account.Balance
			if h := amount / 100; h > 1 {
				low := max(h/3, 1)
				amount = (low + int64(dice.IntN(int(h-low+1)))) * 100
			}
			toAccount = fmt.Sprintf("%04d-%04d", dice.IntN(10000), dice.IntN(10000))
		case len(traces) > 0 &&
			((len(pool) == 0 && len(changes) == 0 && len(grades) == 0 && len(frames) == 0 && len(plants)+len(clears) == 0 && len(shutdowns) == 0 &&
				len(records) == 0) || dice.IntN(4) == 0):
			kind = MissionTraceHack
			traced = traces[dice.IntN(len(traces))]
			pick = candidate{server: traced}
			others := slices.DeleteFunc(slices.Clone(ways), func(s *world.Server) bool { return s == traced })
			for _, i := range dice.Perm(len(others))[:hops] {
				route = append(route, others[i].ID)
			}
			origin = e.homeLine(dice).String()
			// Somewhere between two hours and two days of the world's clock
			// ago.
			at := e.Clock.Now(e.Now()).Add(-time.Duration(120+dice.IntN(46*60)) * time.Minute).Truncate(time.Second)
			moment = &at
		case len(shutdowns) > 0 &&
			((len(pool) == 0 && len(changes) == 0 && len(grades) == 0 && len(frames) == 0 && len(plants)+len(clears) == 0 && len(records) == 0) ||
				dice.IntN(4) == 0):
			kind = MissionShutdown
			pick = candidate{server: shutdowns[dice.IntN(len(shutdowns))]}
		case len(records) > 0 &&
			((len(pool) == 0 && len(changes) == 0 && len(grades) == 0 && len(frames) == 0 && len(plants)+len(clears) == 0) || dice.IntN(4) == 0):
			kind = MissionClearRecord
			convicted = records[dice.IntN(len(records))]
			pick = candidate{server: convicted.keeper}
		case len(plants)+len(clears) > 0 &&
			((len(pool) == 0 && len(changes) == 0 && len(grades) == 0 && len(frames) == 0) || dice.IntN(4) == 0):
			trails := plants
			if len(clears) > 0 && (len(plants) == 0 || dice.IntN(2) == 0) {
				trails = clears
			}
			laid = trails[dice.IntN(len(trails))]
			kind = laid.kind
			pick = candidate{server: laid.server}
		case len(frames) > 0 && ((len(pool) == 0 && len(changes) == 0 && len(grades) == 0) || dice.IntN(4) == 0):
			kind = MissionFrame
			framed = frames[dice.IntN(len(frames))]
			pick = candidate{server: framed.server}
		case len(grades) > 0 && ((len(pool) == 0 && len(changes) == 0) || dice.IntN(4) == 0):
			kind = MissionGrades
			graded = grades[dice.IntN(len(grades))]
			// Most clients want one of their own raised; some, a rival
			// brought down.
			ups, downs := gradeTargets(graded.points, graded.count)
			targets := ups
			gradeTo = gradesUp
			if len(ups) == 0 || (len(downs) > 0 && dice.IntN(4) == 0) {
				gradeTo, targets = gradesDown, downs
			}
			t := targets[dice.IntN(len(targets))]
			gradeTarget = fmt.Sprintf("%d.%02d", t/100, t%100)
			pick = candidate{server: graded.server, file: graded.file}
		case len(changes) > 0 && (len(pool) == 0 || dice.IntN(3) == 0):
			kind = MissionChange
			wanted = changes[dice.IntN(len(changes))]
			pick = candidate{server: wanted.server, file: wanted.file}
		default:
			pick = pool[dice.IntN(len(pool))]
			if dice.IntN(2) == 0 {
				kind = MissionDestroy
			}
			// Kept to what the programs can do, it is the other one.
			if st.kit != nil && !st.kit.does(kind, pick.file) {
				kind = map[string]string{MissionSteal: MissionDestroy, MissionDestroy: MissionSteal}[kind]
			}
		}
	case MissionFrame:
		if len(frames) == 0 {
			return store.Mission{}, false
		}
		framed = frames[dice.IntN(len(frames))]
		pick = candidate{server: framed.server}
	case MissionChange:
		if len(changes) == 0 {
			return store.Mission{}, false
		}
		wanted = changes[dice.IntN(len(changes))]
		pick = candidate{server: wanted.server, file: wanted.file}
	default:
		if len(pool) == 0 {
			return store.Mission{}, false
		}
		pick = pool[dice.IntN(len(pool))]
	}
	reward := band.minReward + int64(dice.IntN(int(band.maxReward-band.minReward+1)))
	value, person := wanted.value, framed.person.Name
	if laid.kind != "" {
		value = laid.address
	}
	clientOf := []*world.Server{pick.server}
	if delivered.keyed != nil {
		value, person = delivered.keyed.ID, delivered.keyed.Key.Admin
		clientOf = append(clientOf, delivered.keyed)
	}
	field := wanted.field
	if robbed.server != nil {
		field, value = robbed.account.Number, strconv.FormatInt(amount, 10)
	}
	if traced != nil {
		value = origin
	}
	if convicted.keeper != nil {
		person = convicted.person
	}
	if graded.server != nil {
		field, value, person = gradeTo, gradeTarget, graded.file.Transcript
	}
	client, ok := e.client(dice, st, clientOf...)
	if !ok {
		return store.Mission{}, false
	}
	return store.Mission{
		RunID: run.ID, Kind: kind, Target: pick.server.ID, File: pick.file.Path,
		Field: field, Value: value, ToAccount: toAccount, Moment: moment, Route: route,
		Person: person, Evidence: framed.evidence.Name,
		Client: client, Difficulty: band.name, Reward: reward,
		ReputationRequired: band.reputationRequired, ReputationGain: band.reputationGain,
		Deadline: int64(band.deadlineHours) * GameHour,
		State:    store.MissionAvailable, CreatedAt: e.Now(),
	}, true
}

// client is who is paying: another organisation of the catalogue, or nobody
// who gave a name. A draw kept to the way back into a faction's favour has a
// client of that faction, or none at all.
func (e *Env) client(dice *rand.Rand, st boardState, targets ...*world.Server) (string, bool) {
	var others []string
	for _, org := range e.World.Orgs {
		// Nobody hires an agent from a home network, and where the draw is
		// kept clean, the state hires nobody.
		named := org.Type.Public() || org.Type == world.TypeLANHost || (st.clean && federal(org.Type)) ||
			(st.by != world.FactionNone && org.Faction != st.by)
		for _, t := range targets {
			named = named || org.ID == t.Org.ID
		}
		if !named {
			others = append(others, org.Name)
		}
	}
	switch {
	case len(others) > 0:
		return others[dice.IntN(len(others))], true
	case st.by != world.FactionNone:
		return "", false
	}
	return "a client who did not give a name", true
}

func (e *Env) missions(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) > 0 {
		return e.missionCmd(ctx, c)
	}
	missions, dealt, err := e.fillBoard(ctx, c.run)
	if err != nil {
		return Result{}, err
	}

	// Each contract takes two lines, as in the panel: the work and what it
	// pays, then where it is and what it asks of the player's name. A change
	// names a field, a value and a record, and in one row with the rest it
	// would push the columns past the edge of the terminal. The contracts on
	// offer and the player's own share one width, so the amounts line up.
	planted, err := e.Store.PlantedEvidence(ctx, c.run.ID)
	if err != nil {
		return Result{}, err
	}
	views, err := e.contractViews(ctx, c.run, missions, planted)
	if err != nil {
		return Result{}, err
	}
	number, work, pays := 0, 0, 0
	for _, v := range views {
		number = max(number, len(fmt.Sprint(v.Number)))
		work = max(work, utf8.RuneCountInString(v.Work))
		pays = max(pays, len("$"+money(v.Reward)))
	}
	contract := func(v ContractView) []Line {
		where := "on " + v.Target + " · "
		if v.Yours {
			where += v.Left
		} else {
			where += fmt.Sprintf("needs rep %d", v.Reputation)
		}
		return []Line{
			{Text: fmt.Sprintf("  #%-*d  %-*s   %*s", number, v.Number, work, v.Work, pays, "$"+money(v.Reward))},
			{Text: strings.Repeat(" ", number+5) + where, Kind: KindDim},
		}
	}
	board := Result{Lines: []Line{{Text: "ON OFFER", Kind: KindHead}}}
	offered := 0
	for _, v := range views {
		if !v.Yours {
			board.Lines = append(board.Lines, contract(v)...)
			offered++
		}
	}
	if offered == 0 {
		board.Lines = append(board.Lines, Line{Text: "  Nothing on the board.", Kind: KindDim})
	}
	if offered < len(views) {
		board.Lines = append(board.Lines, Line{Text: "YOURS", Kind: KindHead})
		for _, v := range views {
			if v.Yours {
				board.Lines = append(board.Lines, contract(v)...)
			}
		}
	}
	booked, err := e.standingEntries(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	holds := e.holds(c.run, missions, booked)
	if hostile := hostileTo(c.run); len(hostile) > 0 {
		names := make([]string, len(hostile))
		for i, f := range hostile {
			names[i] = factionNames[f]
		}
		is, gives, its := "is", "it gives", "its"
		if len(hostile) > 1 {
			is, gives, its = "are", "they give", "their"
		}
		count := ""
		if n := kept(holds, heldByFaction); n == 1 {
			count = " (1 offer kept from you)"
		} else if n > 1 {
			count = fmt.Sprintf(" (%d offers kept from you)", n)
		}
		board.Lines = append(board.Lines, Line{Text: fmt.Sprintf(
			"  %s %s hostile to you: %s you no work from MEDIUM up%s, and %s work below that is the way back.",
			joinNames(names), is, gives, count, its), Kind: KindError})
	}
	if booked > 0 {
		board.Lines = append(board.Lines, Line{Text: fmt.Sprintf(
			"  %s hold %s on you: %s kept from you, and what you take on pays %d%% less. Clear your record at %s and on its archive.",
			e.World.Police.Org.Name, entriesText(booked), offersText(kept(holds, heldByRecord)), booked*BookedPayCut, e.World.Police.Name), Kind: KindError})
	}
	board.Lines = append(board.Lines,
		Line{Text: fmt.Sprintf("  rep %d. `mission accept <#>`, `mission submit <#>`, `mission abandon <#>`.",
			c.run.Reputation), Kind: KindDim})
	// A board dealt only now is news to the panel, which never deals one.
	board.Changed = dealt
	return board, nil
}

// heldEvidence is a piece of evidence on the player's gateway: what a client
// sent with a contract to frame somebody, not planted yet.
type heldEvidence struct {
	mission  store.Mission
	server   *world.Server
	evidence world.Evidence
}

// heldFrom is the evidence on the gateway: the evidence of each contract to
// frame somebody the player holds, while a copy the client sent is not
// planted yet. A contract dropped, failed or done takes its evidence with it;
// what was planted stays where it was put.
func (e *Env) heldFrom(missions []store.Mission, planted []store.Planted) []heldEvidence {
	used := map[int64]int{}
	for _, pl := range planted {
		used[pl.MissionID]++
	}
	var out []heldEvidence
	for _, m := range missions {
		if m.Kind != MissionFrame || m.State != store.MissionAccepted || used[m.ID] >= m.EvidenceCopies {
			continue
		}
		s, ok := e.World.ServerByID(m.Target)
		if !ok {
			continue
		}
		if ev, ok := evidenceOn(s, m.Evidence); ok {
			out = append(out, heldEvidence{mission: m, server: s, evidence: ev})
		}
	}
	return out
}

// evidenceHeld is the evidence on the run's gateway.
func (e *Env) evidenceHeld(ctx context.Context, run *store.Run) ([]heldEvidence, error) {
	missions, err := e.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	planted, err := e.Store.PlantedEvidence(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	return e.heldFrom(missions, planted), nil
}

// missionWork says what a contract asks for, in the player's words.
func (e *Env) missionWork(m store.Mission) string {
	switch m.Kind {
	case MissionDestroy:
		return "destroy " + m.File
	case MissionChange:
		return fmt.Sprintf("set %s to %s in %s", m.Field, m.Value, m.File)
	case MissionFrame:
		return "frame " + m.Person
	case MissionPlantTrail:
		return "plant a trail to " + e.nameAt(m.Value)
	case MissionClearTrail:
		return "clear the trail of " + m.Value
	case MissionDeliverKey:
		return "deliver the private key of " + m.Person
	case MissionBankHack:
		return fmt.Sprintf("move %s from %s to %s", dollars(hackAmount(m)), m.Field, m.ToAccount)
	case MissionTraceHack:
		if m.Moment != nil {
			return "trace who broke in at " + FormatWorldTime(*m.Moment)
		}
	case MissionShutdown:
		return "take it down for an hour"
	case MissionClearRecord:
		return "clear the criminal record of " + m.Person
	case MissionGrades:
		return gradesWork(m)
	}
	return "steal " + m.File
}

// nameAt is an address for the player, with the name of the server there:
// the client who wants a server blamed says which, and where it is.
func (e *Env) nameAt(address string) string {
	if ip, ok := addr(address); ok {
		if s, found := e.World.ServerByIP(ip); found {
			return address + " (" + s.Name + ")"
		}
	}
	return address
}

// missionLeft says how much online time a contract has left.
func (e *Env) missionLeft(m store.Mission, run *store.Run) string {
	if m.Deadline == 0 || m.AcceptedAtExposure == nil {
		return "no deadline"
	}
	left := *m.AcceptedAtExposure + m.Deadline - run.ExposureSeconds
	if left <= 0 {
		return "out of time"
	}
	return fmt.Sprintf("%s of play left", FormatGameDuration(left))
}

// serverName names a server for the player, falling back to its id.
func (e *Env) serverName(id string) string {
	if s, ok := e.World.ServerByID(id); ok {
		return s.Name
	}
	return id
}

func (e *Env) missionCmd(ctx context.Context, c cmd) (Result, error) {
	// Only a hand-in carries more: the address a traced visitor came from.
	if len(c.args) != 2 && (len(c.args) != 3 || strings.ToLower(c.args[0]) != "submit") {
		return errorResult("Usage: mission accept <#>, mission submit <#> [<address>], mission abandon <#>, mission evidence <#>"), nil
	}
	number, err := strconv.Atoi(c.args[1])
	if err != nil || number < 1 {
		return errorResult("Usage: mission accept <#>"), nil
	}
	missions, err := e.Store.MissionsOfRun(ctx, c.run.ID)
	if err != nil {
		return Result{}, err
	}
	if number > len(missions) {
		return errorResult(fmt.Sprintf("There is no contract %d. `missions` lists them.", number)), nil
	}
	m := missions[number-1]

	// A contract that lapsed, on a file its owner no longer keeps or a trail
	// gone from the log, is withdrawn, whatever the player came to do with
	// it — unless it was done in time and they came to hand it in.
	if e.lapsed(m) {
		done := false
		if strings.ToLower(c.args[0]) == "submit" && m.State == store.MissionAccepted && !outOfTime(m, c.run) {
			if done, _, err = e.missionDone(ctx, c.run, m, number); err != nil {
				return Result{}, err
			}
		}
		if !done {
			return e.withdraw(ctx, c, m)
		}
	}

	switch strings.ToLower(c.args[0]) {
	case "accept":
		return e.missionAccept(ctx, c, m, missions)
	case "submit":
		return e.missionSubmit(ctx, c, m, number)
	case "abandon":
		return e.missionAbandon(ctx, c, m)
	case "evidence":
		return e.missionEvidence(ctx, c, m, number)
	default:
		return errorResult("Usage: mission accept <#>, mission submit <#> [<address>], mission abandon <#>, mission evidence <#>"), nil
	}
}

func (e *Env) missionAccept(ctx context.Context, c cmd, m store.Mission, all []store.Mission) (Result, error) {
	if m.State != store.MissionAvailable {
		return errorResult("That contract is not on the board."), nil
	}
	// An agent with a record is offered less, and paid less for what they
	// take on: the pay is agreed now, whatever the record comes to later.
	booked, err := e.standingEntries(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	switch e.holds(c.run, all, booked)[slices.IndexFunc(all, func(x store.Mission) bool { return x.ID == m.ID })] {
	case heldByFaction:
		f := e.clientFaction(m.Client)
		return errorResult(fmt.Sprintf("%s gives you no work from MEDIUM up while %s is hostile to you.", m.Client, factionNames[f])), nil
	case heldByRecord:
		return errorResult(fmt.Sprintf("That contract is not offered to you while %s hold a record on you.", e.World.Police.Org.Name)), nil
	}
	reward := paid(m.Reward, booked)
	// The evidence of a contract to frame somebody comes to the gateway with
	// it, and has to fit there before the contract is taken on.
	if ev, ok := e.evidenceOf(m); ok {
		free, err := e.diskFree(ctx, c.p.AccountID, c.run)
		if err != nil {
			return Result{}, err
		}
		if ev.SizeMB > free {
			return noRoom(fmt.Sprintf("the client's %s", ev.Name), ev.SizeMB, free), nil
		}
	}
	if c.run.Reputation < m.ReputationRequired {
		return errorResult(fmt.Sprintf("That contract wants a reputation of %d; yours is %d.",
			m.ReputationRequired, c.run.Reputation)), nil
	}
	held := 0
	for _, other := range all {
		if other.State == store.MissionAccepted {
			held++
		}
	}
	if held >= MaxAccepted {
		return errorResult(fmt.Sprintf("You are holding %d contracts already.", held)), nil
	}

	err = e.Store.AcceptMission(ctx, c.run.ID, m.ID, c.run.ExposureSeconds, e.Now(), reward)
	if errors.Is(err, store.ErrMissionMoved) {
		return errorResult("That contract is not on the board."), nil
	}
	if err != nil {
		return Result{}, err
	}
	// The contract comes with the address: a client who wants something from
	// a machine says which machine. This is one of the ways the list of
	// addresses grows. A key is the exception: the client names the
	// administrator and the organisation's machine that keeps the staff
	// list, and where the administrator keeps the key is the work.
	learnt := m.Target
	keyed, delivers := e.keyFor(m)
	if delivers {
		learnt = keyed.Key.Issuer.ID
	}
	if err := e.Store.LearnServer(ctx, c.run.ID, learnt); err != nil {
		return Result{}, err
	}
	if err := e.refillBoard(ctx, c.p.AccountID); err != nil {
		return Result{}, err
	}
	address := ""
	if s, ok := e.World.ServerByID(m.Target); ok {
		address = " at " + s.IP.String()
	}
	lines := []Line{{
		Text: fmt.Sprintf("Taken on: %s on %s%s, for %s. $%s on delivery.",
			e.missionWork(m), e.serverName(m.Target), address, m.Client, money(reward)),
		Kind: KindOK,
	}}
	if delivers {
		lines = []Line{
			{Text: fmt.Sprintf("Taken on: %s, the key to %s, for %s. $%s on delivery.",
				e.missionWork(m), keyed.Name, m.Client, money(reward)), Kind: KindOK},
			{Text: fmt.Sprintf("  Where %s keeps it is for you to find out. %s at %s keeps the staff list.",
				m.Person, keyed.Key.Issuer.Name, keyed.Key.Issuer.IP), Kind: KindDim},
		}
	}
	if s, ok := e.World.ServerByID(m.Target); ok && m.Kind == MissionGrades {
		lines = append(lines, Line{
			Text: fmt.Sprintf("  The client names the student, not the file: %s lists who is where. `edit` their marks, A to F, and the average follows.", s.TranscriptIndex),
			Kind: KindDim,
		})
	}
	if m.Kind == MissionClearRecord {
		lines = append(lines, Line{
			Text: fmt.Sprintf("  A day after a change it is put back from a backup kept on another machine, which the records' own files name. Clear it in both places: `record clear %s`.", m.Person),
			Kind: KindDim,
		})
	}
	if m.Kind == MissionShutdown {
		number := slices.IndexFunc(all, func(x store.Mission) bool { return x.ID == m.ID }) + 1
		lines = append(lines, Line{
			Text: fmt.Sprintf("  With root there, stop its services with `kill`: it goes down with the last. Hand it in once it has been down an hour: `mission submit %d`.", number),
			Kind: KindDim,
		})
	}
	if m.Kind == MissionTraceHack {
		number := slices.IndexFunc(all, func(x store.Mission) bool { return x.ID == m.ID }) + 1
		lines = append(lines, Line{
			Text: fmt.Sprintf("  Its log says where they came from. Follow them back to an address no server answers on, and hand that in: `mission submit %d <address>`. A wrong one loses the contract.", number),
			Kind: KindDim,
		})
	}
	if m.Kind == MissionBankHack {
		lines = append(lines, Line{
			Text: fmt.Sprintf("  `bank hack %s %d %s` there, with root: the money goes to the client, and the reward is your cut.",
				m.Field, hackAmount(m), m.ToAccount),
			Kind: KindDim,
		})
	}
	if m.Kind == MissionFrame {
		// The contract names the person, not the place: where their own
		// files are is for the player to find out.
		lines = append(lines, Line{
			Text: fmt.Sprintf("  The client sent %s to your gateway. Plant it among %s's own files: `plant %s <directory>`.",
				m.Evidence, m.Person, m.Evidence),
			Kind: KindDim,
		})
	}
	if m.Deadline > 0 {
		lines = append(lines, Line{
			Text: fmt.Sprintf("  %s of play to do it in.", FormatGameDuration(m.Deadline)),
			Kind: KindDim,
		})
	}
	return Result{Changed: true, Lines: lines}, nil
}

func (e *Env) missionSubmit(ctx context.Context, c cmd, m store.Mission, number int) (Result, error) {
	if m.State != store.MissionAccepted {
		return errorResult("That contract is not one of yours."), nil
	}
	// Out of time is out of time, whatever was done.
	if outOfTime(m, c.run) {
		return e.closeLate(ctx, c, m)
	}

	if len(c.args) == 3 && m.Kind != MissionTraceHack {
		return errorResult(fmt.Sprintf("Only a contract to trace somebody is handed in with an address: `mission submit %d`.", number)), nil
	}
	if len(c.args) == 3 {
		// A contract to trace somebody is done by the address they came
		// from, and the client gives one answer its chance.
		ip, ok := addr(c.args[2])
		if !ok {
			return errorResult(fmt.Sprintf("%q is not an address.", c.args[2])), nil
		}
		if ip.String() != m.Value {
			err := e.Store.FailMission(ctx, c.run.ID, m.ID, lostOn(m))
			if errors.Is(err, store.ErrMissionMoved) {
				return errorResult("That contract is not one of yours."), nil
			}
			if err != nil {
				return Result{}, err
			}
			if err := e.refillBoard(ctx, c.p.AccountID); err != nil {
				return Result{}, err
			}
			return Result{Changed: true, Lines: []Line{{
				Text: fmt.Sprintf("Nobody came from %s that night. The client takes the contract back.%s", ip, reputationFalls(c.run, m)), Kind: KindError,
			}}}, nil
		}
	} else {
		done, why, err := e.missionDone(ctx, c.run, m, number)
		if err != nil {
			return Result{}, err
		}
		if !done {
			return errorResult(why), nil
		}
	}
	// Closing the contract and paying for it are one step, and the contract
	// has to still be open for it: a second submit of the same work finds it
	// closed and is paid nothing.
	moves := e.contractMoves(m)
	err := e.Store.CompleteMission(ctx, c.run.ID, m.ID, m.Reward, store.Repute{Reputation: m.ReputationGain, Factions: moves})
	if errors.Is(err, store.ErrMissionMoved) {
		return errorResult("That contract is not one of yours."), nil
	}
	if err != nil {
		return Result{}, err
	}
	if err := e.refillBoard(ctx, c.p.AccountID); err != nil {
		return Result{}, err
	}
	lines := []Line{{Text: fmt.Sprintf("Delivered. $%s paid, and %s thinks better of you by %d.",
		money(m.Reward), m.Client, m.ReputationGain), Kind: KindOK}}
	if moved := movesText(c.run, moves); moved != "" {
		lines = append(lines, Line{Text: moved, Kind: KindDim})
		if war := e.warText(moves); war != "" {
			lines = append(lines, Line{Text: war, Kind: KindDim})
		}
	}
	return Result{Changed: true, Lines: lines}, nil
}

// missionDone reads the state of the run to decide whether a contract is
// done. Nothing the browser sends is believed: what counts is the copy on the
// gateway, or the file that is gone — and either must have happened after the
// contract was taken on.
func (e *Env) missionDone(ctx context.Context, run *store.Run, m store.Mission, number int) (bool, string, error) {
	switch m.Kind {
	case MissionSteal:
		files, err := e.Store.GatewayFiles(ctx, run.ID)
		if err != nil {
			return false, "", err
		}
		for _, f := range files {
			if f.Server != m.Target || f.Path != m.File {
				continue
			}
			if takenBefore(f, m) {
				return false, fmt.Sprintf("You had that copy before you took the contract. Take it again: `cp %s` on %s replaces it.",
					m.File, e.serverName(m.Target)), nil
			}
			return true, "", nil
		}
		return false, fmt.Sprintf("You do not have %s. `cp %s` on %s, with root.",
			m.File, m.File, e.serverName(m.Target)), nil

	case MissionDestroy:
		gone, err := e.Store.DeletedFiles(ctx, run.ID, m.Target, BackupAfter)
		if err != nil {
			return false, "", err
		}
		d, deleted := gone[m.File]
		if !deleted {
			return false, fmt.Sprintf("%s is still there. `rm %s` on %s, with root.",
				m.File, m.File, e.serverName(m.Target)), nil
		}
		// The file has to be gone when the contract is handed in, and a day
		// of play after it was destroyed its owner has it back — unless the
		// owner no longer keeps it at all.
		if d.Back && !e.lapsed(m) {
			return false, fmt.Sprintf("%s is back: its owner put it back from a backup. `rm %s` on %s, with root.",
				m.File, m.File, e.serverName(m.Target)), nil
		}
		if m.AcceptedAt != nil && d.At.Before(*m.AcceptedAt) {
			return false, "That was already gone before you took the contract.", nil
		}
		return true, "", nil

	case MissionChange:
		// A destroyed record reads nothing, whatever was written into it,
		// and its owner's copy, once it is back, holds none of that.
		gone, err := e.Store.DeletedFiles(ctx, run.ID, m.Target, BackupAfter)
		if err != nil {
			return false, "", err
		}
		if d, deleted := gone[m.File]; deleted && !d.Back {
			return false, fmt.Sprintf("%s was destroyed: a record that is gone reads nothing.", m.File), nil
		}
		edits, err := e.Store.FieldEdits(ctx, run.ID)
		if err != nil {
			return false, "", err
		}
		for _, ed := range edits {
			if ed.Server != m.Target || ed.Path != m.File || ed.Field != m.Field || ed.Value != m.Value {
				continue
			}
			if m.AcceptedAt != nil && ed.EditedAt.Before(*m.AcceptedAt) {
				return false, "That was written before you took the contract. Write it again.", nil
			}
			return true, "", nil
		}
		return false, fmt.Sprintf("%s in %s does not read %q yet. `edit %s %s=...` on %s, with root.",
			m.Field, m.File, m.Value, m.File, m.Field, e.serverName(m.Target)), nil

	case MissionPlantTrail:
		lines, err := e.Store.LogsOn(ctx, run.ID, m.Target)
		if err != nil {
			return false, "", err
		}
		for _, l := range lines {
			if !l.Wiped() && l.Edited() && l.SourceIP == m.Value &&
				(m.AcceptedAt == nil || !l.EditedAt.Before(*m.AcceptedAt)) {
				return true, "", nil
			}
		}
		return false, fmt.Sprintf("No line of yours in the log of %s says it came from %s yet. `log edit <#> %s` there, with root.",
			e.serverName(m.Target), m.Value, m.Value), nil

	case MissionClearTrail:
		s, ok := e.World.ServerByID(m.Target)
		if !ok {
			return false, "Nobody knows what that contract wanted.", nil
		}
		edits, err := e.Store.WorldLogEdits(ctx, run.ID)
		if err != nil {
			return false, "", err
		}
		left, lines := 0, 0
		for _, l := range s.Log {
			if l.From.String() != m.Value {
				continue
			}
			lines++
			ed, edited := edits[s.ID][l.When.Unix()]
			if !edited || ed.Source == m.Value || (m.AcceptedAt != nil && ed.EditedAt.Before(*m.AcceptedAt)) {
				left++
			}
		}
		// With none of their lines left in the log the trail went by itself:
		// nothing the player did turned it away.
		if lines == 0 {
			return false, fmt.Sprintf("Nothing in the log of %s leads back to %s any more.", s.Name, m.Value), nil
		}
		if left > 0 {
			return false, fmt.Sprintf("%d line(s) in the log of %s still lead back to %s. `log edit <#> <ip>` there, with root.",
				left, s.Name, m.Value), nil
		}
		return true, "", nil

	case MissionTraceHack:
		return false, fmt.Sprintf("Hand it in with the address they came from in the end: `mission submit %d <address>`.", number), nil

	case MissionClearRecord:
		return e.recordDone(ctx, run, m)

	case MissionGrades:
		return e.gradesDone(ctx, run, m)

	case MissionShutdown:
		// Down since the contract was taken on, and for the whole hour.
		list, err := e.Store.Shutdowns(ctx, run.ID)
		if err != nil {
			return false, "", err
		}
		var since *store.Shutdown
		for i, d := range list {
			if d.Server != m.Target || (m.AcceptedAt != nil && d.MadeAt.Before(*m.AcceptedAt)) {
				continue
			}
			if run.ExposureSeconds >= d.Back {
				return true, "", nil
			}
			since = &list[i]
		}
		if since == nil {
			return false, fmt.Sprintf("%s has not gone down since you took the contract on. Stop its services there, with root: `services`, then `kill`.", e.serverName(m.Target)), nil
		}
		return false, fmt.Sprintf("%s is down, and the client wants it down a whole hour: back in %s of play.",
			e.serverName(m.Target), FormatGameDuration(since.Back-run.ExposureSeconds)), nil

	case MissionBankHack:
		sent, err := e.sentFor(ctx, run, m)
		if err != nil {
			return false, "", err
		}
		if sent < hackAmount(m) {
			return false, fmt.Sprintf("%s of %s has reached account %s. `bank hack %s <amount> %s` on %s, with root.",
				dollars(sent), dollars(hackAmount(m)), m.ToAccount, m.Field, m.ToAccount, e.serverName(m.Target)), nil
		}
		return true, "", nil

	case MissionDeliverKey:
		files, err := e.Store.GatewayFiles(ctx, run.ID)
		if err != nil {
			return false, "", err
		}
		for _, f := range files {
			if f.Server != m.Target || f.Path != m.File {
				continue
			}
			if takenBefore(f, m) {
				return false, fmt.Sprintf("Your copy of %s's key was taken before the contract. Take it again: `cp %s` on %s replaces it.",
					m.Person, m.File, e.serverName(m.Target)), nil
			}
			if !keyFresh(f, run) {
				return false, fmt.Sprintf("Your copy of %s's key no longer works: there is a new one. Take it again.", m.Person), nil
			}
			return true, "", nil
		}
		return false, fmt.Sprintf("No copy of %s's private key is on your gateway yet.", m.Person), nil

	case MissionFrame:
		s, ok := e.World.ServerByID(m.Target)
		if !ok {
			return false, "Nobody knows what that contract wanted.", nil
		}
		person, ok := s.Person(m.Person)
		if !ok {
			return false, "Nobody knows what that contract wanted.", nil
		}
		planted, err := e.Store.PlantedEvidence(ctx, run.ID)
		if err != nil {
			return false, "", err
		}
		mine := map[string]bool{}
		for _, pl := range planted {
			if pl.MissionID == m.ID {
				mine[pl.Path] = true
			}
		}
		if len(mine) == 0 {
			return false, fmt.Sprintf("%s is still on your gateway. Plant it among %s's own files on %s, with root.",
				m.Evidence, m.Person, s.Name), nil
		}
		// What counts is a copy still standing among the person's files: one
		// planted anywhere else, or destroyed since, frames nobody.
		files, err := e.filesOnServer(ctx, run, s)
		if err != nil {
			return false, "", err
		}
		for _, f := range files {
			if f.Planted && mine[f.Path] && person.Holds(f.Path) {
				return true, "", nil
			}
		}
		return false, fmt.Sprintf("No copy of %s is among %s's own files. Another costs $%s: `mission evidence %d`.",
			m.Evidence, m.Person, money(evidencePrice(m)), number), nil
	}
	return false, "Nobody knows what that contract wanted.", nil
}

// lapsed reports whether a contract still open names a file its owner no
// longer keeps — a daily file older than a week of the game's clock — or a
// trail no line of the server's log leads back to any more.
func (e *Env) lapsed(m store.Mission) bool {
	if m.State != store.MissionAvailable && m.State != store.MissionAccepted {
		return false
	}
	s, ok := e.World.ServerByID(m.Target)
	if !ok {
		return false
	}
	switch m.Kind {
	case MissionSteal, MissionDestroy:
		return !slices.ContainsFunc(e.worldFiles(s), func(f world.File) bool { return f.Path == m.File })
	case MissionClearTrail:
		return !slices.ContainsFunc(s.Log, func(l world.LogLine) bool { return l.From.String() == m.Value })
	case MissionDeliverKey:
		_, ok := e.keyFor(m)
		return !ok
	case MissionBankHack:
		if s.Accounts == nil {
			return true
		}
		_, ok := s.Accounts.Account(m.Field)
		return !ok
	case MissionTraceHack:
		return slices.ContainsFunc(m.Route, func(id string) bool {
			_, ok := e.World.ServerByID(id)
			return !ok
		})
	case MissionClearRecord:
		if s.Criminal == nil {
			return true
		}
		_, ok := s.Criminal.Record(m.Person)
		return !ok
	case MissionGrades:
		_, ok := s.TranscriptOf(m.Person)
		return !ok
	}
	return false
}

// hackAmount is how much a contract to move money wants moved.
func hackAmount(m store.Mission) int64 {
	n, _ := strconv.ParseInt(m.Value, 10, 64)
	return n
}

// sentFor is the money the run has moved for a contract to move money since
// it was taken on: out of the account it names, to the client's.
func (e *Env) sentFor(ctx context.Context, run *store.Run, m store.Mission) (int64, error) {
	transfers, err := e.Store.Transfers(ctx, run.ID)
	if err != nil {
		return 0, err
	}
	var sent int64
	for _, t := range transfers {
		if t.Server == m.Target && t.Account == m.Field && t.ToAccount == m.ToAccount &&
			(m.AcceptedAt == nil || !t.MadeAt.Before(*m.AcceptedAt)) {
			sent += t.Amount
		}
	}
	return sent, nil
}

// keyFor is the server a contract to deliver a key names, while its key is
// still kept where the contract says.
func (e *Env) keyFor(m store.Mission) (*world.Server, bool) {
	if m.Kind != MissionDeliverKey {
		return nil, false
	}
	s, ok := e.World.ServerByID(m.Value)
	if !ok || s.Key == nil || s.Key.Holder.ID != m.Target || s.Key.Path != m.File {
		return nil, false
	}
	return s, true
}

// fileAt is the file of the catalogue at a path on a server.
func fileAt(s *world.Server, path string) (world.File, bool) {
	for _, f := range s.Files {
		if f.Path == path {
			return f, true
		}
	}
	return world.File{}, false
}

// withdraw closes a contract that lapsed, on a file its owner no longer keeps
// or a trail gone from the log: its client takes it back, and nothing is held
// against the player.
func (e *Env) withdraw(ctx context.Context, c cmd, m store.Mission) (Result, error) {
	err := e.Store.WithdrawMission(ctx, c.run.ID, m.ID)
	if errors.Is(err, store.ErrMissionMoved) {
		return errorResult("That contract is not on the board."), nil
	}
	if err != nil {
		return Result{}, err
	}
	if err := e.refillBoard(ctx, c.p.AccountID); err != nil {
		return Result{}, err
	}
	return Result{Changed: true, Lines: []Line{{
		Text: fmt.Sprintf("The client withdrew it: %s. Nothing is held against you.", e.goneText(m)),
		Kind: KindError,
	}}}, nil
}

// goneText says what a contract that lapsed lost: the file, the trail, the
// key, the account or the record it was about.
func (e *Env) goneText(m store.Mission) string {
	gone := fmt.Sprintf("%s is not on %s any more", m.File, e.serverName(m.Target))
	switch m.Kind {
	case MissionClearTrail:
		gone = fmt.Sprintf("nothing in the log of %s leads back to %s any more", e.serverName(m.Target), m.Value)
	case MissionDeliverKey:
		gone = fmt.Sprintf("%s's key is not kept where it was any more", m.Person)
	case MissionBankHack:
		gone = fmt.Sprintf("%s holds no account %s any more", e.serverName(m.Target), m.Field)
	case MissionTraceHack:
		gone = "the way the visitor came is not there any more"
	case MissionClearRecord:
		gone = fmt.Sprintf("%s keeps no record of %s any more", e.serverName(m.Target), m.Person)
	case MissionGrades:
		gone = fmt.Sprintf("%s keeps no transcript of %s any more", e.serverName(m.Target), m.Person)
	}
	return gone
}

// takenBefore reports whether a copy on the gateway was taken before the
// contract that wants it was taken on: it does not count for that contract,
// and taking it again replaces it with one that does.
func takenBefore(f store.GatewayFile, m store.Mission) bool {
	return m.AcceptedAt != nil && f.CopiedAt.Before(*m.AcceptedAt)
}

// doneByCopy reports whether a contract is done by a copy on the gateway: one
// to take a file, or a private key.
func doneByCopy(m store.Mission) bool {
	return m.Kind == MissionSteal || m.Kind == MissionDeliverKey
}

// outOfTime reports whether a contract held has run past its deadline on the
// clock of play.
func outOfTime(m store.Mission, run *store.Run) bool {
	return m.Deadline > 0 && m.AcceptedAtExposure != nil && run.ExposureSeconds > *m.AcceptedAtExposure+m.Deadline
}

// closeLate closes a contract that has run past its deadline, whatever the
// player came to do with it.
func (e *Env) closeLate(ctx context.Context, c cmd, m store.Mission) (Result, error) {
	err := e.Store.FailMission(ctx, c.run.ID, m.ID, lostOn(m))
	if errors.Is(err, store.ErrMissionMoved) {
		return errorResult("That contract is not one of yours."), nil
	}
	if err != nil {
		return Result{}, err
	}
	if err := e.refillBoard(ctx, c.p.AccountID); err != nil {
		return Result{}, err
	}
	return Result{Changed: true, Lines: []Line{
		{Text: "You are past the deadline. The contract is closed." + reputationFalls(c.run, m), Kind: KindError},
	}}, nil
}

// evidencePrice is what another copy of a contract's evidence costs: a
// quarter of what the contract pays.
func evidencePrice(m store.Mission) int64 { return m.Reward / 4 }

// missionEvidence buys another copy of a contract's evidence from the client,
// once every copy sent is planted: the price of having put one in the wrong
// place, or of having destroyed it.
func (e *Env) missionEvidence(ctx context.Context, c cmd, m store.Mission, number int) (Result, error) {
	if m.State != store.MissionAccepted {
		return errorResult("That contract is not one of yours."), nil
	}
	if m.Kind != MissionFrame {
		return errorResult("That contract came with no evidence."), nil
	}
	// A copy for a contract out of time would deliver nothing.
	if outOfTime(m, c.run) {
		return e.closeLate(ctx, c, m)
	}
	held, err := e.evidenceHeld(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	for _, h := range held {
		if h.mission.ID == m.ID {
			return errorResult(fmt.Sprintf("%s is still on your gateway. Plant that one first.", m.Evidence)), nil
		}
	}
	done, _, err := e.missionDone(ctx, c.run, m, number)
	if err != nil {
		return Result{}, err
	}
	if done {
		return errorResult(fmt.Sprintf("%s is among %s's own files already. Hand the contract in.", m.Evidence, m.Person)), nil
	}
	if ev, ok := e.evidenceOf(m); ok {
		free, err := e.diskFree(ctx, c.p.AccountID, c.run)
		if err != nil {
			return Result{}, err
		}
		if ev.SizeMB > free {
			return noRoom(fmt.Sprintf("another %s", ev.Name), ev.SizeMB, free), nil
		}
	}
	price := evidencePrice(m)
	bought, paid, err := e.Store.AnotherCopy(ctx, c.run.ID, m.ID, price, watch)
	if errors.Is(err, store.ErrMissionMoved) {
		return errorResult("That contract is not one of yours."), nil
	}
	if err != nil {
		return Result{}, err
	}
	if !bought {
		own := ownAccount(c.run)
		return errorResult(fmt.Sprintf("Another copy of %s costs $%s and you have %s.",
			m.Evidence, money(price), holdings(own.Clean, own.Dirty))), nil
	}
	return Result{Changed: true, Lines: append([]Line{
		{Text: fmt.Sprintf("The client sends another %s for $%s. It is on your gateway.", m.Evidence, money(price)), Kind: KindOK},
	}, paidLines(paid)...)}, nil
}

func (e *Env) missionAbandon(ctx context.Context, c cmd, m store.Mission) (Result, error) {
	if m.State != store.MissionAccepted {
		return errorResult("That contract is not one of yours."), nil
	}
	err := e.Store.FailMission(ctx, c.run.ID, m.ID, lostOn(m))
	if errors.Is(err, store.ErrMissionMoved) {
		return errorResult("That contract is not one of yours."), nil
	}
	if err != nil {
		return Result{}, err
	}
	if err := e.refillBoard(ctx, c.p.AccountID); err != nil {
		return Result{}, err
	}
	return Result{Changed: true, Lines: []Line{
		{Text: "Dropped. Whoever was paying will remember it." + reputationFalls(c.run, m), Kind: KindOK},
	}}, nil
}

// lostOn is what a contract closed undone — dropped, late, or done wrong —
// costs the run: the reputation it would have earned.
func lostOn(m store.Mission) store.Repute {
	return store.Repute{Reputation: -m.ReputationGain}
}

// reputationFalls says, as a sentence to follow another, what closing a
// contract undone did to the run's reputation, which never falls below
// nothing; empty when there was none to lose.
func reputationFalls(run *store.Run, m store.Mission) string {
	switch before := run.Reputation; {
	case before <= 0 || m.ReputationGain <= 0:
		return ""
	case before >= m.ReputationGain:
		return fmt.Sprintf(" Your reputation falls by %d, to %d.", m.ReputationGain, before-m.ReputationGain)
	default:
		return " Your reputation falls to 0."
	}
}

// CloseOverdue closes the contracts the player holds that have run past
// their deadline, each taking back the reputation it would have earned, and
// deals the board again. One that lapsed first — its file, trail or record
// gone — is withdrawn instead, and nothing is held against the player, as
// when they come to it themselves. It returns what the player is told, one
// line for each; nothing when none was overdue. A contract the player closed
// themselves meanwhile is left to them.
func (e *Env) CloseOverdue(ctx context.Context, account int64) ([]Line, error) {
	run, err := e.Store.ActiveRun(ctx, account)
	if err != nil || run == nil {
		return nil, err
	}
	missions, err := e.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	var lines []Line
	for i, m := range missions {
		if m.State != store.MissionAccepted || !outOfTime(m, run) {
			continue
		}
		if e.lapsed(m) {
			err := e.Store.WithdrawMission(ctx, run.ID, m.ID)
			if errors.Is(err, store.ErrMissionMoved) {
				continue
			}
			if err != nil {
				return lines, err
			}
			lines = append(lines, Line{
				Text: fmt.Sprintf("Contract #%d: the client withdrew it: %s. Nothing is held against you.", i+1, e.goneText(m)),
				Kind: KindError,
			})
			continue
		}
		err := e.Store.FailMission(ctx, run.ID, m.ID, lostOn(m))
		if errors.Is(err, store.ErrMissionMoved) {
			continue
		}
		if err != nil {
			return lines, err
		}
		lines = append(lines, Line{
			Text: fmt.Sprintf("Contract #%d ran past its deadline, and %s takes it back.%s", i+1, m.Client, reputationFalls(run, m)),
			Kind: KindError,
		})
		run.Reputation = max(run.Reputation-m.ReputationGain, 0)
	}
	if len(lines) > 0 {
		if err := e.refillBoard(ctx, account); err != nil {
			return lines, err
		}
	}
	return lines, nil
}
