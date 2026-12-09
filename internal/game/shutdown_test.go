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
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// killed sets kills to work on services of the server the player is on, all
// at once, and gives them the processor time they need.
func killed(t *testing.T, env *Env, e *Engine, now *time.Time, p Player, services ...string) {
	t.Helper()
	ctx := context.Background()
	conn := e.Connection(p.AccountID)
	if conn == nil {
		t.Fatal("not connected")
	}
	security, cpu := conn.Target.Security, conn.cpuMHz
	for _, s := range services {
		if out := say(t, env, p, ctx, "kill "+s); !strings.Contains(out, "Stopping "+s) {
			t.Fatalf("kill %s:\n%s", s, out)
		}
	}
	seconds := killWork(security) * float64(len(services)) / float64(cpu)
	tickFor(env, e, now, time.Duration(seconds*float64(time.Second))+2*Tick)
}

// states are the services of the server the player is on, by name, as the
// panel is told them.
func states(t *testing.T, env *Env, p Player) map[string]string {
	t.Helper()
	v, err := env.RunState(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	if v.Connection != nil {
		for _, s := range v.Connection.Services {
			out[s.Name] = s.State
		}
	}
	return out
}

// onAnnex is an agent with root on Fort Holdings' annex, connected to it:
// a server with one watchdog, and mail, files and web.
func onAnnex(t *testing.T) (*Env, *Engine, *time.Time, Player) {
	t.Helper()
	env, e, now, p := traceSetup(t)
	if err := env.Store.LearnServer(context.Background(), mustRun(t, env, p.AccountID).ID, "fort-annex"); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "fort-annex")
	connectTo(t, env, e, now, p, "172.16.0.10")
	return env, e, now, p
}

