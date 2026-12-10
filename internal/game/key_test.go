// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// keyWorld is the test world with a private key layer on Fort Holdings: the
// key is kept on Ada Byrne's own computer, and the staff list on Fort
// Holdings' Staff Office — a weaker machine of the same organisation, which
// no start link names — reveals where that is. Ada Byrne's computer also
// keeps an old key that opens nothing.
func keyWorld(t *testing.T) *world.World {
	t.Helper()
	w, err := world.Load(keyFiles(t))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// keyFiles are the catalogue of keyWorld.
func keyFiles(t *testing.T) fstest.MapFS {
	t.Helper()
	files := testCatalogue()
	fort := string(files["orgs/fort.yaml"].Data)
	old := "    files:\n      - { path: /data/ledger.db, size_mb: 50000, sensitive: true, content: The ledger. }\n"
	if !strings.Contains(fort, old) {
		t.Fatal("the test catalogue's Fort Holdings is not as this test expects")
	}
	fort = strings.Replace(fort, old, old+"    key: { admin: Ada Byrne, holder: home-pc, path: /keys/fort.key, issuer: fort-staff }\n", 1)
	fort += `  - id: fort-staff
    name: Fort Holdings, Staff Office
    ip: 172.16.0.11
    security: 1
    location: { x: 60, y: 90 }
    files:
      - { path: /staff/list.txt, size_mb: 1, content: "Who works here, and where they live.", reveals: [home-pc] }
`
	files["orgs/fort.yaml"] = &fstest.MapFile{Data: []byte(fort)}
	files["orgs/home.yaml"] = &fstest.MapFile{Data: []byte(`
id: home
name: Ada Byrne
type: LAN_HOST
location: { x: 95, y: 75 }
servers:
  - id: home-pc
    name: Ada Byrne's computer
    ip: 192.168.40.2
    security: 1
    files:
      - { path: /keys/fort.key, size_mb: 1, sensitive: true, content: A private key. }
      - { path: /keys/old.key, size_mb: 1, content: A key that opens nothing now. }
`)}
	// A LogEditor in the shop, so that trails are laid too.
	files["software.yaml"] = &fstest.MapFile{Data: []byte(string(files["software.yaml"].Data) + `
  - id: log_editor
    name: LogEditor
    description: Changes where a line of a log says it came from.
    versions:
      - { version: 1, price: 1500, size_mb: 2, cpu_mhz: 0, ram_mb: 0 }
`)}
	return files
}

// keySetup is an agent in keyWorld, with the engine running.
func keySetup(t *testing.T) (*Env, *Engine, *time.Time, Player, *recorder) {
	t.Helper()
	env, now, accounts := engineEnvIn(t, keyWorld(t), "agent")
	rec := &recorder{}
	e := NewEngine(env, rec, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	mustRun(t, env, p.AccountID)
	e.Join(p.AccountID)
	return env, e, now, p, rec
}

// openLayers opens layers of the player's connection as if programs had, and
// says whether that made root.
func openLayers(e *Engine, p Player, layers ...Layer) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.live[p.AccountID].conn
	for _, l := range layers {
		c.open[l] = true
	}
	c.Root = c.inside()
	return c.Root
}

// stealKey takes a copy of a file on Ada Byrne's computer to the gateway,
// with root held there, and leaves.
func stealKey(t *testing.T, env *Env, e *Engine, now *time.Time, p Player, path string) {
	t.Helper()
	ctx := context.Background()
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, "home-pc"); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "home-pc")
	connectTo(t, env, e, now, p, "192.168.40.2")
	if out := say(t, env, p, ctx, "cp "+path); !strings.Contains(out, "coming down") {
		t.Fatalf("taking %s:\n%s", path, out)
	}
	tickFor(env, e, now, 5*time.Second)
	say(t, env, p, ctx, "disconnect")
}

// heldCopy is the run's copy of a file of Ada Byrne's computer.
func heldCopy(t *testing.T, env *Env, p Player, path string) store.GatewayFile {
	t.Helper()
	files, err := env.Store.GatewayFiles(context.Background(), mustRun(t, env, p.AccountID).ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Server == "home-pc" && f.Path == path {
			return f
		}
	}
	t.Fatalf("no copy of %s on the gateway", path)
	return store.GatewayFile{}
}

