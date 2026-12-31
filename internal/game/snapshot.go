// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Snapshot is the whole state the client is shown, sent when its stream opens
// and after a resync. Everything that happens afterwards reaches the browser
// as a delta.
type Snapshot struct {
	Seq       uint64      `json:"seq"`
	Account   AccountView `json:"account"`
	WorldTime time.Time   `json:"world_time"`
	// News is what is going on in the world, the same for every player.
	News NewsView `json:"news"`
	Run  *RunView `json:"run"`
	// Ended is how the last run ended, while there is no run to play: what a
	// player who comes back to a run that is over is shown, until they start
	// another. Null while a run is under way, and before the first one.
	Ended *EndedView `json:"ended"`
}

// EndedView is how the last run ended, and what it came to.
type EndedView struct {
	// Reason says why, in the game's words. It is empty for a run that ended
	// before the reason was written down.
	Reason string `json:"reason"`
	// At is the world time the run ended.
	At         time.Time `json:"at"`
	Reputation int       `json:"reputation"`
	// Contracts is how many contracts were done, and Paid what they paid.
	Contracts int   `json:"contracts"`
	Paid      int64 `json:"paid"`
	// TimeOnline is how long the run was played, in the game's time, written
	// the way the game writes it.
	TimeOnline string `json:"time_online"`
}

// endReasons say why a run ended. Each is true of every way its ending comes
// about: the arrest a federal target makes at the last link before the
// gateway is still the trail in the logs followed home.
var endReasons = map[string]string{
	store.OutcomeBusted: "The trace reached your gateway.",
	store.OutcomeArrest: "An investigation followed the trail you left in the logs. They have you.",
	store.OutcomeDebt:   "The second window on your debt ran out.",
	store.OutcomePrison: "The police booked you a third time, and locked you up.",
}

// WithSeq returns a copy of the snapshot numbered seq.
func (s Snapshot) WithSeq(seq uint64) Delta { s.Seq = seq; return s }

// AccountView is the signed-in account.
type AccountView struct {
	Username string `json:"username"`
}

// RunView is the active run, or nil in the snapshot when there is none.
type RunView struct {
	Reputation      int            `json:"reputation"`
	ExposureSeconds int64          `json:"exposure_seconds"`
	Balance         BalanceView    `json:"balance"`
	Gateway         GatewayView    `json:"gateway"`
	Software        []SoftwareView `json:"software"`
	// Known are the servers the run has the address of: what `servers`
	// lists, and what a line typed in the terminal can be completed with.
	Known []KnownView `json:"known"`
	// Route are the relays chosen for the next connection, in order from the
	// gateway outwards.
	Route []ServerView `json:"route"`
	// Connection is the live connection, or null when there is none.
	Connection *ConnectionView `json:"connection"`
	// Trace is the trace coming down the route, or null when none runs. It
	// outlives the connection: being thrown off the target does not stop it.
	Trace *TraceView `json:"trace"`
	// Target is the server the player is connected to, its files and its
	// log, or null while there is no connection up.
	Target *TargetView `json:"target"`
	// Contracts are the board and the player's own contracts, as `missions`
	// lists them, or null for a run whose board has not been dealt yet.
	Contracts []ContractView `json:"contracts"`
	// Accounts are the run's bank accounts, as `bank` lists them.
	Accounts []BankAccountView `json:"accounts"`
	// Money is what `bank` says of dirty money beside the accounts.
	Money MoneyView `json:"money"`
	// Shop is the catalogue as the shop sells it to this run.
	Shop []ShopItemView `json:"shop"`
	// Upgrades are the parts the shop sells that are bigger than the
	// gateway's own.
	Upgrades UpgradesView `json:"upgrades"`
	// GatewayAt is where the run's gateway stands on the world map.
	GatewayAt MapPoint `json:"gateway_at"`
	// GatewayFiles are the copies on the gateway, as `gateway` lists them.
	GatewayFiles []GatewayFileView `json:"gateway_files"`
	// Investigations are the walks following the run's break-ins, for a run
	// with the Informant; null without it.
	Investigations []InvestigationView `json:"investigations"`
	// Probe is AddressProbe at work, or null.
	Probe *ProbingView `json:"probe"`
	// Record is the agent's own record, once the police have booked them;
	// null before.
	Record *OwnRecordView `json:"record"`
	// Factions are the four factions as they see the run, and FactionKept
	// how many offers on the board the hostile ones keep from it.
	Factions    []FactionView `json:"factions"`
	FactionKept int           `json:"faction_kept"`
	// News is what the news means for the run.
	News RunNewsView `json:"news"`
}

