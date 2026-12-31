// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// TestToolTimeMatchesTheBalanceTable pins the numbers the whole game is tuned
// against. Every deadline in it — the trace, the administrator's patience,
// what a starting gateway can and cannot take — was worked out from these,
// so a change here is a change to every one of them.
func TestToolTimeMatchesTheBalanceTable(t *testing.T) {
	const tolerance = 0.01
	for _, c := range []struct {
		what                     string
		security, cpuMHz, shared int
		want                     float64
	}{
		// The starting gateway: 2000 MHz, one program at a time.
		{"starting gateway against security 4", 4, 2000, 1, 8.0},
		{"starting gateway against security 6", 6, 2000, 1, 12.0},
		{"starting gateway against security 8", 8, 2000, 1, 16.0},
		// The upgraded one of the balance tables: 6000 MHz.
		{"upgraded gateway against security 4", 4, 6000, 1, 2.667},
		{"upgraded gateway against security 6", 6, 6000, 1, 4.0},
		{"upgraded gateway against security 8", 8, 6000, 1, 5.333},
		// A faster processor always helps, with no floor anywhere.
		{"security 8, 3000 MHz", 8, 3000, 1, 10.667},
		{"security 8, 4000 MHz", 8, 4000, 1, 8.0},
		{"security 8, 10000 MHz", 8, 10000, 1, 3.2},
		// Sharing the processor is a limit, not a speed-up: two programs at
		// once take twice as long each.
		{"two programs at once", 4, 2000, 2, 16.0},
		{"four programs at once", 4, 2000, 4, 32.0},
	} {
		got := ToolTime(LayerPassword, c.security, c.cpuMHz, c.shared).Seconds()
		if math.Abs(got-c.want) > tolerance {
			t.Errorf("%s: %.3f s, want %.3f s", c.what, got, c.want)
		}
	}
}

// TestMaxParallelFollowsTheMemory is what stops a player from starting
// everything at once: the gateway's memory, one slot each.
func TestMaxParallelFollowsTheMemory(t *testing.T) {
	for ram, want := range map[int]int{2048: 1, 4096: 2, 8192: 4, 16384: 8, 1024: 1} {
		if got := maxParallel(store.Gateway{RAMMB: ram}); got != want {
			t.Errorf("%d MB of memory holds %d programs, want %d", ram, got, want)
		}
	}
}

// TestTheWayInIsOpenedFromTheOutsideIn is the order the server enforces: the
// proxy, then the firewall, then the password, and the monitor whenever you
// like. The browser never decides this.
func TestTheWayInIsOpenedFromTheOutsideIn(t *testing.T) {
	env, p, ctx := start(t)
	say(t, env, p, ctx, "connect 172.16.0.9") // proxy, firewall, monitor, security 2

	if out := say(t, env, p, ctx, "run pass_breaker"); !strings.Contains(out, "proxy") {
		t.Errorf("the password was attacked through a closed proxy:\n%s", out)
	}
	if out := say(t, env, p, ctx, "run firewall_bypass"); !strings.Contains(out, "proxy") {
		t.Errorf("the firewall was attacked through a closed proxy:\n%s", out)
	}
	// The monitor stands outside the order, so it can be masked at once.
	if out := say(t, env, p, ctx, "run monitor_mask"); !strings.Contains(out, "MonitorMask v1 running") {
		t.Errorf("masking the monitor first:\n%s", out)
	}
	if out := say(t, env, p, ctx, "run monitor_mask"); !strings.Contains(out, "already running") {
		t.Errorf("the same program twice:\n%s", out)
	}
	// Two fit in the starting gateway's memory; a third does not.
	if out := say(t, env, p, ctx, "run proxy_bypass"); !strings.Contains(out, "ProxyBypass v1 running") {
		t.Errorf("opening the proxy:\n%s", out)
	}
	if out := say(t, env, p, ctx, "run firewall_bypass"); !strings.Contains(out, "2 program(s) fit") {
		t.Errorf("a third program in a two-slot gateway:\n%s", out)
	}
	// What the gateway cannot run at all is refused before it starts.
	if out := say(t, env, p, ctx, "run decrypter"); !strings.Contains(out, "do not have") {
		t.Errorf("a program the run does not own:\n%s", out)
	}
	if out := say(t, env, p, ctx, "run nonsense"); !strings.Contains(out, "No program is called") {
		t.Errorf("a program nobody wrote:\n%s", out)
	}
	if out := say(t, env, p, ctx, "stop proxy_bypass"); !strings.Contains(out, "Stopped") {
		t.Errorf("stopping a program:\n%s", out)
	}
	if out := say(t, env, p, ctx, "stop proxy_bypass"); !strings.Contains(out, "not running") {
		t.Errorf("stopping it twice:\n%s", out)
	}
}