// passBreak is how long PassBreaker takes on Fort Holdings with nothing else
// running.
func passBreak() time.Duration {
	return time.Duration(toolWork(2) / CPURef * float64(time.Second))
}

// rootLines are the run's ROOT lines in a server's log.
func rootLines(t *testing.T, env *Env, p Player, server string) int {
	t.Helper()
	entries, err := env.Store.LogsOn(context.Background(), mustRun(t, env, p.AccountID).ID, server)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range entries {
		if l.Action == ActionRoot {
			n++
		}
	}
	return n
}

// TestThePasswordOfAKeyedServerIsNotRoot: a probe shows the key layer after
// the password; opening the password there is not root — nothing is written
// down and the log stays shut — and the layer says whose key it needs and
// gives the address of the machine where the hunt for it starts, and no
// other.
func TestThePasswordOfAKeyedServerIsNotRoot(t *testing.T) {
	env, e, now, p, rec := keySetup(t)
	ctx := context.Background()
	fort, _ := env.World.ServerByID("fort-main")
	if got := probeView(fort).Layers; !slices.Equal(got, []string{"proxy", "firewall", "password", "key", "monitor"}) {
		t.Errorf("a probe of Fort Holdings shows %v", got)
	}
	connectTo(t, env, e, now, p, "172.16.0.9")
	openLayers(e, p, LayerProxy, LayerFirewall)
	if out := say(t, env, p, ctx, "run pass_breaker"); !strings.Contains(out, "PassBreaker v1 running") {
		t.Fatalf("setting PassBreaker to work:\n%s", out)
	}
	tickFor(env, e, now, passBreak()+Tick)

	if view := e.ConnectionView(p.AccountID); view == nil || view.Root {
		t.Fatalf("the password alone gave root: %+v", view)
	}
	run := mustRun(t, env, p.AccountID)
	if holdsRoot(run, "fort-main") || rootLines(t, env, p, "fort-main") != 0 {
		t.Error("root was written down without the key")
	}
	if !alerted(rec, p.AccountID, "root needs Ada Byrne's private key as well") ||
		!alerted(rec, p.AccountID, "Lost keys go through Fort Holdings, Staff Office at 172.16.0.11.") {
		t.Error("the key layer does not say whose key it needs and where to turn")
	}
	if !run.Knows("fort-staff") || run.Knows("home-pc") {
		t.Errorf("after the key layer the run knows the Staff Office %v and Ada Byrne's computer %v",
			run.Knows("fort-staff"), run.Knows("home-pc"))
	}
	if out := say(t, env, p, ctx, "log"); !strings.Contains(out, "Not without root here") {
		t.Errorf("the log of a server opened to the key:\n%s", out)
	}
}

// TestTheStaffListGivesTheAdministratorsAddress: reading the staff list
// gives the address of the administrator's own computer, once.
func TestTheStaffListGivesTheAdministratorsAddress(t *testing.T) {
	env, e, now, p, _ := keySetup(t)
	ctx := context.Background()
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, "fort-staff"); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "fort-staff")
	connectTo(t, env, e, now, p, "172.16.0.11")
	out := say(t, env, p, ctx, "cat /staff/list.txt")
	if !strings.Contains(out, "You note the address of Ada Byrne's computer: 192.168.40.2.") ||
		!strings.Contains(out, "Who works here, and where they live.") {
		t.Errorf("reading the staff list:\n%s", out)
	}
	if !mustRun(t, env, p.AccountID).Knows("home-pc") {
		t.Error("the run does not know Ada Byrne's computer after reading the staff list")
	}
	if out := say(t, env, p, ctx, "cat /staff/list.txt"); strings.Contains(out, "You note") {
		t.Errorf("reading it again notes the address again:\n%s", out)
	}
}

