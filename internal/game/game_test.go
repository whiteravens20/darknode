// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/store/storetest"
	"github.com/whiteravens20/darknode/internal/world"
)

func testWorld(t *testing.T) *world.World {
	t.Helper()
	w, err := world.Load(testCatalogue())
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// testCatalogue is the test world as the files it is loaded from, for a test
// that needs something added to it.
func testCatalogue() fstest.MapFS {
	return fstest.MapFS{
		"world.yaml": {Data: []byte(`
epoch: 2049-01-01T00:00:00Z
start:
  links: [practice, home-bank, relay-1, relay-2, relay-3, registry, fort-main]
  bank: home-bank
  software:
    - { id: pass_breaker, version: 1 }
    - { id: address_probe, version: 1 }
    - { id: firewall_bypass, version: 1 }
    - { id: proxy_bypass, version: 1 }
    - { id: monitor_mask, version: 1 }
    - { id: log_wiper, version: 1 }
    - { id: file_copier, version: 1 }
    - { id: file_shredder, version: 1 }
`)},
		"software.yaml": {Data: []byte(`
software:
  - id: pass_breaker
    name: PassBreaker
    description: A test program.
    versions:
      - { version: 1, price: 1000, size_mb: 2, cpu_mhz: 0, ram_mb: 0 }
      - { version: 2, price: 3000, size_mb: 3, cpu_mhz: 0, ram_mb: 0, gives: a second version }
  - id: address_probe
    name: AddressProbe
    description: Looks a server up before you connect.
    versions: [{ version: 1, price: 1500, size_mb: 1, cpu_mhz: 0, ram_mb: 0 }]
  - id: firewall_bypass
    name: FirewallBypass
    description: Opens the firewall.
    versions: [{ version: 1, price: 1500, size_mb: 2, cpu_mhz: 0, ram_mb: 0 }]
  - id: proxy_bypass
    name: ProxyBypass
    description: Opens the proxy.
    versions: [{ version: 1, price: 2000, size_mb: 2, cpu_mhz: 0, ram_mb: 0 }]
  - id: monitor_mask
    name: MonitorMask
    description: Hides a connection from a monitor.
    versions: [{ version: 1, price: 2500, size_mb: 2, cpu_mhz: 0, ram_mb: 0 }]
  - id: file_copier
    name: FileCopier
    description: Takes a copy of a file somebody marked sensitive.
    versions: [{ version: 1, price: 800, size_mb: 1, cpu_mhz: 0, ram_mb: 0 }]
  - id: file_shredder
    name: FileShredder
    description: Destroys a file somebody marked sensitive.
    versions: [{ version: 1, price: 1200, size_mb: 1, cpu_mhz: 0, ram_mb: 0 }]
  - id: log_wiper
    name: LogWiper
    description: Clears the lines you left in a log.
    versions:
      - { version: 1, price: 500, size_mb: 1, cpu_mhz: 0, ram_mb: 0, gives: leaves a mark }
      - { version: 2, price: 2000, size_mb: 2, cpu_mhz: 0, ram_mb: 0, gives: leaves nothing }
      - { version: 3, price: 5000, size_mb: 3, cpu_mhz: 0, ram_mb: 0, gives: leaves an ordinary entry }
  - id: decrypter
    name: Decrypter
    description: Heavy on the processor and the memory.
    versions: [{ version: 1, price: 3000, size_mb: 3, cpu_mhz: 3000, ram_mb: 8192 }]
  - id: informant
    name: Informant
    description: Tells whose investigation it is, and with the second version how far it has come.
    versions:
      - { version: 1, price: 2500, size_mb: 1, cpu_mhz: 0, ram_mb: 0 }
      - { version: 2, price: 6000, size_mb: 2, cpu_mhz: 0, ram_mb: 0, gives: says how far it has come }
`)},
		"orgs/academy.yaml": {Data: []byte(`
id: academy
name: Practice Academy
type: DARKNODE_TEST
location: { x: 10, y: 10 }
servers:
  - id: practice
    name: Practice Machine
    ip: 10.0.0.1
    security: 1
    files:
      - { path: /readme.txt, size_mb: 1, content: "Nothing here matters.\nTry your programs." }
      - { path: /notes/plans.txt, size_mb: 50000, sensitive: true, content: What the owner would rather keep. }
`)},
		"orgs/bank.yaml": {Data: []byte(`
id: bank
name: Home Bank
type: BANK
location: { x: 20, y: 20 }
servers: [{ id: home-bank, name: Home Bank, ip: 172.16.0.1, security: 5, firewall: true }]
`)},
		"orgs/carrier.yaml": {Data: []byte(`
id: carrier
name: Test Carrier
type: ISP
location: { x: 30, y: 30 }
servers:
  - { id: relay-1, name: Test Relay One, ip: 203.0.113.50, security: 2, location: { x: 30, y: 70 } }
  - { id: relay-2, name: Test Relay Two, ip: 203.0.113.51, security: 2, location: { x: 40, y: 70 } }
  - { id: relay-3, name: Test Relay Three, ip: 203.0.113.52, security: 2, location: { x: 50, y: 70 } }
`)},
		"orgs/fort.yaml": {Data: []byte(`
id: fort
name: Fort Holdings
type: CORPORATE
location: { x: 50, y: 50 }
servers:
  - id: fort-main
    name: Fort Holdings
    ip: 172.16.0.9
    location: { x: 70, y: 20 }
    security: 2
    proxy: true
    firewall: true
    monitor: true
    files:
      - { path: /data/ledger.db, size_mb: 50000, sensitive: true, content: The ledger. }
  - id: fort-annex
    name: Fort Holdings, Annex
    ip: 172.16.0.10
    security: 3
    firewall: true
    files:
      - { path: /pub/notice.txt, size_mb: 1, content: Nothing of interest. }
      - { path: /data/clients.db, size_mb: 200000, sensitive: true, content: "Who pays them, and for what." }
`)},
		// A register of records, in the hardest band, where no draw of a new
		// agent's board reaches.
		"orgs/ssn.yaml": {Data: []byte(`
id: ssn
name: Test Social Register
type: SOCIAL_SECURITY
faction: GOVERNMENT
location: { x: 85, y: 40 }
servers:
  - id: ssn-register
    name: Test Social Register
    ip: 192.0.2.80
    security: 9
    files:
      - { path: /pub/notice.txt, size_mb: 1, content: Records are kept here. }
      - path: /records/0001.rec
        size_mb: 1
        content: A person on file.
        fields:
          - { name: status, value: active, wanted: [deceased, suspended] }
          - { name: employer, value: Fort Holdings, wanted: [Home Bank] }
      - { path: /home/aclerk/rota.txt, size_mb: 1, content: Mondays at the counter. }
      - { path: /home/bkeeper/keys.txt, size_mb: 1, content: The archive key is in the second drawer. }
    people:
      - name: Ann Clerk
        role: clerk
        home: /home/aclerk
        evidence:
          - { name: payments.csv, size_mb: 1, content: Pensions paid to the dead into her own account. }
          - { name: letters.txt, size_mb: 1, content: Letters to a buyer of the register. }
          - { name: diary.txt, size_mb: 2, content: A diary of what she took and when. }
      - { name: Bob Keeper, role: archivist, home: /home/bkeeper }
`)},
		"orgs/registry.yaml": {Data: []byte(`
id: registry
name: Test Registry
type: INTERNIC
location: { x: 40, y: 40 }
servers:
  - id: registry
    name: Test Registry
    ip: 10.10.10.50
    security: 4
    files:
      - { path: /pub/about.txt, size_mb: 1, content: The public register of every organisation. }
      - { path: /data/registry.db, size_mb: 200000, sensitive: true, content: The entries nobody paid to publish. }
`)},
	}
}

func testEnv(t *testing.T) (*Env, Player) {
	t.Helper()
	s := storetest.Open(t)
	ctx := context.Background()
	a, err := s.CreateAccount(ctx, store.NewAccount{
		Username: "Tester", PasswordHash: "x", SessionHash: []byte("s"), SessionExpires: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	launched := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	env := &Env{
		Store: s,
		World: testWorld(t),
		Clock: Clock{Epoch: time.Date(2049, 1, 1, 0, 0, 0, 0, time.UTC), Launched: launched},
		Now:   func() time.Time { return launched.Add(90 * time.Second) },
	}
	// The commands that build a route or open a connection work on live
	// state, which the loop holds, so a test of them needs one.
	NewEngine(env, &recorder{}, quietLogger())
	return env, Player{AccountID: a.ID, Username: a.Username}
}

func text(r Result) string {
	var b strings.Builder
	for _, l := range r.Lines {
		b.WriteString(l.Text + "\n")
	}
	return b.String()
}

func TestTokenize(t *testing.T) {
	cases := map[string][]string{
		"":                       nil,
		"   ":                    nil,
		"status":                 {"status"},
		"  run   new ":           {"run", "new"},
		`cat "my file.txt"`:      {"cat", "my file.txt"},
		`say "a \"quoted\" one"`: {"say", `a "quoted" one`},
		`x ""`:                   {"x", ""},
	}
	for in, want := range cases {
		got, err := Tokenize(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Tokenize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := Tokenize(`cat "open`); !errors.Is(err, ErrUnclosedQuote) {
		t.Errorf("an unclosed quote was accepted: %v", err)
	}
}

// requote writes a token as a quoted word, so that Tokenize reads it back
// unchanged whatever is inside it.
func requote(token string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range token {
		if r == '"' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// FuzzTokenize throws anything at the one piece of the game that reads what a
// player typed. Tokenize stands in front of every command, so a line that
// makes it panic would take the request down, and a line it reads two
// different ways would make a command do something else than it says.
//
// The property: whatever Tokenize found, writing those words back as quoted
// words and reading them again gives the same words. That is what keeps a
// file name with a space, a quote or a backslash in it whole on its way
// through the terminal.
func FuzzTokenize(f *testing.F) {
	for _, seed := range []string{
		"", "   ", "status", "run new", "  run   new ",
		`cat "my file.txt"`, `say "a \"quoted\" one"`, `cat "back\\slash"`,
		`x ""`, `cat "open`, "\t\ttabs\t", "ęóąśłżźćń", "\x00\x01",
		strings.Repeat("a ", 100), strings.Repeat(`"`, 9),
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, line string) {
		tokens, err := Tokenize(line)
		if err != nil {
			if !errors.Is(err, ErrUnclosedQuote) {
				t.Fatalf("Tokenize(%q) failed with an unexpected error: %v", line, err)
			}
			if tokens != nil {
				t.Fatalf("Tokenize(%q) returned %q together with an error", line, tokens)
			}
			return
		}
		written := make([]string, 0, len(tokens))
		for _, token := range tokens {
			written = append(written, requote(token))
		}
		again, err := Tokenize(strings.Join(written, " "))
		if err != nil {
			t.Fatalf("Tokenize(%q) = %q; written back as %s it no longer parses: %v",
				line, tokens, strings.Join(written, " "), err)
		}
		if !slices.Equal(again, tokens) {
			t.Fatalf("Tokenize(%q) = %q; written back and read again it is %q", line, tokens, again)
		}
	})
}

func TestCommandsWithoutARun(t *testing.T) {
	env, p := testEnv(t)
	ctx := context.Background()
	for _, line := range []string{"status", "servers"} {
		r, err := env.Execute(ctx, p, line)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text(r), "run new") || r.Lines[0].Kind != KindError {
			t.Errorf("%s without a run: %q", line, text(r))
		}
	}
	r, _ := env.Execute(ctx, p, "whoami")
	if text(r) != "Agent Tester\n" {
		t.Errorf("whoami = %q", text(r))
	}
	r, _ = env.Execute(ctx, p, "HELP")
	if !strings.Contains(text(r), "run new") || !strings.Contains(text(r), "logout") {
		t.Errorf("help does not list the commands: %q", text(r))
	}
	r, _ = env.Execute(ctx, p, "frobnicate now")
	if !strings.Contains(text(r), `Unknown command "frobnicate"`) {
		t.Errorf("unknown command: %q", text(r))
	}
	r, _ = env.Execute(ctx, p, "clear")
	if !strings.Contains(text(r), "handled by your terminal") {
		t.Errorf("a client command reached the server unexplained: %q", text(r))
	}
	r, _ = env.Execute(ctx, p, strings.Repeat("x", MaxLineLength+1))
	if !strings.Contains(text(r), "too long") {
		t.Errorf("an over-long line: %q", text(r))
	}
}

func TestRunNewThenStatusAndServers(t *testing.T) {
	env, p := testEnv(t)
	ctx := context.Background()
	r, err := env.Execute(ctx, p, "run new")
	if err != nil || !r.Changed || r.Lines[0].Kind != KindOK {
		t.Fatalf("run new: %+v %v", r, err)
	}
	r, _ = env.Execute(ctx, p, "run new")
	if !strings.Contains(text(r), "already have an active run") || r.Changed {
		t.Fatalf("second run new: %q", text(r))
	}

	r, err = env.Execute(ctx, p, "status")
	if err != nil {
		t.Fatal(err)
	}
	out := text(r)
	for _, want := range []string{
		"Agent       Tester",
		"World time  2049-01-01 01:30", // 90 real seconds after launch
		"Balance     $100 clean, $0 dirty",
		"CPU 2.0 GHz, RAM 4 GB, modem 100 Gbps, storage 2 TB (12 MB used), 2 NIC, security 1",
		"PassBreaker v1",
		"7 known servers",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("status lacks %q:\n%s", want, out)
		}
	}

	// Until a server is probed, the player sees the address and the name and
	// nothing else: not the type, not the security, not the layers.
	r, _ = env.Execute(ctx, p, "servers")
	out = text(r)
	for _, want := range []string{"10.0.0.1", "Home Bank", "not probed"} {
		if !strings.Contains(out, want) {
			t.Errorf("servers lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "BANK") || strings.Contains(out, "security 5") {
		t.Errorf("servers gives away what has not been probed:\n%s", out)
	}
}

func TestSnapshot(t *testing.T) {
	env, p := testEnv(t)
	ctx := context.Background()
	s, err := env.Snapshot(ctx, p)
	if err != nil || s.Run != nil || s.Account.Username != "Tester" {
		t.Fatalf("snapshot without a run: %+v %v", s, err)
	}
	if err := env.StartRun(ctx, p); err != nil {
		t.Fatal(err)
	}
	s, err = env.Snapshot(ctx, p)
	if err != nil || s.Run == nil {
		t.Fatalf("snapshot with a run: %+v %v", s, err)
	}
	// The eight programs a new gateway comes with take 12 MB of its disk.
	start := GatewayView{CPUMHz: 2000, RAMMB: 4096, ModemMbps: 100_000, StorageMB: 2_000_000, UsedMB: 12, NICCount: 2, Security: 1}
	if s.Run.Balance.Clean != StartBalance || s.Run.Gateway != start {
		t.Errorf("run view: %+v", s.Run)
	}
	if len(s.Run.Software) != 8 || s.Run.Software[0].Name != "AddressProbe" || len(s.Run.Known) != 7 {
		t.Errorf("software %+v, known %+v", s.Run.Software, s.Run.Known)
	}
	// The known servers come with what the player knows of them: the address
	// a line can be completed with, and the name.
	for _, k := range s.Run.Known {
		if k.IP == "" || k.Name == "" {
			t.Errorf("a known server without its address or name: %+v", k)
		}
	}

	// Each known server is placed on the map where the catalogue puts it.
	for _, k := range s.Run.Known {
		ip, _ := addr(k.IP)
		server, ok := env.World.ServerByIP(ip)
		if !ok || k.X != server.Location.X || k.Y != server.Location.Y {
			t.Errorf("%s went out at (%v, %v), want where the catalogue puts it", k.IP, k.X, k.Y)
		}
	}

	// What a probe shows comes only after the probe: a server nobody probed
	// goes out with its address and its name, and nothing in place of the rest.
	raw, err := json.Marshal(s.Run.Known)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(raw), `"probe":null`); got != len(s.Run.Known) {
		t.Errorf("%d of %d servers nobody probed went out without a probe: %s", got, len(s.Run.Known), raw)
	}
	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"fort-main", "registry"} { // a corporate server with every layer, and a public service
		if _, err := env.Store.MarkProbed(ctx, run.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	s, err = env.Snapshot(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range s.Run.Known {
		var want *ProbeView
		switch k.IP {
		case "172.16.0.9":
			want = &ProbeView{Type: "CORPORATE", Security: 2, Layers: []string{"proxy", "firewall", "password", "monitor"}}
		case "10.10.10.50":
			want = &ProbeView{Type: "INTERNIC", Security: 4, Public: true, Layers: []string{}}
		}
		if !reflect.DeepEqual(k.Probe, want) {
			t.Errorf("%s was sent as probed %+v, want %+v", k.IP, k.Probe, want)
		}
	}
	if raw, _ := json.Marshal(s.Run.Known); !strings.Contains(string(raw), `"layers":[]`) {
		t.Errorf("a public service went out with no list of layers: %s", raw)
	}

	// Each program says which layer it opens, if it opens one.
	for _, sw := range s.Run.Software {
		want := map[string]string{"pass_breaker": "password", "proxy_bypass": "proxy", "firewall_bypass": "firewall",
			"monitor_mask": "monitor"}[sw.ID]
		if sw.Opens != want {
			t.Errorf("%s opens %q, want %q", sw.ID, sw.Opens, want)
		}
	}
}

// TestWinningRootReachesTheServerList: the root a program wins is part of what
// the run knows of its servers, so the whole run goes out again when it is
// won, not only the connection.
func TestWinningRootReachesTheServerList(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	target, _ := env.World.ServerByID("practice")
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	breaker, _ := env.World.SoftwareByID("pass_breaker")

	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	if _, err := e.StartTool(account, run, breaker, 1); err != nil {
		t.Fatal(err)
	}
	for range 25 {
		*now = now.Add(Tick)
		e.tick(ctx, Tick, env.Now())
	}

	var last *RunView
	for _, s := range out.all() {
		if d, ok := s.delta.(RunDelta); ok {
			last = d.Run
		}
	}
	if last == nil {
		t.Fatal("no run state went out after root was won")
	}
	for _, k := range last.Known {
		if (k.IP == target.IP.String()) != k.Root {
			t.Errorf("after root was won on %s, %s went out with root=%v", target.IP, k.IP, k.Root)
		}
	}
}

// TestASnapshotSaysHowTheLastRunEnded: with no run under way, the snapshot
// carries how the last one ended and what it came to, until another starts.
// That is what a player who was away when the run ended comes back to.
func TestASnapshotSaysHowTheLastRunEnded(t *testing.T) {
	env, p := testEnv(t)
	ctx := context.Background()
	if s, err := env.Snapshot(ctx, p); err != nil || s.Run != nil || s.Ended != nil {
		t.Fatalf("before the first run: run %+v, ended %+v (%v)", s.Run, s.Ended, err)
	}

	say(t, env, p, ctx, "run new")
	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil || run == nil {
		t.Fatalf("active run: %+v %v", run, err)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 90); err != nil {
		t.Fatal(err)
	}
	if s, err := env.Snapshot(ctx, p); err != nil || s.Run == nil || s.Ended != nil {
		t.Fatalf("in the middle of a run: run %+v, ended %+v (%v)", s.Run, s.Ended, err)
	}

	at := env.Now()
	if err := env.Store.EndRun(ctx, run.ID, at, store.OutcomeArrest); err != nil {
		t.Fatal(err)
	}
	s, err := env.Snapshot(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if s.Run != nil || s.Ended == nil {
		t.Fatalf("after the run ended: run %+v, ended %+v", s.Run, s.Ended)
	}
	want := EndedView{
		Reason:     "An investigation followed the trail you left in the logs. They have you.",
		At:         env.Clock.Now(at).UTC(),
		TimeOnline: FormatGameDuration(90),
	}
	if *s.Ended != want {
		t.Errorf("the snapshot says the run ended as %+v, want %+v", *s.Ended, want)
	}

	// Another run takes its place.
	say(t, env, p, ctx, "run new")
	if s, err := env.Snapshot(ctx, p); err != nil || s.Run == nil || s.Ended != nil {
		t.Errorf("with a new run under way: run %+v, ended %+v (%v)", s.Run, s.Ended, err)
	}
}

// TestEveryRunHasAGatewayOfItsOwnOnTheMap: a run's gateway stands in a place
// of its own on the map, the same every time the run is drawn, inside the map
// and clear of every server in the world.
func TestEveryRunHasAGatewayOfItsOwnOnTheMap(t *testing.T) {
	env, p, ctx := start(t)
	first, err := env.RunState(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	again, err := env.RunState(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	at := first.GatewayAt
	if again.GatewayAt != at {
		t.Errorf("the gateway moved from %+v to %+v between two looks", at, again.GatewayAt)
	}
	if at.X < 0 || at.X > 100 || at.Y < 0 || at.Y > 100 {
		t.Errorf("the gateway stands off the map at %+v", at)
	}
	for _, s := range env.World.Servers {
		if d := math.Hypot(at.X-s.Location.X, at.Y-s.Location.Y); d < world.MinSpacing {
			t.Errorf("the gateway at %+v stands %.1f from %s", at, d, s.ID)
		}
	}
	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if other := env.gatewayAt(run.ID + 1); other == at {
		t.Errorf("two runs put their gateways in the same place, %+v", at)
	}
	// However many runs there are, none puts its gateway on a server.
	for id := range int64(200) {
		g := env.gatewayAt(id)
		for _, s := range env.World.Servers {
			if d := math.Hypot(g.X-s.Location.X, g.Y-s.Location.Y); d < world.MinSpacing {
				t.Fatalf("run %d put its gateway at %+v, %.1f from %s", id, g, d, s.ID)
			}
		}
	}
}