// TestANewerVersionIsNoFaster: the processor alone sets a program's pace. The
// second version of PassBreaker is set the same work as the first against the
// same server, and takes the same time; what a version buys is the servers it
// reaches.
func TestANewerVersionIsNoFaster(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	account := accounts[0]
	ctx := context.Background()
	target, ok := env.World.ServerByID("practice")
	if !ok {
		t.Fatal("the test world has no practice machine")
	}
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Store.InstallSoftware(ctx, run.ID, "pass_breaker", 2); err != nil {
		t.Fatal(err)
	}
	if run, err = env.Store.ActiveRun(ctx, account); err != nil {
		t.Fatal(err)
	}
	breaker, _ := env.World.SoftwareByID("pass_breaker")
	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.step(Tick, env.Now())
	second, err := e.StartTool(account, run, breaker, 2)
	if err != nil {
		t.Fatal(err)
	}
	if first := toolWork(target.Security); second.work != first {
		t.Errorf("version 2 is set %.0f MHz·s of work, version 1 %.0f", second.work, first)
	}
	if left := e.ConnectionView(account).Tools[0].Left; left != ToolTime(LayerPassword, target.Security, run.Gateway.CPUMHz, 1).Seconds() {
		t.Errorf("version 2 has %.1f s to go, want the %.1f s version 1 takes", left, ToolTime(LayerPassword, target.Security, run.Gateway.CPUMHz, 1).Seconds())
	}
}

// cappedWorldVaults are two vaults with nothing in the way but a password:
// one at the first version's limit, one beyond it.
var cappedWorldVaults = &fstest.MapFile{Data: []byte(`
id: vaults
name: Vaults
type: CORPORATE
location: { x: 70, y: 70 }
servers:
  - { id: edge, name: Edge Vault, ip: 172.16.9.4, security: 4 }
  - { id: deep, name: Deep Vault, ip: 172.16.9.6, security: 6, location: { x: 80, y: 80 } }
`)}