// TestAServerGoesDownWithItsLastService: with root, `services` lists what
// runs on the server, and `kill` stops a service with the processor's time,
// each a line in the log; the watchdog starts again what is stopped while it
// runs. With the last service the server goes down for an hour of play, and
// the connection with it; an investigation follows. While it is down it
// answers nothing — no connection, no route through it, no probe — and
// `servers` and the panel say so; an hour later it answers again.
func TestAServerGoesDownWithItsLastService(t *testing.T) {
	env, e, now, p := onAnnex(t)
	ctx := context.Background()
	rec := e.out.(*recorder)
	run := mustRun(t, env, p.AccountID)
	out := say(t, env, p, ctx, "services")
	for _, want := range []string{"watchdog", "mail", "files", "web", "running",
		"`kill <service>` stops one; the server goes down with the last. A watchdog starts again what you stop while it runs."} {
		if !strings.Contains(out, want) {
			t.Errorf("`services` lacks %q:\n%s", want, out)
		}
	}
	if got := states(t, env, p); len(got) != 4 || got["watchdog"] != "running" || got["web"] != "running" {
		t.Errorf("the panel is given the services %v", got)
	}

	// Stopped while the watchdog runs, it starts again.
	say(t, env, p, ctx, "kill mail")
	if got := states(t, env, p)["mail"]; got != "stopping" {
		t.Errorf("mail being stopped shows as %q", got)
	}
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Error("stopping a service started no trace")
	}
	tickFor(env, e, now, time.Duration(killWork(3)/2000*float64(time.Second))+2*Tick)
	if !alerted(rec, p.AccountID, "A watchdog on Fort Holdings, Annex started mail again.") || states(t, env, p)["mail"] != "running" {
		t.Errorf("mail stopped under the watchdog: %v", states(t, env, p))
	}
	killed(t, env, e, now, p, "watchdog")
	if !alerted(rec, p.AccountID, "watchdog stopped on Fort Holdings, Annex.") || states(t, env, p)["watchdog"] != "stopped" {
		t.Errorf("the watchdog: %v", states(t, env, p))
	}
	killed(t, env, e, now, p, "mail", "files")
	if got := states(t, env, p); got["mail"] != "stopped" || got["files"] != "stopped" || got["web"] != "running" {
		t.Errorf("after mail and files: %v", got)
	}
	if e.Connection(p.AccountID) == nil {
		t.Fatal("the connection went before the last service")
	}
	killed(t, env, e, now, p, "web")
	if !alerted(rec, p.AccountID, "web stopped, the last of them: Fort Holdings, Annex goes down, and your connection with it. It is back in 0d 01h 00m of play.") {
		t.Error("the player was not told the server went down")
	}
	if e.Connection(p.AccountID) != nil {
		t.Error("the connection outlived the server")
	}
	if tr, _ := e.Trace(p.AccountID); tr != nil {
		t.Error("the live trace outlived the connection")
	}
	lines, err := env.Store.LogsOn(ctx, run.ID, "fort-annex")
	if err != nil {
		t.Fatal(err)
	}
	kills, downs := 0, 0
	for _, l := range lines {
		switch {
		case l.Action == ActionKill && l.Severity == 1:
			kills++
		case l.Action == ActionShutdown && l.Severity == 5:
			downs++
		}
	}
	if kills != 5 || downs != 1 {
		t.Errorf("the annex's log holds %d kills and %d shutdowns: %+v", kills, downs, lines)
	}
	walks, err := env.Store.InvestigationsOfRun(ctx, run.ID)
	if err != nil || !slices.ContainsFunc(walks, func(in store.Investigation) bool { return in.Target == "fort-annex" }) {
		t.Errorf("no walk after the server went down: %+v (%v)", walks, err)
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
	if out := say(t, env, p, ctx, "servers"); !strings.Contains(out, "down, back in 0d 01h 00m, recovery in progress by sysadmin") {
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

// TestTwoWatchdogsAreStoppedTogether: from security 7 two watchdogs start
// each other again; a watchdog with a kill at work on it starts nothing, so
// both stopped at once stay stopped.
func TestTwoWatchdogsAreStoppedTogether(t *testing.T) {
	env, e, now, p := traceSetup(t)
	ctx := context.Background()
	rec := e.out.(*recorder)
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, "ssn-register"); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "ssn-register")
	// A fast processor and a long route, to get the work done before the
	// administrators of a security 9 server close the way in again.
	equip(t, env, p, 10000, 4096)
	for _, relay := range []string{"203.0.113.50", "203.0.113.51", "203.0.113.52"} {
		say(t, env, p, ctx, "bounce add "+relay)
	}
	connectTo(t, env, e, now, p, "192.0.2.80")
	if got := states(t, env, p); len(got) != 5 || got["watchdog-1"] != "running" || got["watchdog-2"] != "running" {
		t.Fatalf("the register runs %v", got)
	}
	killed(t, env, e, now, p, "watchdog-1")
	if !alerted(rec, p.AccountID, "A watchdog on Test Social Register started watchdog-1 again.") {
		t.Errorf("one watchdog stopped alone: %v", states(t, env, p))
	}
	// The second kill set to work while the first is half done: the first
	// finishes while the other watchdog has a kill on it, and stays stopped.
	half := time.Duration(killWork(9) / 2 / 10000 * float64(time.Second))
	say(t, env, p, ctx, "kill watchdog-1")
	tickFor(env, e, now, half)
	// The two share the processor until the first is done: half a kill's
	// more time all told.
	killed(t, env, e, now, p, "watchdog-2")
	tickFor(env, e, now, half+2*Tick)
	if got := states(t, env, p); got["watchdog-1"] != "stopped" || got["watchdog-2"] != "stopped" {
		t.Errorf("both watchdogs stopped at once: %v", got)
	}
	killed(t, env, e, now, p, "records")
	if got := states(t, env, p); got["records"] != "stopped" {
		t.Errorf("records with both watchdogs stopped: %v", got)
	}
}