// TestAStolenKeyOpensTheLastLayer: a copy of the key on the gateway, loaded
// after the password, opens the last layer in a moment of the processor —
// an act that starts the trace — and that is root, written down to count
// its day from when the key was taken.
func TestAStolenKeyOpensTheLastLayer(t *testing.T) {
	env, e, now, p, _ := keySetup(t)
	ctx := context.Background()
	// Some play before the key is taken, so that when it was taken is not
	// the start of the run.
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 100); err != nil {
		t.Fatal(err)
	}
	stealKey(t, env, e, now, p, "/keys/fort.key")
	taken := heldCopy(t, env, p, "/keys/fort.key")
	if taken.CopiedExposure == nil || *taken.CopiedExposure != 100 {
		t.Fatalf("the copy says it was taken at %v, at 100 s of play", taken.CopiedExposure)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 600); err != nil {
		t.Fatal(err)
	}

	connectTo(t, env, e, now, p, "172.16.0.9")
	if openLayers(e, p, LayerProxy, LayerFirewall, LayerPassword) {
		t.Fatal("the way in without the key is root")
	}
	if out := say(t, env, p, ctx, "key /keys/fort.key"); !strings.Contains(out, "Loading Ada Byrne's key — about 2.0 s.") {
		t.Fatalf("loading the key:\n%s", out)
	}
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Error("loading a key started no trace")
	}
	if out := say(t, env, p, ctx, "key /keys/fort.key"); !strings.Contains(out, "The key is loading already.") {
		t.Errorf("loading it twice:\n%s", out)
	}
	tickFor(env, e, now, 1900*time.Millisecond)
	if view := e.ConnectionView(p.AccountID); view.Root {
		t.Fatal("root before the key had loaded")
	}
	tickFor(env, e, now, 200*time.Millisecond)
	if view := e.ConnectionView(p.AccountID); !view.Root {
		t.Fatalf("the key loaded and there is no root: %+v", view)
	}
	run := mustRun(t, env, p.AccountID)
	if got := rootFrom(run, "fort-main"); got != *taken.CopiedExposure {
		t.Errorf("root's day counts from %d, the key was taken at %d", got, *taken.CopiedExposure)
	}
	if left := rootLeft(run, "fort-main"); left != RootLasts-600 {
		t.Errorf("root with a key taken 600 s of play ago has %d s left, want %d", left, RootLasts-600)
	}
	if rootLines(t, env, p, "fort-main") != 1 {
		t.Error("root won with the key is not in the log")
	}
	if out := say(t, env, p, ctx, "key /keys/fort.key"); !strings.Contains(out, "The key is loaded already.") {
		t.Errorf("loading it again:\n%s", out)
	}
}

// TestTheKeyIsRefused: a server that takes none, a password still shut, no
// copy, somebody else's key and a key the administrator has replaced — each
// refused, and nothing set to load.
func TestTheKeyIsRefused(t *testing.T) {
	env, e, now, p, _ := keySetup(t)
	ctx := context.Background()
	refused := func(line, want string) {
		t.Helper()
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s:\n%s\nwant %q", line, out, want)
		}
		if view := e.ConnectionView(p.AccountID); view != nil && len(view.Tools) != 0 {
			t.Errorf("%s: a refused key is loading: %+v", line, view.Tools)
		}
	}
	stealKey(t, env, e, now, p, "/keys/fort.key")
	stealKey(t, env, e, now, p, "/keys/old.key")

	connectTo(t, env, e, now, p, "192.168.40.2")
	refused("key /keys/fort.key", "Ada Byrne's computer takes no private key.")
	say(t, env, p, ctx, "disconnect")

	connectTo(t, env, e, now, p, "172.16.0.9")
	refused("key /keys/fort.key", "Open the password first: the key goes in after it.")
	openLayers(e, p, LayerProxy, LayerFirewall, LayerPassword)
	refused("key", "Usage: key <path>")
	refused("key /keys/none.key", "You have no copy of /keys/none.key on your gateway.")
	refused("key /keys/old.key", "/keys/old.key is not Ada Byrne's key: it does not open Fort Holdings.")
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, RootLasts); err != nil {
		t.Fatal(err)
	}
	refused("key /keys/fort.key", "That key no longer opens Fort Holdings: Ada Byrne has a new one since you took it.")

	// Taken again, it opens the server again.
	say(t, env, p, ctx, "disconnect")
	stealKey(t, env, e, now, p, "/keys/fort.key")
	connectTo(t, env, e, now, p, "172.16.0.9")
	openLayers(e, p, LayerProxy, LayerFirewall, LayerPassword)
	if out := say(t, env, p, ctx, "key /keys/fort.key"); !strings.Contains(out, "Loading Ada Byrne's key") {
		t.Errorf("a key taken again:\n%s", out)
	}
}

