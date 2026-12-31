// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// TestTheShippedFirstBoardShowsEveryKind: in the world that ships, a new
// agent's first board leads with one contract of every kind of work, the one
// to frame somebody naming the manager of the agent's own branch — the
// handbook and the browser tests count on it.
func TestTheShippedFirstBoardShowsEveryKind(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	env, _, accounts := engineEnvIn(t, w, "one", "two", "three", "four", "five")
	ctx := context.Background()
	for _, account := range accounts {
		if _, err := env.Execute(ctx, Player{AccountID: account, Username: "agent"}, "missions"); err != nil {
			t.Fatal(err)
		}
		run := mustRun(t, env, account)
		missions, err := env.Store.MissionsOfRun(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(missions) < 4 {
			t.Fatalf("run %d: the first board holds %d contracts", run.ID, len(missions))
		}
		for i, want := range []string{MissionSteal, MissionDestroy, MissionChange, MissionFrame} {
			if m := missions[i]; m.Kind != want || m.ReputationRequired != 0 {
				t.Errorf("run %d: contract %d is %s, needing %d, want %s a new agent can take",
					run.ID, i+1, m.Kind, m.ReputationRequired, want)
			}
		}
		// What an owner writes every day changes with the day, and a new
		// agent's first board is the one the handbook and the browser tests
		// count on: its theft and its destruction name files of the catalogue.
		for _, m := range missions[:2] {
			s, ok := w.ServerByID(m.Target)
			if !ok || !slices.ContainsFunc(s.Files, func(f world.File) bool { return f.Path == m.File }) {
				t.Errorf("run %d: the first board's %s names %s on %s, not a file of the catalogue", run.ID, m.Kind, m.File, m.Target)
			}
		}
		if m := missions[3]; m.Target != "meridian-branch" || m.Person != "Edwin Marr" || m.Evidence != "cash-count.xls" {
			t.Errorf("run %d: the frame is %s with %s on %s", run.ID, m.Person, m.Evidence, m.Target)
		}
	}
}

// TestEveryShippedProgramIsSetToWork: every program the shop sells opens a
// layer, is used by a command that exists, or is one of those that work by
// themselves — so `run` never tells a player that a program needing a
// command works by itself.
func TestEveryShippedProgramIsSetToWork(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	byItself := map[string]bool{traceTool: true, informantTool: true}
	names := map[string]bool{}
	for _, c := range commands {
		names[c.name] = true
	}
	for _, sw := range w.Software {
		_, opens := toolLayer[sw.ID]
		line, used := toolCommand[sw.ID]
		switch {
		case opens && used:
			t.Errorf("%s both opens a layer and is used by `%s`", sw.ID, line)
		case used && !names[strings.Fields(line)[0]]:
			t.Errorf("%s is used by `%s`, which is no command", sw.ID, line)
		case !opens && !used && !byItself[sw.ID]:
			t.Errorf("%s opens no layer, no command uses it, and it is not one that works by itself", sw.ID)
		}
	}
}

// TestEveryShippedOwnerWithSecretsWritesADailyFile: in the world that ships,
// every server that is not a public service and keeps a sensitive file also
// writes one a day, which the board can offer as work. The backup of
// criminal records is no work the board deals, and writes none.
func TestEveryShippedOwnerWithSecretsWritesADailyFile(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range w.Servers {
		secrets := slices.ContainsFunc(s.Files, func(f world.File) bool { return f.Sensitive })
		if s.BacksUp != nil {
			if len(s.Daily) > 0 {
				t.Errorf("%s keeps the backup of criminal records and writes a file a day, which no contract asks for", s.ID)
			}
			continue
		}
		if s.Type().Public() || !secrets {
			continue
		}
		if len(s.Daily) == 0 {
			t.Errorf("%s keeps sensitive files and writes none a day", s.ID)
		}
		for _, d := range s.Daily {
			if !d.Sensitive {
				t.Errorf("%s writes %s a day, which is not sensitive, so no contract asks for it", s.ID, d.Path)
			}
		}
	}
}

// TestTheShippedThirdPassBreakerBoughtEarlyLeavesTheFirstWorking: in the
// world that ships, the third PassBreaker needs more memory than a new
// gateway has, and buying it first does not stop the first from opening a
// password it reaches.
func TestTheShippedThirdPassBreakerBoughtEarlyLeavesTheFirstWorking(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	env, now, accounts := engineEnvIn(t, w, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	if err := env.Store.InstallSoftware(ctx, mustRun(t, env, p.AccountID).ID, "pass_breaker", 3); err != nil {
		t.Fatal(err)
	}
	e.Join(p.AccountID)
	say(t, env, p, ctx, "connect 172.16.10.9")
	*now = now.Add(Handshake)
	e.step(Tick, env.Now())
	if out := say(t, env, p, ctx, "run pass_breaker"); !strings.Contains(out, "PassBreaker v1 running against Meridian Savings, Branch Terminal") {
		t.Errorf("with the third PassBreaker bought on a new gateway:\n%s", out)
	}
}

// TestTheShippedBoardOffersWorkToAStuckAgent is the state a playtest got stuck
// in: a name of 5, the programs a gateway starts with, every file of the first
// band destroyed, and a board full of second-band work behind firewalls
// nothing the agent owns opens. The board gets work they can do.
func TestTheShippedBoardOffersWorkToAStuckAgent(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	env, _, accounts := engineEnvIn(t, w, "agent")
	ctx := context.Background()
	run := mustRun(t, env, accounts[0])
	contract := func(kind, target, file string, reputation int) store.Mission {
		return store.Mission{
			RunID: run.ID, Kind: kind, Target: target, File: file, Client: "Somebody",
			Difficulty: "EASY", Reward: 2000, ReputationRequired: reputation, ReputationGain: 2,
			State: store.MissionAvailable, CreatedAt: env.Now(),
		}
	}
	// The name earned on work done before.
	if err := env.Store.AddMissions(ctx, []store.Mission{contract(MissionSteal, "meridian-branch", "/data/daybook.db", 0)}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AcceptMission(ctx, run.ID, 1, 0, env.Now(), 500); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.CompleteMission(ctx, run.ID, 1, 500, store.Repute{Reputation: 5}); err != nil {
		t.Fatal(err)
	}
	for _, s := range w.Servers {
		if s.Type().Public() || s.Security > 2 {
			continue
		}
		for _, f := range s.Files {
			if f.Sensitive {
				if err := env.Store.DeleteFile(ctx, run.ID, s.ID, f.Path, env.Now()); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	var board []store.Mission
	for _, target := range [][2]string{
		{"halberd-main", "/data/staff.db"}, {"pell-relay-west", "/data/billing.db"}, {"ellis-cs", "/academic/records.db"},
	} {
		board = append(board, contract(MissionSteal, target[0], target[1], 3), contract(MissionDestroy, target[0], target[1], 3))
	}
	if err := env.Store.AddMissions(ctx, board); err != nil {
		t.Fatal(err)
	}

	run = mustRun(t, env, accounts[0])
	missions, _, err := env.fillBoard(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	k := env.kitOf(run)
	for _, m := range missions {
		if env.workable(run, k, m) {
			return
		}
	}
	t.Errorf("the stuck agent's board holds no work they can do: %+v", missions)
}

// TestEveryShippedLayerHasAProgramThatReachesIt: in the world that ships,
// every layer of every server is opened by some version the shop sells, so no
// server is out of reach for good; and every server of the first two bands —
// security four and below — falls to the first version of each program.
func TestEveryShippedLayerHasAProgramThatReachesIt(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	opener := map[Layer]string{}
	for id, layer := range toolLayer {
		opener[layer] = id
	}
	for _, s := range w.Servers {
		if s.Type().Public() {
			continue
		}
		layers := []Layer{LayerPassword}
		if s.Encryption {
			layers = append(layers, LayerEncryption)
		}
		if s.Proxy {
			layers = append(layers, LayerProxy)
		}
		if s.Firewall {
			layers = append(layers, LayerFirewall)
		}
		if s.Monitor {
			layers = append(layers, LayerMonitor)
		}
		for _, layer := range layers {
			sw, ok := w.SoftwareByID(opener[layer])
			if !ok {
				t.Fatalf("the shop sells nothing that opens the %s layer", layer)
			}
			last := sw.Versions[len(sw.Versions)-1]
			if !last.Reaches(s.Security) {
				t.Errorf("%s (security %d): no version of %s reaches its %s layer", s.ID, s.Security, sw.Name, layer)
			}
			if first := sw.Versions[0]; s.Security <= 4 && !first.Reaches(s.Security) {
				t.Errorf("%s (security %d): %s v1 does not reach its %s layer", s.ID, s.Security, sw.Name, layer)
			}
		}
	}
}

// TestTheShippedBankAccountsAreMediumWork: in the world that ships, the
// accounts a bank holds are on a bank's server of the MEDIUM band only —
// none where a new agent starts — and all of them together hold about
// $15,000 at the start of a day.
func TestTheShippedBankAccountsAreMediumWork(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, s := range w.Servers {
		if s.Accounts == nil {
			continue
		}
		if s.Security < difficulties[2].minSecurity || s.Security > difficulties[2].maxSecurity {
			t.Errorf("%s holds accounts at security %d, outside the MEDIUM band", s.ID, s.Security)
		}
		for _, a := range s.Accounts.List {
			total += a.Balance
		}
	}
	if total < 14000 || total > 16000 {
		t.Errorf("the shipped accounts hold $%d a day in all, want about $15,000", total)
	}
}

// TestTheShippedRecordsAreMediumAndHardWork: in the world that ships, the
// criminal records are kept on a server of the MEDIUM band and on one of the
// HARD band, each backed up to a server of its own organisation a step less
// defended, which a file of the records server gives the address of.
func TestTheShippedRecordsAreMediumAndHardWork(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	bands := map[string]int{}
	for _, s := range w.Servers {
		if s.Criminal == nil {
			continue
		}
		for _, d := range difficulties {
			if s.Security >= d.minSecurity && s.Security <= d.maxSecurity {
				bands[d.name]++
			}
		}
		if b := s.Criminal.Backup; b.Security != s.Security-1 {
			t.Errorf("%s at security %d is backed up to %s at %d, want a step less", s.ID, s.Security, b.ID, b.Security)
		}
		if !slices.ContainsFunc(s.Files, func(f world.File) bool { return slices.Contains(f.Reveals, s.Criminal.Backup) }) {
			t.Errorf("no file of %s gives the address of its backup, %s", s.ID, s.Criminal.Backup.ID)
		}
	}
	if len(bands) != 2 || bands["MEDIUM"] != 1 || bands["HARD"] != 1 {
		t.Errorf("records are kept in the bands %v, want one MEDIUM and one HARD", bands)
	}
}

// TestTheShippedTranscriptsAreEasyWork: in the world that ships, students'
// transcripts are kept on a server of the EASY band only, where a client may
// want some averages raised and some brought down.
func TestTheShippedTranscriptsAreEasyWork(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	kept, raised, lowered := 0, 0, 0
	for _, s := range w.Servers {
		for _, f := range s.Files {
			if f.Transcript == "" {
				continue
			}
			kept++
			if s.Security < difficulties[1].minSecurity || s.Security > difficulties[1].maxSecurity {
				t.Errorf("%s keeps %s's transcript at security %d, outside the EASY band", s.ID, f.Transcript, s.Security)
			}
			values := map[string]string{}
			for _, field := range f.Fields {
				values[field.Name] = field.Value
			}
			ups, downs := gradeTargets(marked(values, f))
			if len(ups) > 0 {
				raised++
			}
			if len(downs) > 0 {
				lowered++
			}
		}
	}
	if kept == 0 || raised == 0 || lowered == 0 {
		t.Errorf("%d transcripts shipped, %d to raise and %d to bring down", kept, raised, lowered)
	}
}

// TestEveryShippedPersonCanBeWorkedOn: in the world that ships, everybody
// the servers name has a personality and weak points for social engineering
// to lean its draws on.
func TestEveryShippedPersonCanBeWorkedOn(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	people := 0
	for _, s := range w.Servers {
		for _, p := range s.People {
			people++
			if p.Personality == "" {
				t.Errorf("%s on %s cannot be worked on", p.Name, s.ID)
			}
		}
	}
	if people < 11 {
		t.Errorf("the world ships %d people", people)
	}
}

// bandModem is the modem a band's work asks for: the one a new gateway comes
// with for TRIVIAL work, and from EASY up one of the shop's, a step faster
// for every band.
func bandModem(security int) int {
	switch {
	case security <= 2:
		return StartGateway.ModemMbps
	case security <= 4:
		return 250 * world.MbpsPerGbps
	case security <= 6:
		return 1000 * world.MbpsPerGbps
	case security <= 8:
		return 2500 * world.MbpsPerGbps
	}
	return 10000 * world.MbpsPerGbps
}

// window is how long a connection to a server has before it is lost: until
// an administrator cuts it, on a server anybody watches, or until the trace
// reaches the gateway.
func window(c *Connection) time.Duration {
	tr := newTrace(c, stanceOf(nil, c.Target), StartGateway.Security, func(string) bool { return false }, time.Time{})
	if tr.admin {
		return time.Duration(float64(tr.TraceTime()) * AdminKicks)
	}
	return tr.TraceTime()
}

// TestTheShippedFilesComeDownInTime: the biggest sensitive file of every
// shipped server comes down before the connection is lost, at the modem its
// band asks for, through two relays and with any monitor masked — the work
// of each band is a matter of a faster modem, not of luck.
func TestTheShippedFilesComeDownInTime(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	var relays []*world.Server
	for _, s := range w.Servers {
		if s.Type() == world.TypeISP && len(relays) < 2 {
			relays = append(relays, s)
		}
	}
	if len(relays) < 2 {
		t.Fatal("the world has no two relays to route through")
	}
	for _, s := range w.Servers {
		biggest := 0
		for _, f := range s.Files {
			if f.Sensitive {
				biggest = max(biggest, f.SizeMB)
			}
		}
		for _, d := range s.Daily {
			if d.Sensitive {
				biggest = max(biggest, d.SizeMB)
			}
		}
		if biggest == 0 {
			continue
		}
		c := &Connection{Target: s, Route: relays, open: map[Layer]bool{LayerMonitor: true}}
		if took, left := TransferTime(biggest, bandModem(s.Security)), window(c); took >= left {
			t.Errorf("%s: %d MB takes %v at %d Mbps, and the connection is lost after %v",
				s.ID, biggest, took, bandModem(s.Security), left)
		}
	}
}

// TestAShippedFirstBoardFitsANewGateway: every file a new agent's first board
// asks to be taken fits the disk a new gateway has, and comes down at its
// modem before a trace through no relay at all reaches the gateway.
func TestAShippedFirstBoardFitsANewGateway(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	env, _, accounts := engineEnvIn(t, w, "one", "two", "three", "four", "five", "six")
	ctx := context.Background()
	taken := 0
	for _, account := range accounts {
		if _, err := env.Execute(ctx, Player{AccountID: account, Username: "agent"}, "missions"); err != nil {
			t.Fatal(err)
		}
		run := mustRun(t, env, account)
		free, err := env.diskFree(ctx, account, run)
		if err != nil {
			t.Fatal(err)
		}
		missions, err := env.Store.MissionsOfRun(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range missions {
			if m.Kind != MissionSteal {
				continue
			}
			s, _ := w.ServerByID(m.Target)
			f, ok := fileAt(s, m.File)
			if !ok {
				f.SizeMB = dailySize(s, m.File)
			}
			taken++
			if f.SizeMB > free {
				t.Errorf("%s on %s is %d MB, and a new gateway has %d MB free", m.File, s.ID, f.SizeMB, free)
			}
			c := &Connection{Target: s, open: map[Layer]bool{}}
			if took, left := TransferTime(f.SizeMB, StartGateway.ModemMbps), window(c); took >= left {
				t.Errorf("%s on %s takes %v to come down, and the trace arrives after %v", m.File, s.ID, took, left)
			}
		}
	}
	if taken == 0 {
		t.Fatal("no first board asked for a file to be taken, so this shows nothing")
	}
}

// dailySize is the size of the daily file of a server a path names on some
// day, 0 for none.
func dailySize(s *world.Server, path string) int {
	for _, d := range s.Daily {
		prefix, suffix, _ := strings.Cut(d.Path, world.DateMark)
		if strings.HasPrefix(path, prefix) && strings.HasSuffix(path, suffix) {
			return d.SizeMB
		}
	}
	return 0
}

// TestTheHandbookListsEveryPage: the handbook's first page lists every other
// page of it, each once, and nothing that is not there.
func TestTheHandbookListsEveryPage(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	help, ok := w.ServerByID("darknode-help")
	if !ok {
		t.Fatal("the shipped world has no handbook")
	}
	var pages []string
	start := ""
	for _, f := range help.Files {
		if strings.HasPrefix(f.Path, "/help/") {
			pages = append(pages, f.Path)
		}
		if f.Path == "/help/start.txt" {
			start = f.Content
		}
	}
	var listed []string
	for _, line := range strings.Split(start, "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && strings.HasPrefix(fields[0], "/help/") {
			listed = append(listed, fields[0])
		}
	}
	want := slices.DeleteFunc(slices.Clone(pages), func(p string) bool { return p == "/help/start.txt" })
	got := slices.Clone(listed)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) || len(slices.Compact(slices.Clone(got))) != len(got) {
		t.Errorf("the first page lists %v, want every other page once: %v", listed, want)
	}
}