// MapPoint is a place on the world map, each coordinate from 0 to 100.
type MapPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// gatewaySeed keeps the draw of a gateway's place apart from every other draw
// made from a run's number.
const gatewaySeed = 0x6761746577617921

// gatewayAt is where a run's gateway stands on the world map: a place of its
// own for every run, the same each time the run is drawn, and never closer to
// a server than two servers may stand to each other. It is only a place on
// the map: no time and no trace depends on it.
func (e *Env) gatewayAt(runID int64) MapPoint {
	dice := rand.New(rand.NewPCG(uint64(runID), gatewaySeed))
	var best MapPoint
	bestGap := -1.0
	for range 64 {
		p := MapPoint{X: math.Round((5+dice.Float64()*90)*10) / 10, Y: math.Round((5+dice.Float64()*90)*10) / 10}
		gap := math.Inf(1)
		for _, s := range e.World.Servers {
			gap = min(gap, math.Hypot(p.X-s.Location.X, p.Y-s.Location.Y))
		}
		if gap >= world.MinSpacing {
			return p
		}
		if gap > bestGap {
			best, bestGap = p, gap
		}
	}
	return best
}

// ServerView is a server as the player knows it: the address and the name,
// which is all one sees without probing it.
type ServerView struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
}

// KnownView is a server the run has the address of, with what probing it
// showed and whether the run holds root on it.
type KnownView struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
	// Probe is what probing the server showed, or null until it is probed:
	// an address on its own tells a player nothing more than its name.
	Probe *ProbeView `json:"probe"`
	Root  bool       `json:"root"`
	// Public says it is a public service: open to read, traced by nobody,
	// and no relay for a break-in. That is no secret a probe has to find: a
	// public service says so to anybody who connects.
	Public bool `json:"public"`
	// X and Y are where the server stands on the world map, each from 0 to
	// 100: the map shows the servers the run knows, and only those.
	X float64 `json:"x"`
	Y float64 `json:"y"`
	// Down is how long the server is down yet, in the game's time, or empty
	// while it is up.
	Down string `json:"down,omitempty"`
	// Marks are what is going on at the server now, out of the ordinary.
	Marks []MarkView `json:"marks,omitempty"`
	// server is the server's id, for the terminal's own use.
	server string
}

// ProbeView is what a probe shows of a server: its type, its security, and
// the layers in front of it in the order they are opened, the monitor last.
// A public service has none: it is open to read, and nothing there traces.
type ProbeView struct {
	Type     string   `json:"type"`
	Security int      `json:"security"`
	Public   bool     `json:"public"`
	Layers   []string `json:"layers"`
}

// probeView is what a probe of the server shows.
func probeView(s *world.Server) *ProbeView {
	p := &ProbeView{Type: string(s.Type()), Security: s.Security, Public: s.Type().Public(), Layers: []string{}}
	if p.Public {
		return p
	}
	for _, layer := range allLayers {
		if hasLayer(s, layer) {
			p.Layers = append(p.Layers, string(layer))
		}
	}
	return p
}

// layersText says what stands in front of the server, as the terminal says it.
func (p *ProbeView) layersText() string {
	if p.Public {
		return "open to read, no trace"
	}
	return strings.Join(p.Layers, " + ")
}

// knownViews are the servers the run has the address of. The `servers` list
// is written from the same views, so the terminal and the panel never tell a
// server differently. down is how long each server that is down is down yet,
// and paid the events whose bounty the run was paid.
func (e *Env) knownViews(r *store.Run, down map[string]int64, paid map[int64]bool) []KnownView {
	events := e.events()
	out := make([]KnownView, 0, len(r.Known))
	for _, k := range r.Known {
		s, ok := e.World.ServerByID(k.Server)
		if !ok {
			continue // a server removed from the catalogue since the run began
		}
		v := KnownView{
			IP: s.IP.String(), Name: s.Name, Root: holdsRoot(r, s.ID), Public: s.Type().Public(),
			X: s.Location.X, Y: s.Location.Y, server: s.ID,
			Marks: marksOf(events, r, paid, s, k.Probed),
		}
		if k.Probed {
			v.Probe = probeView(s)
		}
		if left := down[s.ID]; left > 0 {
			v.Down = FormatGameDuration(left)
		}
		out = append(out, v)
	}
	return out
}

// ConnectionView is the live connection.
type ConnectionView struct {
	Target ServerView   `json:"target"`
	Route  []ServerView `json:"route"`
	State  string       `json:"state"`
	Root   bool         `json:"root"`
	// Public says the target is a public service: what it publishes is open
	// to read, and nothing there traces the player.
	Public bool `json:"public"`
	// Layers are the target's defences and whether each one is open.
	Layers []LayerView `json:"layers"`
	// Services are what runs on the target, for a player with root there
	// to stop; none on a public service.
	Services []ServiceView `json:"services,omitempty"`
	// Tools are the programs at work on the connection.
	Tools []ToolView `json:"tools"`
	// Transfer is the file coming down the line, or null.
	Transfer *TransferView `json:"transfer"`
}

