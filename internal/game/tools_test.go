// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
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
		got := ToolTime(c.security, c.cpuMHz, c.shared).Seconds()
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
	if left := e.ConnectionView(account).Tools[0].Left; left != ToolTime(target.Security, run.Gateway.CPUMHz, 1).Seconds() {
		t.Errorf("version 2 has %.1f s to go, want the %.1f s version 1 takes", left, ToolTime(target.Security, run.Gateway.CPUMHz, 1).Seconds())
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
	want := ToolTime(target.Security, run.Gateway.CPUMHz, 1)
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
	alone := ToolTime(target.Security, run.Gateway.CPUMHz, 1)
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
		for _, k := range env.knownViews(mustRun(t, env, account)) {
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

// TestAProgramThatWorksByItselfIsNotRun: a program that opens no layer — the
// probe, the meter, the Informant — is not set against a server, and `run`
// says so instead of naming a layer that is not there.
func TestAProgramThatWorksByItselfIsNotRun(t *testing.T) {
	env, p, ctx := start(t)
	if out := say(t, env, p, ctx, "run address_probe"); !strings.Contains(out, "AddressProbe is not run against a server: it works by itself.") {
		t.Errorf("running the probe:\n%s", out)
	}
}