// cappedWorld is the test world with the reach of the shipped catalogue:
// PassBreaker v1 works on servers up to security 4, v2 up to 7, v3 on any;
// with a server at the first version's limit and one beyond it.
func cappedWorld(t *testing.T) *world.World {
	t.Helper()
	files := testCatalogue()
	text := string(files["software.yaml"].Data)
	for _, c := range [][2]string{
		{"      - { version: 1, price: 1000, size_mb: 2, cpu_mhz: 0, ram_mb: 0 }\n      - { version: 2, price: 3000, size_mb: 3, cpu_mhz: 0, ram_mb: 0, gives: a second version }\n",
			"      - { version: 1, price: 1000, size_mb: 2, cpu_mhz: 0, ram_mb: 0, reach: 4 }\n      - { version: 2, price: 3000, size_mb: 3, cpu_mhz: 0, ram_mb: 0, reach: 7 }\n      - { version: 3, price: 8000, size_mb: 4, cpu_mhz: 0, ram_mb: 0 }\n"},
	} {
		if !strings.Contains(text, c[0]) {
			t.Fatal("the test catalogue's PassBreaker is not as this test expects")
		}
		text = strings.Replace(text, c[0], c[1], 1)
	}
	files["software.yaml"] = &fstest.MapFile{Data: []byte(text)}
	files["orgs/vaults.yaml"] = cappedWorldVaults
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// TestAVersionReachesOnlySoFar: a version of a program that breaks a layer
// works on servers up to its reach and is refused beyond it — before it
// starts, so nothing is set to work and no trace is armed — and a newer
// version reaches further.
func TestAVersionReachesOnlySoFar(t *testing.T) {
	env, now, accounts := engineEnvIn(t, cappedWorld(t), "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	for _, id := range []string{"edge", "deep"} {
		if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, id); err != nil {
			t.Fatal(err)
		}
	}
	connect := func(ip string) {
		t.Helper()
		say(t, env, p, ctx, "connect "+ip)
		*now = now.Add(Handshake)
		e.step(Tick, env.Now())
	}

	if out := say(t, env, p, ctx, "tools"); !strings.Contains(out, "PassBreaker v1 (up to security 4)") {
		t.Errorf("tools does not say how far the first version reaches:\n%s", out)
	}
	out := say(t, env, p, ctx, "shop")
	for _, want := range []string{"v2 $3,000: up to security 7", "v3 $8,000: any security"} {
		if !strings.Contains(out, want) {
			t.Errorf("the shop lacks %q:\n%s", want, out)
		}
	}
	for _, item := range env.shopViews(mustRun(t, env, p.AccountID)) {
		switch item.ID {
		case "pass_breaker":
			if item.OwnedAbout != "up to security 4" {
				t.Errorf("the shop says the version owned reaches %q", item.OwnedAbout)
			}
		case "log_wiper":
			for _, v := range append(item.ForSale, PriceView{About: item.OwnedAbout}) {
				if strings.Contains(v.About, "security") {
					t.Errorf("a program whose versions all reach everywhere is sold with a reach: %q", v.About)
				}
			}
		}
	}

	// At its limit the first version works.
	connect("172.16.9.4")
	if out := say(t, env, p, ctx, "run pass_breaker"); !strings.Contains(out, "PassBreaker v1 running") {
		t.Errorf("v1 against security 4:\n%s", out)
	}
	say(t, env, p, ctx, "stop pass_breaker")
	say(t, env, p, ctx, "disconnect")

	// Beyond it, it is refused before it starts.
	connect("172.16.9.6")
	out = say(t, env, p, ctx, "run pass_breaker")
	if !strings.Contains(out, "PassBreaker v1 works on servers up to security 4, and this one is beyond it.") {
		t.Errorf("v1 against security 6:\n%s", out)
	}
	if strings.Contains(out, "security 6") {
		t.Errorf("the refusal tells the security a probe would:\n%s", out)
	}
	if view := e.ConnectionView(p.AccountID); view == nil || len(view.Tools) != 0 {
		t.Errorf("a refused program is at work: %+v", view)
	}
	if tr, _ := e.Trace(p.AccountID); tr != nil {
		t.Error("a refused program armed the trace")
	}

	// The second version reaches it.
	if err := env.Store.InstallSoftware(ctx, mustRun(t, env, p.AccountID).ID, "pass_breaker", 2); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "run pass_breaker"); !strings.Contains(out, "PassBreaker v2 running") {
		t.Errorf("v2 against security 6:\n%s", out)
	}
}