// TestRootEndsWithTheKey: root held opens the key layer again on the next
// connection, counted from when the key was taken; won again after an
// administrator shut the password, it still counts from then, and when the
// key's day is over so is root.
func TestRootEndsWithTheKey(t *testing.T) {
	env, e, now, p, _ := keySetup(t)
	ctx := context.Background()
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 100); err != nil {
		t.Fatal(err)
	}
	stealKey(t, env, e, now, p, "/keys/fort.key")
	taken := *heldCopy(t, env, p, "/keys/fort.key").CopiedExposure
	connectTo(t, env, e, now, p, "172.16.0.9")
	openLayers(e, p, LayerProxy, LayerFirewall, LayerPassword)
	say(t, env, p, ctx, "key /keys/fort.key")
	tickFor(env, e, now, 2100*time.Millisecond)
	say(t, env, p, ctx, "disconnect")
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 300); err != nil {
		t.Fatal(err)
	}

	connectTo(t, env, e, now, p, "172.16.0.9")
	view := e.ConnectionView(p.AccountID)
	if !view.Root || !slices.ContainsFunc(view.Layers, func(l LayerView) bool { return l.Name == "key" && l.Open }) {
		t.Fatalf("root held does not open the key layer again: %+v", view)
	}
	// An administrator shuts the password; PassBreaker opens it again.
	e.mu.Lock()
	c := e.live[p.AccountID].conn
	c.open[LayerPassword] = false
	c.Root = c.inside()
	e.mu.Unlock()
	if e.ConnectionView(p.AccountID).Root {
		t.Fatal("root stood with the password shut")
	}
	// On this connection the way in is opened again from the start.
	openLayers(e, p, LayerProxy, LayerFirewall)
	if out := say(t, env, p, ctx, "run pass_breaker"); !strings.Contains(out, "PassBreaker v1 running") {
		t.Fatalf("setting PassBreaker to work again:\n%s", out)
	}
	tickFor(env, e, now, passBreak()+Tick)
	if !e.ConnectionView(p.AccountID).Root {
		t.Fatal("the password open again with the key loaded is not root")
	}
	run := mustRun(t, env, p.AccountID)
	if got := rootFrom(run, "fort-main"); got != taken {
		t.Errorf("root won again counts from %d, the key was taken at %d", got, taken)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, RootLasts-300); err != nil {
		t.Fatal(err)
	}
	if holdsRoot(mustRun(t, env, p.AccountID), "fort-main") {
		t.Error("root outlived the key")
	}
}

// TestRootIsThePasswordAndTheKey: root is the password open, and on a server
// that takes a key the key loaded after it; the proxy and the firewall only
// stand in front of the password, and shutting them again does not take root
// back.
func TestRootIsThePasswordAndTheKey(t *testing.T) {
	w := keyWorld(t)
	keyed, _ := w.ServerByID("fort-main")
	plain, _ := w.ServerByID("home-bank")
	for _, c := range []struct {
		name   string
		target *world.Server
		open   []Layer
		root   bool
	}{
		{"the password", plain, []Layer{LayerPassword}, true},
		{"the way to the password", plain, []Layer{LayerProxy, LayerFirewall}, false},
		{"the password without the key", keyed, []Layer{LayerProxy, LayerFirewall, LayerPassword}, false},
		{"the password and the key", keyed, []Layer{LayerPassword, LayerKey}, true},
		{"the key alone", keyed, []Layer{LayerProxy, LayerFirewall, LayerKey}, false},
	} {
		conn := &Connection{Target: c.target, open: map[Layer]bool{}}
		for _, l := range c.open {
			conn.open[l] = true
		}
		if got := conn.inside(); got != c.root {
			t.Errorf("%s on %s: root %v, want %v", c.name, c.target.Name, got, c.root)
		}
	}
}

// keyContract is a contract to deliver Ada Byrne's key, written by hand.
func keyContract(run *store.Run, at time.Time) store.Mission {
	return store.Mission{
		RunID: run.ID, Kind: MissionDeliverKey, Target: "home-pc", File: "/keys/fort.key",
		Value: "fort-main", Person: "Ada Byrne",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 800, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: at,
	}
}

