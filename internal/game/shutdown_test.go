// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// TestAShutdownTakesTheServerDown: with root, `shutdown` writes the act in
// the server's log, takes the server down for an hour of play and the
// player's connection with it, and an investigation follows. While it is
// down it answers nothing — no connection, no route through it, no probe —
// and `servers` and the panel say so; an hour later it answers again.
func TestAShutdownTakesTheServerDown(t *testing.T) {
	env, e, now, p := traceSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.LearnServer(ctx, run.ID, "fort-annex"); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "fort-annex")
	connectTo(t, env, e, now, p, "172.16.0.10")
	out := say(t, env, p, ctx, "shutdown")
	if !strings.Contains(out, "Fort Holdings, Annex goes down, and your connection with it. It is back in 0d 01h 00m of play.") {
		t.Fatalf("shutting it down:\n%s", out)
	}
	if e.Connection(p.AccountID) != nil {
		t.Error("the connection outlived the server")
	}
	lines, err := env.Store.LogsOn(ctx, run.ID, "fort-annex")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(lines, func(l store.LogEntry) bool { return l.Action == ActionShutdown && l.Severity == 5 }) {
		t.Errorf("the annex's log holds %+v", lines)
	}
	walks, err := env.Store.InvestigationsOfRun(ctx, run.ID)
	if err != nil || !slices.ContainsFunc(walks, func(in store.Investigation) bool { return in.Target == "fort-annex" }) {
		t.Errorf("no walk after the shutdown: %+v (%v)", walks, err)
	}

	down := "Nothing answers at 172.16.0.10: Fort Holdings, Annex is down, back in 0d 01h 00m of play."
	if out := say(t, env, p, ctx, "connect 172.16.0.10"); !strings.Contains(out, down) {
		t.Errorf("connecting to it:\n%s", out)
	}
	if out := say(t, env, p, ctx, "probe 172.16.0.10"); !strings.Contains(out, down) {
		t.Errorf("probing it:\n%s", out)
	}
	say(t, env, p, ctx, "bounce add 172.16.0.10")
	if out := say(t, env, p, ctx, "connect 203.0.113.50"); !strings.Contains(out, down) {
		t.Errorf("connecting through it:\n%s", out)
	}
	say(t, env, p, ctx, "bounce clear")
	if out := say(t, env, p, ctx, "servers"); !strings.Contains(out, "down, back in 0d 01h 00m") {
		t.Errorf("`servers`:\n%s", out)
	}
	known := func() KnownView {
		t.Helper()
		v, err := env.RunState(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range v.Known {
			if k.IP == "172.16.0.10" {
				return k
			}
		}
		t.Fatal("the annex is not among the servers known")
		return KnownView{}
	}
	if k := known(); k.Down != "0d 01h 00m" {
		t.Errorf("the panel says the annex is down for %q", k.Down)
	}

	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, DownTime-1); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "connect 172.16.0.10"); !strings.Contains(out, "is down, back in 0d 00h 01m of play.") {
		t.Errorf("a second before it is back:\n%s", out)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 1); err != nil {
		t.Fatal(err)
	}
	if k := known(); k.Down != "" {
		t.Errorf("the panel says the annex is down for %q once it is back", k.Down)
	}
	if out := say(t, env, p, ctx, "connect 172.16.0.10"); !strings.Contains(out, "Connecting to Fort Holdings, Annex") {
		t.Errorf("connecting once it is back:\n%s", out)
	}
}

// TestAShutdownIsRefused: not without root, not on a public service, and
// `shutdown` takes nothing after it.
func TestAShutdownIsRefused(t *testing.T) {
	env, e, now, p := traceSetup(t)
	ctx := context.Background()
	connectTo(t, env, e, now, p, "172.16.0.9")
	if out := say(t, env, p, ctx, "shutdown"); !strings.Contains(out, "Not without root here.") {
		t.Errorf("without root:\n%s", out)
	}
	rootOn(t, env, p, "fort-main")
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.0.9")
	if out := say(t, env, p, ctx, "shutdown now"); !strings.Contains(out, "Usage: shutdown") {
		t.Errorf("with something after it:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "10.10.10.50")
	if out := say(t, env, p, ctx, "shutdown"); !strings.Contains(out, "A public service is not yours to take down.") {
		t.Errorf("on a public service:\n%s", out)
	}
	shut, err := env.Store.Shutdowns(ctx, mustRun(t, env, p.AccountID).ID)
	if err != nil || len(shut) != 0 {
		t.Errorf("refused shutdowns took servers down: %+v (%v)", shut, err)
	}
}

// shutdownContract is a contract to take Fort Holdings' annex down, written
// by hand.
func shutdownContract(run *store.Run, env *Env) store.Mission {
	return store.Mission{
		RunID: run.ID, Kind: MissionShutdown, Target: "fort-annex",
		Client: "Somebody", Difficulty: "EASY", Reward: 2000, ReputationGain: 2,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}
}

// TestAShutdownIsDoneAnHourLater: a contract to take a server down is done
// once a shutdown made since it was taken on has kept the server down an
// hour; a shutdown made before does not count.
func TestAShutdownIsDoneAnHourLater(t *testing.T) {
	env, e, now, p := traceSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.AddMissions(ctx, []store.Mission{shutdownContract(run, env)}); err != nil {
		t.Fatal(err)
	}
	// Taken down before the contract was taken on.
	rootOn(t, env, p, "fort-annex")
	if err := env.Store.LearnServer(ctx, run.ID, "fort-annex"); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "172.16.0.10")
	say(t, env, p, ctx, "shutdown")
	*now = now.Add(Tick)
	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "Taken on: take it down for an hour on Fort Holdings, Annex at 172.16.0.10, for Somebody.") ||
		!strings.Contains(out, "With root there, `shutdown` takes it down. Hand it in once it has been down an hour: `mission submit 1`.") {
		t.Fatalf("taking it on:\n%s", out)
	}
	// And another server taken down since, which is not the one asked for.
	if err := env.Store.ShutDown(ctx, run.ID, store.Shutdown{Server: "fort-main", MadeAt: env.Now().Add(Tick), Down: 0, Back: 1}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, DownTime); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out,
		"Fort Holdings, Annex has not gone down since you took the contract on. `shutdown` there, with root.") {
		t.Errorf("handing it in on a shutdown made before, and one of another server:\n%s", out)
	}
	connectTo(t, env, e, now, p, "172.16.0.10")
	say(t, env, p, ctx, "shutdown")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out,
		"Fort Holdings, Annex is down, and the client wants it down a whole hour: back in 0d 01h 00m of play.") {
		t.Errorf("handing it in at once:\n%s", out)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, DownTime-1); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "back in 0d 00h 01m of play.") {
		t.Errorf("handing it in a second early:\n%s", out)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 1); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered. $2,000 paid") {
		t.Errorf("handing it in an hour on:\n%s", out)
	}
}