// TransferView is a copy on its way to the gateway.
type TransferView struct {
	Path   string  `json:"path"`
	SizeMB int     `json:"size_mb"`
	Left   float64 `json:"left_seconds"`
}

// TraceView is how far a trace has come. Without the TraceMeter the progress
// is rounded to quarters and the rest is left out: a player who has not
// bought the program knows roughly, not exactly.
type TraceView struct {
	Progress float64 `json:"progress"`
	Exact    bool    `json:"exact"`
	Hop      int     `json:"hop"`
	HopName  string  `json:"hop_name"`
	Left     float64 `json:"left_seconds"`
	// Walked is how many links back from the target the trace has come, as
	// far as the player may know: to the machine it stands on with the
	// TraceMeter, or the share of the way its quarters show without it.
	Walked int `json:"walked"`
}

// LayerView is one of a server's defences.
type LayerView struct {
	Name string `json:"name"`
	Open bool   `json:"open"`
	// Key, for a key layer, is whose key it takes and the file it is.
	Key *KeyLayerView `json:"key,omitempty"`
	// Cipher, for an encrypted login still shut, is what it reads as and
	// how many wrong answers it still takes.
	Cipher *CipherView `json:"cipher,omitempty"`
}

// CipherView is an encrypted login as the player sees it.
type CipherView struct {
	Text string `json:"text"`
	Left int    `json:"left"`
}

// KeyLayerView is what a key layer asks for: the administrator's private
// key, the file at Path on their own machine.
type KeyLayerView struct {
	Admin string `json:"admin"`
	Path  string `json:"path"`
}

// ToolView is a program at work, with how far it has got and how long it has
// left at the share of the processor it is getting now.
type ToolView struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Version  int     `json:"version"`
	Progress float64 `json:"progress"`
	Left     float64 `json:"left_seconds"`
}

// serverView describes one server to the browser.
func serverView(s *world.Server) ServerView {
	return ServerView{IP: s.IP.String(), Name: s.Name}
}

// serverViews describes a list of servers to the browser.
func serverViews(servers []*world.Server) []ServerView {
	out := make([]ServerView, 0, len(servers))
	for _, s := range servers {
		out = append(out, serverView(s))
	}
	return out
}

// BalanceView is the money in the primary account.
type BalanceView struct {
	Clean int64 `json:"clean"`
	Dirty int64 `json:"dirty"`
}

// MoneyView is what `bank` says of dirty money beside the accounts.
type MoneyView struct {
	// Attention is the bank's attention to the dirty money spent, as `bank`
	// says it, or empty where `bank` says nothing of it.
	Attention string `json:"attention"`
	// Laundering is the money being laundered, oldest first.
	Laundering []LaunderingView `json:"laundering"`
	// Fee and Time are what laundering costs: the share it keeps, in
	// percent, and how long it takes, in the game's time.
	Fee  int    `json:"fee"`
	Time string `json:"time"`
}

// LaunderingView is dirty money on its way back clean.
type LaunderingView struct {
	Amount int64 `json:"amount"`
	// Back is what comes back clean.
	Back int64 `json:"back"`
	// Left is how long it still takes, in the game's time.
	Left string `json:"left"`
}

// GatewayView is the player's hardware.
type GatewayView struct {
	CPUMHz    int `json:"cpu_mhz"`
	RAMMB     int `json:"ram_mb"`
	ModemMbps int `json:"modem_mbps"`
	StorageMB int `json:"storage_mb"`
	// UsedMB is the room on the disk the programs, the copies and the
	// evidence take.
	UsedMB   int `json:"used_mb"`
	NICCount int `json:"nic_count"`
	Security int `json:"security"`
}

// SoftwareView is one installed program.
type SoftwareView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version int    `json:"version"`
	// Opens is the layer the program opens, empty for one that does
	// something else.
	Opens string `json:"opens"`
	// Reach is the best-defended server this version works on, by its
	// security level; 0 is every server.
	Reach int `json:"reach"`
	// Usable marks the version `run` sets to work: the newest the gateway
	// can run, or the newest there is when it can run none.
	Usable bool `json:"usable"`
}