// TestAKeyIsDeliveredFromWhereItIsKept: a contract to deliver a key names the
// administrator and the server the key opens, and gives the address of the
// machine that keeps the staff list, not of the one the key is on. It is
// done by a copy taken after it was taken on that still opens the server.
func TestAKeyIsDeliveredFromWhereItIsKept(t *testing.T) {
	env, e, now, p, _ := keySetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.AddMissions(ctx, []store.Mission{keyContract(run, env.Now())}); err != nil {
		t.Fatal(err)
	}
	out := say(t, env, p, ctx, "mission accept 1")
	if !strings.Contains(out, "Taken on: deliver the private key of Ada Byrne, the key to Fort Holdings, for Somebody.") ||
		!strings.Contains(out, "Fort Holdings, Staff Office at 172.16.0.11 keeps the staff list.") ||
		strings.Contains(out, "192.168.40.2") {
		t.Errorf("taking it on:\n%s", out)
	}
	run = mustRun(t, env, p.AccountID)
	if !run.Knows("fort-staff") || run.Knows("home-pc") {
		t.Errorf("taken on, the run knows the Staff Office %v and Ada Byrne's computer %v", run.Knows("fort-staff"), run.Knows("home-pc"))
	}
	missions, _ := env.Store.MissionsOfRun(ctx, run.ID)
	views, err := env.contractViews(ctx, run, missions, nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(views, func(v ContractView) bool { return v.Number == 1 })
	if i < 0 || views[i].Target != "Fort Holdings" || views[i].Address != "172.16.0.11" ||
		views[i].Work != "deliver the private key of Ada Byrne" {
		t.Errorf("the contract shows as %+v", views)
	}

	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "No copy of Ada Byrne's private key is on your gateway yet.") {
		t.Errorf("handing it in with no copy:\n%s", out)
	}
	*now = now.Add(time.Second)
	stealKey(t, env, e, now, p, "/keys/fort.key")
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, RootLasts); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Your copy of Ada Byrne's key no longer works") {
		t.Errorf("handing in a key replaced since:\n%s", out)
	}
	stealKey(t, env, e, now, p, "/keys/fort.key")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered") {
		t.Errorf("handing in a fresh key:\n%s", out)
	}

	// A copy taken before the contract does not count.
	*now = now.Add(time.Second)
	if err := env.Store.AddMissions(ctx, []store.Mission{keyContract(run, env.Now())}); err != nil {
		t.Fatal(err)
	}
	missions, _ = env.Store.MissionsOfRun(ctx, run.ID)
	say(t, env, p, ctx, "mission accept "+itoa(len(missions)))
	if out := say(t, env, p, ctx, "mission submit "+itoa(len(missions))); !strings.Contains(out,
		"Your copy of Ada Byrne's key was taken before the contract. Take it again: `cp /keys/fort.key` on ") {
		t.Errorf("handing in a key taken before the contract:\n%s", out)
	}
}

// TestAKeyIsDealtOnlyWhereItIsKept: in the band of the machine a key is kept
// on, that machine is offered for its key and for nothing else — every
// contract gives its target's address, and that address is what the hunt is
// for — and no trail is laid to it; and nobody hires from a home network,
// nor asks for a key to its own organisation.
func TestAKeyIsDealtOnlyWhereItIsKept(t *testing.T) {
	env, _, accounts := engineEnvIn(t, keyWorld(t), "agent")
	run := mustRun(t, env, accounts[0])
	board := func() boardState {
		return boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}}
	}
	dealt := false
	for seed := range uint64(80) {
		for _, band := range difficulties[:3] {
			m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 1)), board(), band, "")
			if !ok {
				continue
			}
			if m.Client == "Ada Byrne" {
				t.Errorf("seed %d: a home network hires: %+v", seed, m)
			}
			if m.Target == "home-pc" && m.Kind != MissionDeliverKey {
				t.Errorf("seed %d: Ada Byrne's computer is offered for %s", seed, m.Kind)
			}
			if m.Kind == MissionPlantTrail && m.Value == "192.168.40.2" {
				t.Errorf("seed %d: a trail laid to Ada Byrne's computer", seed)
			}
			if m.Kind == MissionDeliverKey {
				dealt = true
				if m.Target != "home-pc" || m.File != "/keys/fort.key" || m.Person != "Ada Byrne" || m.Value != "fort-main" ||
					m.Difficulty != difficulties[0].name || m.Client == "Fort Holdings" {
					t.Errorf("seed %d: the key is offered as %+v", seed, m)
				}
			}
		}
	}
	if !dealt {
		t.Error("the key was never offered")
	}
}