// TestShutdownWorkIsDealtFromEasyUp: the board deals shutdown contracts
// from the EASY band up, never in TRIVIAL, on servers a contract may name,
// with no file.
func TestShutdownWorkIsDealtFromEasyUp(t *testing.T) {
	// Ada Byrne's computer in the EASY band, to be kept off the board.
	files := keyFiles(t)
	files["orgs/home.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(string(files["orgs/home.yaml"].Data), "security: 1", "security: 3", 1))}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	env, _, accounts := engineEnvIn(t, w, "agent")
	run := mustRun(t, env, accounts[0])
	dealt := map[string]int{}
	for seed := range uint64(120) {
		for _, band := range difficulties {
			st := boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}}
			m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 9)), st, band, "")
			if !ok || m.Kind != MissionShutdown {
				continue
			}
			dealt[band.name]++
			s, _ := env.World.ServerByID(m.Target)
			if s.Type().Public() || s.Type() == "DARKNODE_TEST" || s.Type() == "LAN_HOST" || m.File != "" ||
				s.Security < band.minSecurity || s.Security > band.maxSecurity {
				t.Errorf("seed %d: %s deals %+v", seed, band.name, m)
			}
		}
	}
	if dealt["TRIVIAL"] != 0 || dealt["EASY"] == 0 || dealt["MEDIUM"] == 0 {
		t.Errorf("shutdowns dealt by band: %v", dealt)
	}
}

// TestNothingIsDealtOnAServerThatIsDown: while a server is down the board
// deals nothing on it; once it is back, it may again.
func TestNothingIsDealtOnAServerThatIsDown(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	ctx := context.Background()
	run := mustRun(t, env, accounts[0])
	// Every server of the world down.
	for _, s := range env.World.Servers {
		if err := env.Store.ShutDown(ctx, run.ID, store.Shutdown{Server: s.ID, MadeAt: env.Now(), Down: run.ExposureSeconds, Back: run.ExposureSeconds + DownTime}); err != nil {
			t.Fatal(err)
		}
	}
	missions, _, err := env.fillBoard(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) != 0 {
		t.Errorf("with every server down the board dealt %+v", missions)
	}
	if err := env.Store.AddExposure(ctx, []int64{accounts[0]}, DownTime); err != nil {
		t.Fatal(err)
	}
	if missions, _, err = env.fillBoard(ctx, mustRun(t, env, accounts[0])); err != nil || len(missions) == 0 {
		t.Errorf("with every server back the board dealt %d (%v)", len(missions), err)
	}
}

// TestProbeAllPassesOverWhatIsDown: AddressProbe going through every address
// leaves out the servers that are down: they answer no probe.
func TestProbeAllPassesOverWhatIsDown(t *testing.T) {
	w, err := world.Load(os.DirFS("../../data/world"))
	if err != nil {
		t.Fatal(err)
	}
	env, _, accounts := engineEnvIn(t, w, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.InstallSoftware(ctx, run.ID, probeTool, 2); err != nil {
		t.Fatal(err)
	}
	var unprobed []string
	for _, k := range run.Known {
		if !k.Probed {
			unprobed = append(unprobed, k.Server)
		}
	}
	if len(unprobed) < 2 {
		t.Fatalf("the shipped run starts knowing %v unprobed", unprobed)
	}
	// All but one of them down.
	for _, id := range unprobed[1:] {
		if err := env.Store.ShutDown(ctx, run.ID, store.Shutdown{Server: id, MadeAt: env.Now(), Down: 0, Back: DownTime}); err != nil {
			t.Fatal(err)
		}
	}
	if out := say(t, env, p, ctx, "probe all"); !strings.Contains(out, "is going through 1 address(es) you have not probed") {
		t.Errorf("probing every address with all but one down:\n%s", out)
	}
}