// Snapshot builds the player's current state.
func (e *Env) Snapshot(ctx context.Context, p Player) (Snapshot, error) {
	s := Snapshot{
		Account:   AccountView{Username: p.Username},
		WorldTime: e.Clock.Now(e.Now()).UTC(),
	}
	news, err := e.newsView(ctx)
	if err != nil {
		return s, err
	}
	s.News = news
	run, err := e.RunState(ctx, p)
	if err != nil {
		return s, err
	}
	s.Run = run
	if run != nil {
		return s, nil
	}
	ended, err := e.Store.LastRun(ctx, p.AccountID)
	if err != nil || ended == nil {
		return s, err
	}
	s.Ended = &EndedView{
		Reason:     endReasons[ended.Outcome],
		At:         e.Clock.Now(ended.EndedAt).UTC(),
		Reputation: ended.Reputation,
		Contracts:  ended.Contracts,
		Paid:       ended.Paid,
		TimeOnline: FormatGameDuration(ended.ExposureSeconds),
	}
	return s, nil
}

// RunState builds the view of the player's active run, or nil when there is
// none. It is what a run delta carries, and part of a snapshot.
func (e *Env) RunState(ctx context.Context, p Player) (*RunView, error) {
	r, err := e.Store.ActiveRun(ctx, p.AccountID)
	if err != nil || r == nil {
		return nil, err
	}
	v := &RunView{
		Reputation:      r.Reputation,
		ExposureSeconds: r.ExposureSeconds,
		Gateway: GatewayView{
			CPUMHz: r.Gateway.CPUMHz, RAMMB: r.Gateway.RAMMB, ModemMbps: r.Gateway.ModemMbps,
			StorageMB: r.Gateway.StorageMB, NICCount: r.Gateway.NICCount, Security: r.Gateway.Security,
		},
		Software:  []SoftwareView{},
		Accounts:  e.bankViews(r),
		Shop:      e.shopViews(r),
		Upgrades:  e.upgradeViews(r),
		GatewayAt: e.gatewayAt(r.ID),
		Factions:  factionViews(e.events(), r),
	}
	if v.GatewayFiles, err = e.gatewayFileViews(ctx, r); err != nil {
		return nil, err
	}
	if v.Gateway.UsedMB, err = e.diskUsed(ctx, r); err != nil {
		return nil, err
	}
	down, err := e.downNow(ctx, r)
	if err != nil {
		return nil, err
	}
	paid, err := e.bountiesPaid(ctx, r)
	if err != nil {
		return nil, err
	}
	v.Known = e.knownViews(r, down, paid)
	v.News = e.runNews(r, paid)
	if v.Money, err = e.moneyView(ctx, r); err != nil {
		return nil, err
	}
	if v.Investigations, err = e.investigationViews(ctx, r); err != nil {
		return nil, err
	}
	// The board is only read here, never dealt: dealing writes, and it is
	// done when the run starts, whenever a contract moves, and whenever time
	// changes what it may hold.
	missions, err := e.Store.MissionsOfRun(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	if len(missions) > 0 {
		planted, err := e.Store.PlantedEvidence(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		if v.Contracts, err = e.contractViews(ctx, r, missions, planted); err != nil {
			return nil, err
		}
	}
	if v.Record, err = e.ownRecordView(ctx, r, missions); err != nil {
		return nil, err
	}
	entries := 0
	if v.Record != nil {
		entries = v.Record.Standing
	}
	v.FactionKept = kept(e.holds(r, missions, entries), heldByFaction)
	for _, a := range r.Accounts {
		if a.Primary {
			v.Balance = BalanceView{Clean: a.Clean, Dirty: a.Dirty}
		}
	}
	for _, i := range r.Software {
		name, reach, usable := i.Software, 0, false
		if sw, ok := e.World.SoftwareByID(i.Software); ok {
			name = sw.Name
			if v, ok := sw.Version(i.Version); ok {
				reach = v.Reach
			}
			usable = usableVersion(r, sw) == i.Version
		}
		v.Software = append(v.Software, SoftwareView{
			ID: i.Software, Name: name, Version: i.Version, Opens: string(toolLayer[i.Software]), Reach: reach,
			Usable: usable,
		})
	}
	// The route and the connection are live: they are the loop's, not the
	// database's, and a run has them only while somebody is playing it.
	if e.Engine != nil {
		v.Route = serverViews(e.Engine.Route(p.AccountID))
		v.Connection = e.Engine.ConnectionView(p.AccountID)
		v.Probe = e.Engine.ProbingView(p.AccountID)
		v.Trace = e.Engine.TraceView(p.AccountID)
		if v.Target, err = e.targetView(ctx, r, v.Connection); err != nil {
			return nil, err
		}
	} else {
		v.Route = []ServerView{}
	}
	return v, nil
}