// TestKeyWorkAsksForTheWayToIt: the safety net counts a key's delivery as
// work the player can do only with the programs to open the machine with
// the staff list and the one with the key, and to copy what is sensitive.
func TestKeyWorkAsksForTheWayToIt(t *testing.T) {
	env, _, accounts := engineEnvIn(t, keyWorld(t), "agent")
	run := mustRun(t, env, accounts[0])
	offer := keyContract(run, env.Now())
	k := kit{reach: map[Layer]int{LayerProxy: 99, LayerFirewall: 99, LayerPassword: 99}, copier: true, disk: StartGateway.StorageMB}
	if !env.workable(run, k, offer) {
		t.Error("a kit that opens both machines and copies is not enough for a key")
	}
	k.copier = false
	if env.workable(run, k, offer) {
		t.Error("a key is workable without FileCopier")
	}
	k.copier, k.reach = true, map[Layer]int{}
	if env.workable(run, k, offer) {
		t.Error("a key is workable without a program for the password")
	}
}

// TestShuttingTheKeyTakesRoot: an administrator who shuts a layer of a
// connection rooted with a key takes root back on it, whether it is the
// password or the key they shut.
func TestShuttingTheKeyTakesRoot(t *testing.T) {
	w := keyWorld(t)
	keyed, _ := w.ServerByID("fort-main")
	for range 20 {
		conn := &Connection{Target: keyed, open: map[Layer]bool{LayerPassword: true, LayerKey: true}, Root: true}
		shut := conn.closeOneLayer()
		if conn.Root {
			t.Fatalf("root stood with the %s shut", shut)
		}
	}
}

// TestAKeyCopySaysWhatItOpensAndForHowLong: the key layer names whose key it
// takes and the file; a copy of the key says which server it opens and how
// long it still does, in the panel and in `gateway`, until it is replaced —
// and then the file it came from says it is worth taking again. A copy of
// anything else is just a copy.
func TestAKeyCopySaysWhatItOpensAndForHowLong(t *testing.T) {
	env, e, now, p, _ := keySetup(t)
	ctx := context.Background()
	stealKey(t, env, e, now, p, "/keys/fort.key")
	stealKey(t, env, e, now, p, "/keys/old.key")
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 600); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "172.16.0.9")
	view := e.ConnectionView(p.AccountID)
	i := slices.IndexFunc(view.Layers, func(l LayerView) bool { return l.Name == "key" })
	if i < 0 || view.Layers[i].Key == nil || *view.Layers[i].Key != (KeyLayerView{Admin: "Ada Byrne", Path: "/keys/fort.key"}) {
		t.Errorf("the key layer shows as %+v", view.Layers)
	}
	say(t, env, p, ctx, "disconnect")

	copies := func() map[string]GatewayFileView {
		t.Helper()
		views, err := env.gatewayFileViews(ctx, mustRun(t, env, p.AccountID))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]GatewayFileView{}
		for _, v := range views {
			out[v.Path] = v
		}
		return out
	}
	left := FormatGameDuration(RootLasts - 600)
	if got := copies(); got["/keys/fort.key"].Opens != "Fort Holdings" || got["/keys/fort.key"].KeyLeft != left ||
		got["/keys/old.key"].Opens != "" || got["/keys/old.key"].KeyLeft != "" {
		t.Errorf("the copies show as %+v", got)
	}
	if out := say(t, env, p, ctx, "gateway"); !strings.Contains(out, "the key to Fort Holdings, "+left+" of play left") {
		t.Errorf("gateway:\n%s", out)
	}
	home, _ := env.World.ServerByID("home-pc")
	replaced := func() bool {
		t.Helper()
		files, err := env.filesOn(ctx, mustRun(t, env, p.AccountID), home, true)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(files, func(f FileView) bool { return f.Path == "/keys/fort.key" })
		return files[i].Replaced
	}
	if replaced() {
		t.Error("a fresh key is marked replaced")
	}

	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, RootLasts); err != nil {
		t.Fatal(err)
	}
	if got := copies()["/keys/fort.key"]; got.Opens != "Fort Holdings" || got.KeyLeft != "" {
		t.Errorf("a replaced key shows as %+v", got)
	}
	if out := say(t, env, p, ctx, "gateway"); !strings.Contains(out, "the key to Fort Holdings, replaced since") {
		t.Errorf("gateway with a replaced key:\n%s", out)
	}
	if !replaced() {
		t.Error("the file a replaced key came from does not say so")
	}
}