// TestAVersionTheGatewayCannotRunLeavesTheOneBeforeIt: a version bought before
// the memory it needs does not stop the version before it from working, and
// where only the newer one would reach, the refusal says what it lacks; with
// the memory bought, the newer version is the one that runs.
func TestAVersionTheGatewayCannotRunLeavesTheOneBeforeIt(t *testing.T) {
	files := testCatalogue()
	text := string(files["software.yaml"].Data)
	old := "      - { version: 1, price: 1000, size_mb: 2, cpu_mhz: 0, ram_mb: 0 }\n      - { version: 2, price: 3000, size_mb: 3, cpu_mhz: 0, ram_mb: 0, gives: a second version }\n"
	if !strings.Contains(text, old) {
		t.Fatal("the test catalogue's PassBreaker is not as this test expects")
	}
	files["software.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(text, old,
		"      - { version: 1, price: 1000, size_mb: 2, cpu_mhz: 0, ram_mb: 0, reach: 4 }\n      - { version: 2, price: 3000, size_mb: 3, cpu_mhz: 0, ram_mb: 8192 }\n", 1))}
	files["orgs/vaults.yaml"] = cappedWorldVaults
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	env, now, accounts := engineEnvIn(t, w, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	run := mustRun(t, env, p.AccountID)
	for _, id := range []string{"edge", "deep"} {
		if err := env.Store.LearnServer(ctx, run.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.Store.InstallSoftware(ctx, run.ID, "pass_breaker", 2); err != nil {
		t.Fatal(err)
	}
	connect := func(ip string) {
		t.Helper()
		say(t, env, p, ctx, "disconnect")
		say(t, env, p, ctx, "connect "+ip)
		*now = now.Add(Handshake)
		e.step(Tick, env.Now())
	}

	connect("172.16.9.4")
	if out := say(t, env, p, ctx, "run pass_breaker"); !strings.Contains(out, "PassBreaker v1 running") {
		t.Errorf("with the second version bought before its memory:\n%s", out)
	}
	say(t, env, p, ctx, "stop pass_breaker")

	connect("172.16.9.6")
	out := say(t, env, p, ctx, "run pass_breaker")
	if !strings.Contains(out, "PassBreaker v1 works on servers up to security 4") ||
		!strings.Contains(out, "You have v2, but this gateway cannot run it: it needs 8 GB of memory.") {
		t.Errorf("beyond the first version, with the second one not runnable:\n%s", out)
	}

	usable := func() []int {
		t.Helper()
		view, err := env.RunState(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		var out []int
		for _, sw := range view.Software {
			if sw.ID == "pass_breaker" && sw.Usable {
				out = append(out, sw.Version)
			}
		}
		return out
	}
	if got := usable(); !slices.Equal(got, []int{1}) {
		t.Errorf("the panel is told versions %v of PassBreaker are the one `run` uses, want [1]", got)
	}

	if _, _, err := env.Store.BuyRAM(ctx, run.ID, 8192, store.Price{}, watch); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "run pass_breaker"); !strings.Contains(out, "PassBreaker v2 running") {
		t.Errorf("with the memory bought:\n%s", out)
	}
	if got := usable(); !slices.Equal(got, []int{2}) {
		t.Errorf("with the memory bought the panel is told %v, want [2]", got)
	}
}

// TestWhatAGatewayLacksIsNamed: a version the gateway cannot run is refused
// for the processor first, then for the memory.
func TestWhatAGatewayLacksIsNamed(t *testing.T) {
	sw := &world.Software{ID: "heavy", Name: "Heavy", Versions: []world.SoftwareVersion{
		{Version: 1, CPUMHz: 3000, RAMMB: 8192},
		{Version: 2, CPUMHz: 0, RAMMB: 16384},
	}}
	g := store.Gateway{CPUMHz: 2000, RAMMB: 4096}
	if got := cannotRun(g, sw, 1); got != "it needs a 3.0 GHz processor." {
		t.Errorf("a version too heavy for the processor: %q", got)
	}
	if got := cannotRun(g, sw, 2); got != "it needs 16 GB of memory." {
		t.Errorf("a version too heavy for the memory: %q", got)
	}
}

// TestAProgramFinishesInTheLoopAndOpensItsLayer is the whole of what a
// program does: it takes processor time, the loop gives it that time, and
// when it has had enough the layer is open — the password layer being the one
// that gives root.
func TestAProgramFinishesInTheLoopAndOpensItsLayer(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	account := accounts[0]
	target, ok := env.World.ServerByID("practice") // security 1, no layers but the password
	if !ok {
		t.Fatal("the test world has no practice machine")
	}
	run, err := env.Store.ActiveRun(context.Background(), account)
	if err != nil {
		t.Fatal(err)
	}
	breaker, _ := env.World.SoftwareByID("pass_breaker")

	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.step(Tick, env.Now())
	if _, err := e.StartTool(account, run, breaker, 1); err != nil {
		t.Fatal(err)
	}

	// Security 1 at 2000 MHz with one program running: two seconds of work.
	want := ToolTime(LayerPassword, target.Security, run.Gateway.CPUMHz, 1)
	if want != 2*time.Second {
		t.Fatalf("the practice machine takes %s, want 2s", want)
	}
	for range int(want/Tick) - 1 {
		*now = now.Add(Tick)
		e.step(Tick, env.Now())
	}
	if conn := e.Connection(account); conn.Root {
		t.Fatal("root before the program had finished")
	}
	*now = now.Add(Tick)
	e.step(Tick, env.Now())

	conn := e.Connection(account)
	if !conn.Root {
		t.Error("the password layer did not give root when the program finished")
	}
	if len(conn.tools) != 0 {
		t.Errorf("%d program(s) still running after finishing", len(conn.tools))
	}
	// The browser was told, and the last thing it was told carries no
	// running programs and the layer open.
	// The browser was told. Among everything the tick published — the trace
	// the program armed included — the last word on the connection has root
	// and nothing running.
	sent := out.all()
	if len(sent) == 0 {
		t.Fatal("nothing was published while a program ran")
	}
	var last *ConnectionDelta
	for _, s := range sent {
		if d, ok := s.delta.(ConnectionDelta); ok {
			last = &d
		}
	}
	if last == nil {
		t.Fatalf("no connection delta among %d published", len(sent))
	}
	if !last.Connection.Root || len(last.Connection.Tools) != 0 {
		t.Errorf("the last word on the connection says root=%v, %d running",
			last.Connection.Root, len(last.Connection.Tools))
	}
}

// TestTwoProgramsEachTakeTwiceAsLong is the shared processor as a limit: what
// runs together runs slower, each of them.
func TestTwoProgramsEachTakeTwiceAsLong(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	account := accounts[0]
	target, _ := env.World.ServerByID("fort-main") // security 2, with a monitor
	run, err := env.Store.ActiveRun(context.Background(), account)
	if err != nil {
		t.Fatal(err)
	}
	proxy, _ := env.World.SoftwareByID("proxy_bypass")
	mask, _ := env.World.SoftwareByID("monitor_mask")

	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.step(Tick, env.Now())
	if _, err := e.StartTool(account, run, proxy, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := e.StartTool(account, run, mask, 1); err != nil {
		t.Fatal(err)
	}

	// Alone each would need four seconds; together they need eight, so after
	// four they are halfway.
	alone := ToolTime(LayerPassword, target.Security, run.Gateway.CPUMHz, 1)
	for range int(alone / Tick) {
		*now = now.Add(Tick)
		e.step(Tick, env.Now())
	}
	view := e.ConnectionView(account)
	if len(view.Tools) != 2 {
		t.Fatalf("%d program(s) running, want 2", len(view.Tools))
	}
	for _, tool := range view.Tools {
		if math.Abs(tool.Progress-0.5) > 0.02 {
			t.Errorf("%s is %.0f%% done after the time one program alone would need, want about 50%%",
				tool.Name, tool.Progress*100)
		}
	}
}

// TestLeavingClosesWhatWasOpened is the rule that makes a break-in cost
// something every time: the layers belong to the connection, not to the run.
func TestLeavingClosesWhatWasOpened(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	account := accounts[0]
	target, _ := env.World.ServerByID("practice")
	run, _ := env.Store.ActiveRun(context.Background(), account)
	breaker, _ := env.World.SoftwareByID("pass_breaker")

	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.step(Tick, env.Now())
	if _, err := e.StartTool(account, run, breaker, 1); err != nil {
		t.Fatal(err)
	}
	for range 25 {
		*now = now.Add(Tick)
		e.step(Tick, env.Now())
	}
	if conn := e.Connection(account); !conn.Root {
		t.Fatal("no root after two and a half seconds on a security 1 machine")
	}

	if _, err := e.Disconnect(account); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	conn := e.Connection(account)
	if conn.Root {
		t.Error("coming back to a server kept the root from the last visit")
	}
	if len(conn.tools) != 0 {
		t.Error("a new connection carries the programs of the old one")
	}
}

// TestReadingNeedsRootUnlessTheServerPublishesIt is the one thing root is for
// in this milestone. A public service hands out what it publishes and keeps
// the rest behind root like any other machine, which is why the register can
// be read from the first minute and its own database cannot.
func TestReadingNeedsRootUnlessTheServerPublishesIt(t *testing.T) {
	env, p, ctx := start(t)

	say(t, env, p, ctx, "connect 10.10.10.50") // the public register
	out := say(t, env, p, ctx, "ls")
	if !strings.Contains(out, "/pub/about.txt") || !strings.Contains(out, "/data/registry.db") {
		t.Errorf("ls on the register:\n%s", out)
	}
	if !strings.Contains(out, "sensitive, needs root") {
		t.Errorf("ls does not say what is out of reach:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cat /pub/about.txt"); !strings.Contains(out, "public register of every") {
		t.Errorf("reading what the register publishes:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cat /data/registry.db"); !strings.Contains(out, "Not without root") {
		t.Errorf("the register's own database was handed over:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cat /nothing/here"); !strings.Contains(out, "No file at") {
		t.Errorf("reading a file that is not there:\n%s", out)
	}

	// Nothing can be read while the connection is still coming up, whatever
	// it is. A machine that publishes nothing is covered by TestWhatRootOpens,
	// where the loop finishes the handshake.
	say(t, env, p, ctx, "disconnect")
	say(t, env, p, ctx, "connect 10.0.0.1")
	if out := say(t, env, p, ctx, "ls"); !strings.Contains(out, "still coming up") {
		t.Errorf("a connection was read mid-handshake:\n%s", out)
	}
}

// TestWhatRootOpens finishes the password layer in the loop and then reads the
// file that needed it, which is the whole of a break-in in this milestone.
func TestWhatRootOpens(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	target, _ := env.World.ServerByID("practice")
	run, _ := env.Store.ActiveRun(ctx, account)
	breaker, _ := env.World.SoftwareByID("pass_breaker")

	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.step(Tick, env.Now())

	// Connected, and the machine gives nothing: it publishes nothing.
	if out := say(t, env, p, ctx, "cat /readme.txt"); !strings.Contains(out, "Not without root") {
		t.Errorf("a private machine was read without root:\n%s", out)
	}
	if out := say(t, env, p, ctx, "ls"); !strings.Contains(out, "needs root") {
		t.Errorf("ls on a private machine without root:\n%s", out)
	}

	if _, err := e.StartTool(account, run, breaker, 1); err != nil {
		t.Fatal(err)
	}
	for range 25 {
		*now = now.Add(Tick)
		e.step(Tick, env.Now())
	}

	if out := say(t, env, p, ctx, "cat /readme.txt"); !strings.Contains(out, "Nothing here matters") {
		t.Errorf("with root, the file is still refused:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cat /notes/plans.txt"); !strings.Contains(out, "rather keep") {
		t.Errorf("with root, the sensitive file is still refused:\n%s", out)
	}
	if out := say(t, env, p, ctx, "status"); !strings.Contains(out, "password open") {
		t.Errorf("status does not report the open layer:\n%s", out)
	}
}

// TestRootOutlivesTheConnectionButTheLayersDoNot is the decision behind
// working a route out in advance: root won on a server outlives the
// connection, while the proxy and the firewall are the connection's and close
// with it.
func TestRootOutlivesTheConnectionButTheLayersDoNot(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	relay, _ := env.World.ServerByID("relay-1") // an ISP relay: password only
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	breaker, _ := env.World.SoftwareByID("pass_breaker")

	e.Join(account)
	if _, err := e.Connect(account, relay, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	if _, err := e.StartTool(account, run, breaker, 1); err != nil {
		t.Fatal(err)
	}
	// Security 2 at 2000 MHz: four seconds.
	for range 45 {
		*now = now.Add(Tick)
		e.tick(ctx, Tick, env.Now())
	}
	if !e.Connection(account).Root {
		t.Fatal("no root after the program had had its time")
	}

	// Written down, so it survives the connection.
	run, err = env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	if !holdsRoot(run, relay.ID) {
		t.Fatal("the root won on the relay was not written down for the run")
	}
	if _, err := e.Disconnect(account); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Connect(account, relay, run); err != nil {
		t.Fatal(err)
	}
	if conn := e.Connection(account); !conn.Root {
		t.Error("coming back to a relay it holds root on, the run had to break in again")
	}

	// The outer layers are not kept: a server with a proxy and a firewall
	// still has to be opened, root or no root.
	fort, _ := env.World.ServerByID("fort-main")
	if err := env.Store.GrantRoot(ctx, run.ID, fort.ID, env.Now()); err != nil {
		t.Fatal(err)
	}
	if run, err = env.Store.ActiveRun(ctx, account); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Disconnect(account); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Connect(account, fort, run); err != nil {
		t.Fatal(err)
	}
	conn := e.Connection(account)
	if !conn.Root {
		t.Error("the root written down for this run did not stand")
	}
	if conn.open[LayerProxy] || conn.open[LayerFirewall] {
		t.Error("the proxy or the firewall was kept; those belong to the connection")
	}
}

// TestACommandReadsTheConnectionWhileTheLoopMovesIt runs a command against the
// connection while the loop finishes a program on it and opens a layer. The
// command has to work on a copy of its own; the race detector, which CI runs,
// finds any memory the two still share.
func TestACommandReadsTheConnectionWhileTheLoopMovesIt(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	target, _ := env.World.ServerByID("fort-main") // a proxy and a firewall before the password
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	proxy, _ := env.World.SoftwareByID("proxy_bypass")
	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	if _, err := e.StartTool(account, run, proxy, 1); err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	refused := make(chan string, 1)
	go func() {
		said := ""
		for {
			select {
			case <-stop:
				refused <- said
				return
			default:
			}
			// The proxy, then the firewall, are still in the way: the refusal
			// names the next layer, read from the connection.
			if r, err := env.Execute(ctx, p, "run pass_breaker"); err == nil && strings.Contains(text(r), "Not yet") {
				said = text(r)
			}
		}
	}()
	// The clock is left alone while the command runs, so the two goroutines
	// share nothing but the game itself.
	for range 60 {
		e.tick(ctx, Tick, env.Now())
		time.Sleep(5 * time.Millisecond)
	}
	close(stop)
	if said := <-refused; said == "" {
		t.Fatal("starting the password breaker out of order was never refused")
	}
	if c := e.Connection(account); c == nil || !c.open[LayerProxy] {
		t.Error("the loop never opened the proxy")
	}
}

// TestRootLapsesAfterADayOfPlay: root won on a server holds for a day of the
// game's clock while the player plays; then the password has changed, and
// coming back means breaking in again, and the list of servers stops saying
// root. Winning it again starts a new day.
func TestRootLapsesAfterADayOfPlay(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	relay, _ := env.World.ServerByID("relay-1")
	grant := func() {
		t.Helper()
		if err := env.Store.GrantRoot(ctx, mustRun(t, env, account).ID, relay.ID, env.Now()); err != nil {
			t.Fatal(err)
		}
	}
	play := func(seconds int64) {
		t.Helper()
		if err := env.Store.AddExposure(ctx, []int64{account}, seconds); err != nil {
			t.Fatal(err)
		}
	}
	connect := func() *Connection {
		t.Helper()
		if e.Connection(account) != nil {
			if _, err := e.Disconnect(account); err != nil {
				t.Fatal(err)
			}
		}
		e.Join(account)
		if _, err := e.Connect(account, relay, mustRun(t, env, account)); err != nil {
			t.Fatal(err)
		}
		return e.Connection(account)
	}
	listed := func() bool {
		t.Helper()
		for _, k := range env.knownViews(mustRun(t, env, account), nil, nil) {
			if k.server == relay.ID {
				return k.Root
			}
		}
		t.Fatal("the relay is not among the servers the run knows")
		return false
	}

	grant()
	play(RootLasts - GameHour)
	if !connect().Root || !listed() {
		t.Fatal("root lapsed before its day was up")
	}
	if out := say(t, env, p, ctx, "servers"); !strings.Contains(out, "you hold root here, 0d 01h 00m of play left") {
		t.Errorf("an hour before root lapses, servers reads:\n%s", out)
	}
	play(GameHour)
	if connect().Root || listed() {
		t.Error("root held past its day")
	}
	if out := say(t, env, p, ctx, "servers"); strings.Contains(out, "you hold root here") {
		t.Errorf("once root has lapsed, servers reads:\n%s", out)
	}
	grant()
	if !connect().Root || !listed() {
		t.Error("root won again did not stand")
	}
	if out := say(t, env, p, ctx, "servers"); !strings.Contains(out, "you hold root here, 1d 00h 00m of play left") {
		t.Errorf("root won again does not start a new day:\n%s", out)
	}
}

// TestConnectingSaysWhenRootIsStillHeld: coming back to a server the run still
// holds root on, the answer says so, and for how long; without it, it says
// what is in the way.
func TestConnectingSaysWhenRootIsStillHeld(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)

	if out := say(t, env, p, ctx, "connect 203.0.113.50"); !strings.Contains(out, "Connected without root.") {
		t.Errorf("connecting without root:\n%s", out)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	say(t, env, p, ctx, "disconnect")

	if err := env.Store.GrantRoot(ctx, mustRun(t, env, p.AccountID).ID, "relay-1", env.Now()); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, GameHour); err != nil {
		t.Fatal(err)
	}
	out := say(t, env, p, ctx, "connect 203.0.113.50")
	if !strings.Contains(out, "Connected. You hold root here still, 0d 23h 00m of play left.") {
		t.Errorf("connecting with root held:\n%s", out)
	}
	if strings.Contains(out, "without root") {
		t.Errorf("the answer says there is no root:\n%s", out)
	}
}

// TestTheBrowserHearsWhenRootLapses: the list of servers the panel shows says
// where the run holds root, so when a root runs out with the play just
// counted, the run state goes out again — once, not on every count after.
func TestTheBrowserHearsWhenRootLapses(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	if err := env.Store.GrantRoot(ctx, mustRun(t, env, account).ID, "relay-1", env.Now()); err != nil {
		t.Fatal(err)
	}
	runs := func() int {
		n := 0
		for _, s := range out.all() {
			if s.kind == DeltaRun && s.account == account {
				n++
			}
		}
		return n
	}
	for _, step := range []struct {
		played int64
		want   int
	}{
		{RootLasts - 1, 0}, // still held
		{2, 1},             // ran out with this count
		{100, 1},           // long gone: nothing new to say
	} {
		if err := env.Store.AddExposure(ctx, []int64{account}, step.played); err != nil {
			t.Fatal(err)
		}
		e.refreshRoots(ctx, []int64{account})
		if got := runs(); got != step.want {
			t.Errorf("after %d more seconds of play the run state went out %d times, want %d", step.played, got, step.want)
		}
	}
}

// TestAProgramThatOpensNoLayerIsNotRun: a program that opens no layer is not
// set against a server by `run`, which names the command that uses it
// instead, or says it works by itself when no command does.
func TestAProgramThatOpensNoLayerIsNotRun(t *testing.T) {
	env, p, ctx := start(t)
	for _, id := range []string{decrypter, informantTool} {
		if err := env.Store.InstallSoftware(ctx, mustRun(t, env, p.AccountID).ID, id, 1); err != nil {
			t.Fatal(err)
		}
	}
	for line, want := range map[string]string{
		"run address_probe": "AddressProbe is not set to work with `run`: `probe <ip>` uses it.",
		"run log_wiper":     "LogWiper is not set to work with `run`: `log wipe` uses it.",
		"run file_copier":   "FileCopier is not set to work with `run`: `cp <path>` uses it.",
		"run file_shredder": "FileShredder is not set to work with `run`: `rm <path>` uses it.",
		"run decrypter":     "Decrypter is not set to work with `run`: `decrypt <path>` uses it.",
		"run informant":     "Informant is not run against a server: it works by itself.",
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s:\n%s\nwant %q", line, out, want)
		}
	}
}