// TestServicesStartAgainWhenYouLeave: what was stopped starts again when the
// player leaves: the whole job is one connection's.
func TestServicesStartAgainWhenYouLeave(t *testing.T) {
	env, e, now, p := onAnnex(t)
	ctx := context.Background()
	killed(t, env, e, now, p, "watchdog", "mail")
	if got := states(t, env, p); got["watchdog"] != "stopped" || got["mail"] != "stopped" {
		t.Fatalf("before leaving: %v", got)
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.0.10")
	if got := states(t, env, p); got["watchdog"] != "running" || got["mail"] != "running" {
		t.Errorf("coming back: %v", got)
	}
}

// TestStoppingServicesIsRefused: not without root, not on a public service,
// not a service the server does not run, not one stopped or being stopped,
// and no more at once than the memory holds; the panel is given the
// services only where they are the player's to stop.
func TestStoppingServicesIsRefused(t *testing.T) {
	env, e, now, p := traceSetup(t)
	ctx := context.Background()
	connectTo(t, env, e, now, p, "172.16.0.9")
	for _, line := range []string{"services", "kill mail"} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, "Not without root here.") {
			t.Errorf("%s without root:\n%s", line, out)
		}
	}
	if got := states(t, env, p); len(got) != 0 {
		t.Errorf("without root the panel is given the services %v", got)
	}
	say(t, env, p, ctx, "disconnect")
	// Root on a public service is no licence to take it down.
	rootOn(t, env, p, "registry")
	connectTo(t, env, e, now, p, "10.10.10.50")
	if out := say(t, env, p, ctx, "kill web"); !strings.Contains(out, "A public service is not yours to take down.") {
		t.Errorf("on a public service:\n%s", out)
	}
	if got := states(t, env, p); len(got) != 0 {
		t.Errorf("on a public service the panel is given the services %v", got)
	}
	say(t, env, p, ctx, "disconnect")

	env, e, now, p = onAnnex(t)
	for line, want := range map[string]string{
		"kill nope":     `Fort Holdings, Annex runs no "nope". ` + "`services` lists what it runs.",
		"kill":          "Usage: kill <service>",
		"services all":  "Usage: services",
		"kill mail web": "Usage: kill <service>",
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s:\n%s\nwant %q", line, out, want)
		}
	}
	killed(t, env, e, now, p, "watchdog")
	if out := say(t, env, p, ctx, "kill watchdog"); !strings.Contains(out, "watchdog is stopped already.") {
		t.Errorf("a stopped service:\n%s", out)
	}
	say(t, env, p, ctx, "kill mail")
	if out := say(t, env, p, ctx, "kill mail"); !strings.Contains(out, "mail is being stopped already.") {
		t.Errorf("a service being stopped:\n%s", out)
	}
	say(t, env, p, ctx, "kill files")
	if out := say(t, env, p, ctx, "kill web"); !strings.Contains(out, "Only 2 program(s) fit in this gateway's memory at once.") {
		t.Errorf("a third kill with room for two:\n%s", out)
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
// once the server, taken down since it was taken on, has been down an hour;
// a server taken down before does not count, nor another one.
func TestAShutdownIsDoneAnHourLater(t *testing.T) {
	env, e, now, p := onAnnex(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.AddMissions(ctx, []store.Mission{shutdownContract(run, env)}); err != nil {
		t.Fatal(err)
	}
	// Taken down before the contract was taken on.
	killed(t, env, e, now, p, "watchdog", "mail")
	killed(t, env, e, now, p, "files", "web")
	*now = now.Add(Tick)
	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "Taken on: take it down for an hour on Fort Holdings, Annex at 172.16.0.10, for Somebody.") ||
		!strings.Contains(out, "With root there, stop its services with `kill`: it goes down with the last. Hand it in once it has been down an hour: `mission submit 1`.") {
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
		"Fort Holdings, Annex has not gone down since you took the contract on. Stop its services there, with root: `services`, then `kill`.") {
		t.Errorf("handing it in on a shutdown made before, and one of another server:\n%s", out)
	}
	connectTo(t, env, e, now, p, "172.16.0.10")
	killed(t, env, e, now, p, "watchdog", "mail")
	killed(t, env, e, now, p, "files", "web")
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
			if s.Type().Public() || s.Type() == world.TypeDarkNodeTest || s.Type() == world.TypeLANHost || m.File != "" ||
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

// TestAKillTakesHalfAPassword: stopping a service takes half of what breaking
// the server's password does — at security 2 on 2 GHz, two seconds — and
// kills at work together share the processor.
func TestAKillTakesHalfAPassword(t *testing.T) {
	env, e, now, p := traceSetup(t)
	ctx := context.Background()
	rootOn(t, env, p, "relay-1")
	connectTo(t, env, e, now, p, "203.0.113.50")
	if out := say(t, env, p, ctx, "kill routing"); !strings.Contains(out, "Stopping routing on Test Relay One — about 2.0 s.") {
		t.Errorf("one kill:\n%s", out)
	}
	if out := say(t, env, p, ctx, "kill dns"); !strings.Contains(out, "Stopping dns on Test Relay One — about 4.0 s.") {
		t.Errorf("a second kill beside it:\n%s", out)
	}
}

// TestTwoWatchdogsFromSeven: a server of security 6 runs one watchdog, one
// of 7 two.
func TestTwoWatchdogsFromSeven(t *testing.T) {
	env, _, _ := engineEnv(t, "agent")
	annex, _ := env.World.ServerByID("fort-annex")
	for security, want := range map[int][]string{6: {"watchdog", "mail"}, 7: {"watchdog-1", "watchdog-2", "mail"}} {
		s := *annex
		s.Security = security
		if got := servicesOf(&s); !slices.Equal(got[:len(want)], want) {
			t.Errorf("security %d runs %v", security, got)
		}
	}
}
