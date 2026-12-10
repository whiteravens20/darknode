// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/whiteravens20/darknode/internal/world"
)

// TestTheShopSellsWhatTheCatalogueNames keeps the one list of prices: the
// shop shows what a run does not have yet, at the catalogue's prices, and
// says how much the player can spend.
func TestTheShopSellsWhatTheCatalogueNames(t *testing.T) {
	env, p, ctx := start(t)

	out := say(t, env, p, ctx, "shop")
	for _, want := range []string{
		"pass_breaker", "v2 $3,000", // the run has v1, so v2 is what is left
		"decrypter", "v1 $3,000", // nothing of it owned yet
		"log_wiper", "v2 $2,000: leaves nothing", "v3 $5,000: leaves an ordinary entry",
		"nothing left to buy", // one of everything else is owned already
		"You have $100 clean",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the shop lacks %q:\n%s", want, out)
		}
	}

	if out := say(t, env, p, ctx, "bank"); !strings.Contains(out, "$100") ||
		!strings.Contains(out, "(yours)") {
		t.Errorf("the bank says:\n%s", out)
	}
}

// TestTheShopSaysWhatEachVersionIsFor: the version the player has and each
// one for sale come with what sets them apart — what a version gives, and
// what it needs of the gateway — in the panel's views and in `shop` alike,
// one line a version; a version with nothing to tell it apart says nothing.
func TestTheShopSaysWhatEachVersionIsFor(t *testing.T) {
	env, p, ctx := start(t)
	views := map[string]ShopItemView{}
	for _, item := range env.shopViews(mustRun(t, env, p.AccountID)) {
		views[item.ID] = item
	}
	for _, c := range []struct {
		id, owned string
		sale      []string
	}{
		{"log_wiper", "leaves a mark", []string{"leaves nothing", "leaves an ordinary entry"}},
		{"decrypter", "", []string{"needs a 3.0 GHz processor and 8 GB of memory"}},
		{"informant", "", []string{"", "says how far it has come"}},
		{"file_copier", "", []string{}},
	} {
		item := views[c.id]
		var sale []string
		for _, v := range item.ForSale {
			sale = append(sale, v.About)
		}
		if item.OwnedAbout != c.owned || strings.Join(sale, "|") != strings.Join(c.sale, "|") {
			t.Errorf("%s: the version owned says %q and those for sale %q, want %q and %q",
				c.id, item.OwnedAbout, sale, c.owned, c.sale)
		}
	}

	out := say(t, env, p, ctx, "shop")
	lines := strings.Split(out, "\n")
	for i, want := range []string{"v2 $2,000: leaves nothing", "v3 $5,000: leaves an ordinary entry"} {
		if !strings.Contains(out, want) {
			t.Errorf("the shop lacks %q:\n%s", want, out)
		}
		// Each version on a line of its own, under the program's.
		for j, line := range lines {
			if strings.Contains(line, want) && (j < i || !strings.Contains(lines[j-i], "log_wiper")) {
				t.Errorf("%q is not on the line %d below log_wiper's:\n%s", want, i, out)
			}
		}
	}
	if !strings.Contains(out, "v1 $3,000: needs a 3.0 GHz processor and 8 GB of memory") {
		t.Errorf("the shop does not say what the Decrypter needs:\n%s", out)
	}
	if strings.Contains(out, "v1 $2,500:") {
		t.Errorf("a version with nothing to say is sold with a colon:\n%s", out)
	}
}

// TestEveryProgramIsDescribedAsTheCatalogueDescribesIt: the shop and the
// list of tools show the catalogue's own sentence for every program, those
// that open a layer included, so the two never describe one differently.
func TestEveryProgramIsDescribedAsTheCatalogueDescribesIt(t *testing.T) {
	env, p, ctx := start(t)
	for _, c := range []struct{ command, want string }{
		{"tools", "A test program."},                    // pass_breaker, which opens the password layer
		{"shop", "A test program."},                     // the same program for sale
		{"shop", "Hides a connection from a monitor."},  // monitor_mask, which opens the monitor layer
		{"shop", "Clears the lines you left in a log."}, // log_wiper, which opens none
	} {
		if out := say(t, env, p, ctx, c.command); !strings.Contains(out, c.want) {
			t.Errorf("%s lacks %q:\n%s", c.command, c.want, out)
		}
	}
}

// TestAProgramIsBoughtWithCleanMoneyOrNotAtAll is the whole of the economy a
// player meets first: what is in the account is what can be spent, and a
// version is owned once.
func TestAProgramIsBoughtWithCleanMoneyOrNotAtAll(t *testing.T) {
	env, p, ctx := start(t)

	// A hundred credits buys nothing: the cheapest thing on the list is
	// five hundred.
	if out := say(t, env, p, ctx, "shop buy log_wiper 2"); !strings.Contains(out, "costs $2,000 and you have $100") {
		t.Errorf("buying beyond the account:\n%s", out)
	}
	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if balance(run) != StartBalance {
		t.Errorf("a refused purchase moved the balance to $%d", balance(run))
	}

	// With money in the account it goes through, once.
	if err := env.Store.Credit(ctx, run.ID, 10000, 0); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "shop buy decrypter"); !strings.Contains(out, "Decrypter v1 installed") ||
		!strings.Contains(out, "$7,100 left") {
		t.Errorf("buying a program:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy decrypter 1"); !strings.Contains(out, "already have") {
		t.Errorf("buying the same version twice:\n%s", out)
	}
	run, err = env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(StartBalance + 10000 - 3000); balance(run) != want {
		t.Errorf("after one purchase the account holds $%d, want $%d", balance(run), want)
	}
	if !hasTool(run, "decrypter") {
		t.Error("the program was paid for and not installed")
	}

	// Without a version it is the next one up from what the run has.
	if out := say(t, env, p, ctx, "shop buy pass_breaker"); !strings.Contains(out, "PassBreaker v2 installed") {
		t.Errorf("buying the next version up:\n%s", out)
	}
	// And what nobody sells is refused clearly.
	if out := say(t, env, p, ctx, "shop buy address_probe"); !strings.Contains(out, "no version 2") {
		t.Errorf("buying past the last version:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy nonsense"); !strings.Contains(out, "nothing called") {
		t.Errorf("buying what nobody wrote:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop sideways"); !strings.Contains(out, "Usage") {
		t.Errorf("an invented subcommand:\n%s", out)
	}
}

// TestMoneyIsWrittenTheWayPeopleReadIt is small but it is on every screen the
// player sees.
func TestMoneyIsWrittenTheWayPeopleReadIt(t *testing.T) {
	for amount, want := range map[int64]string{
		0: "0", 100: "100", 1000: "1,000", 12345: "12,345",
		1234567: "1,234,567", -500: "-500", -12345: "-12,345",
	} {
		if got := money(amount); got != want {
			t.Errorf("money(%d) = %q, want %q", amount, got, want)
		}
	}
}

// TestAPurchaseMovesTheShopAndTheBank: what the panel shows of the shop and
// the bank moves with a purchase that is paid: the version owned, what is
// left for sale, and the money.
func TestAPurchaseMovesTheShopAndTheBank(t *testing.T) {
	env, p, ctx := start(t)
	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Store.Credit(ctx, run.ID, 10000, 0); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "shop buy pass_breaker"); !strings.Contains(out, "installed") {
		t.Fatalf("buying:\n%s", out)
	}
	v, err := env.RunState(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range v.Shop {
		if item.ID == "pass_breaker" && (item.Owned != 2 || len(item.ForSale) != 0) {
			t.Errorf("after buying version 2 the shop says %+v", item)
		}
	}
	want := int64(StartBalance + 10000 - 3000)
	for _, a := range v.Accounts {
		if a.Primary && a.Clean != want {
			t.Errorf("the account holds $%d, want $%d", a.Clean, want)
		}
	}
}

// TestMoneyBelowNothingIsWrittenAsMoney: an amount below nothing is read
// -$330, never $-330, and thousands are marked either way.
func TestMoneyBelowNothingIsWrittenAsMoney(t *testing.T) {
	for amount, want := range map[int64]string{
		0: "$0", 430: "$430", -330: "-$330", 1234567: "$1,234,567", -20000: "-$20,000",
	} {
		if got := dollars(amount); got != want {
			t.Errorf("dollars(%d) = %q, want %q", amount, got, want)
		}
	}
}

// processorWorld is the test world with two processors and one size of
// memory for sale.
func processorWorld(t *testing.T) *world.World {
	t.Helper()
	files := testCatalogue()
	files["hardware.yaml"] = &fstest.MapFile{Data: []byte(`
cpu:
  - { mhz: 3000, price: 4000 }
  - { mhz: 4000, price: 9000 }
ram:
  - { mb: 8192, price: 6000 }
`)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// TestAProcessorIsBoughtOnlyFaster: the shop sells processors faster than the
// gateway's, for money it has, the next one up or the one named; what
// is no faster, or not sold at all, is refused clearly.
func TestAProcessorIsBoughtOnlyFaster(t *testing.T) {
	env, _, accounts := engineEnvIn(t, processorWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}

	out := say(t, env, p, ctx, "shop")
	for _, want := range []string{"HARDWARE", "2.0 GHz", "3.0 GHz $4,000 · 4.0 GHz $9,000", "`shop buy cpu [MHz]`"} {
		if !strings.Contains(out, want) {
			t.Errorf("the shop lacks %q:\n%s", want, out)
		}
	}
	if out := say(t, env, p, ctx, "shop buy cpu"); !strings.Contains(out, "A 3.0 GHz processor costs $4,000 and you have $100.") {
		t.Errorf("buying beyond the account:\n%s", out)
	}
	run := mustRun(t, env, p.AccountID)
	if run.Gateway.CPUMHz != StartGateway.CPUMHz || balance(run) != StartBalance {
		t.Errorf("a refused purchase left %d MHz and $%d", run.Gateway.CPUMHz, balance(run))
	}

	if err := env.Store.Credit(ctx, run.ID, 20000, 0); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "shop buy cpu"); !strings.Contains(out, "A 3.0 GHz processor is in your gateway. $16,100 left.") {
		t.Errorf("buying the next processor up:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy cpu 3000"); !strings.Contains(out, "no slower than 3.0 GHz already") {
		t.Errorf("buying the same processor again:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy cpu 5000"); !strings.Contains(out, "sells no 5000 MHz processor") {
		t.Errorf("buying a processor nobody sells:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy cpu 4000"); !strings.Contains(out, "A 4.0 GHz processor is in your gateway. $7,100 left.") {
		t.Errorf("buying the processor named:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy cpu"); !strings.Contains(out, "the fastest the shop sells") {
		t.Errorf("buying past the fastest:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop"); !strings.Contains(out, "nothing faster to buy") {
		t.Errorf("the shop after the fastest:\n%s", out)
	}
	if out := say(t, env, p, ctx, "status"); !strings.Contains(out, "CPU 4.0 GHz") {
		t.Errorf("status after the purchases:\n%s", out)
	}
	v, err := env.RunState(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Upgrades.CPU) != 0 || v.Gateway.CPUMHz != 4000 {
		t.Errorf("the state sells %+v to a gateway of %d MHz", v.Upgrades.CPU, v.Gateway.CPUMHz)
	}
}

// TestMemoryIsBoughtAndLetsMoreRunAtOnce: memory is sold like a processor,
// and what it buys is room: each program at work holds a share of it.
func TestMemoryIsBoughtAndLetsMoreRunAtOnce(t *testing.T) {
	env, _, accounts := engineEnvIn(t, processorWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}

	if out := say(t, env, p, ctx, "shop"); !strings.Contains(out, "4 GB") || !strings.Contains(out, "8 GB $6,000") {
		t.Errorf("the shop does not sell memory:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy ram"); !strings.Contains(out, "8 GB of memory costs $6,000 and you have $100.") {
		t.Errorf("buying memory beyond the account:\n%s", out)
	}
	if err := env.Store.Credit(ctx, mustRun(t, env, p.AccountID).ID, 10000, 0); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "tools"); !strings.Contains(out, "At most 2 run at once") {
		t.Errorf("before the purchase:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy ram 8192"); !strings.Contains(out, "8 GB of memory is in your gateway. $4,100 left.") {
		t.Errorf("buying memory:\n%s", out)
	}
	if out := say(t, env, p, ctx, "tools"); !strings.Contains(out, "At most 4 run at once") {
		t.Errorf("after the purchase:\n%s", out)
	}
	for line, want := range map[string]string{
		"shop buy ram":       "the most memory the shop sells",
		"shop buy ram 8192":  "no less than 8 GB of memory already",
		"shop buy ram 12000": "sells no 12000 MB of memory",
		"status":             "RAM 8 GB",
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s: want %q in:\n%s", line, want, out)
		}
	}
}

// TestAFasterProcessorSetsThePaceFromTheNextConnection: a connection keeps the
// processor it opened with; the next one runs its programs at the new pace.
func TestAFasterProcessorSetsThePaceFromTheNextConnection(t *testing.T) {
	env, now, accounts := engineEnvIn(t, processorWorld(t), "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	if err := env.Store.Credit(ctx, mustRun(t, env, p.AccountID).ID, 5000, 0); err != nil {
		t.Fatal(err)
	}
	connect := func() {
		t.Helper()
		say(t, env, p, ctx, "connect 10.0.0.1")
		*now = now.Add(Handshake)
		e.step(Tick, env.Now())
	}
	left := func() float64 {
		t.Helper()
		say(t, env, p, ctx, "run pass_breaker")
		view := e.ConnectionView(p.AccountID)
		if view == nil || len(view.Tools) != 1 {
			t.Fatalf("no program at work: %+v", view)
		}
		return view.Tools[0].Left
	}

	connect()
	if out := say(t, env, p, ctx, "shop buy cpu"); !strings.Contains(out, "keeps the old one") {
		t.Errorf("buying while connected:\n%s", out)
	}
	if got, want := left(), ToolTime(LayerPassword, 1, StartGateway.CPUMHz, 1).Seconds(); got != want {
		t.Errorf("on the connection opened before the purchase the program needs %.2f s, want %.2f s", got, want)
	}
	say(t, env, p, ctx, "disconnect")
	connect()
	if got, want := left(), ToolTime(LayerPassword, 1, 3000, 1).Seconds(); math.Abs(got-want) > 0.1 {
		t.Errorf("on the next connection the program needs %.2f s, want %.2f s", got, want)
	}
}

// TestAPurchaseIsPaidForOnceHoweverOftenItIsSent sends the same purchase from
// sixteen requests at once, for a program and for a processor: one is
// delivered and charged, the others find it owned.
func TestAPurchaseIsPaidForOnceHoweverOftenItIsSent(t *testing.T) {
	env, _, accounts := engineEnvIn(t, processorWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	if err := env.Store.Credit(ctx, mustRun(t, env, p.AccountID).ID, 50000, 0); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ line, done string }{
		{"shop buy log_wiper 2", "LogWiper v2 installed"},
		{"shop buy cpu 3000", "is in your gateway"},
		{"shop buy ram 8192", "is in your gateway"},
	} {
		delivered := 0
		for _, out := range together(t, env, p, c.line, 16) {
			if strings.Contains(out, c.done) {
				delivered++
			}
		}
		if delivered != 1 {
			t.Errorf("%q delivered %d times", c.line, delivered)
		}
	}
	if got, want := balance(mustRun(t, env, p.AccountID)), int64(StartBalance+50000-2000-4000-6000); got != want {
		t.Errorf("after the three purchases the account holds $%d, want $%d", got, want)
	}
}

// TestTheShopSellsDisksAndModems: the shop sells disks by the TB and modems
// by the Gbps, typed in those units; it lists them beside what the gateway
// has, puts a bigger one in its place, and sells nothing no bigger.
func TestTheShopSellsDisksAndModems(t *testing.T) {
	files := testCatalogue()
	files["hardware.yaml"] = &fstest.MapFile{Data: []byte(`
disk:
  - { tb: 8, price: 2000 }
  - { tb: 32, price: 6000 }
modem:
  - { gbps: 250, price: 3000 }
  - { gbps: 2500, price: 20000 }
`)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	env, _, accounts := engineEnvIn(t, w, "agent")
	NewEngine(env, &recorder{}, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	ctx := context.Background()
	if err := env.Store.Credit(ctx, mustRun(t, env, p.AccountID).ID, 30000, 0); err != nil {
		t.Fatal(err)
	}
	out := say(t, env, p, ctx, "shop")
	if row := rowOf(out, "disk "); !strings.Contains(row, "2 TB") || !strings.Contains(row, "8 TB $2,000 · 32 TB $6,000") {
		t.Errorf("the shop lists disks as %q", row)
	}
	if row := rowOf(out, "modem "); !strings.Contains(row, "100 Gbps") || !strings.Contains(row, "250 Gbps $3,000 · 2.5 Tbps $20,000") {
		t.Errorf("the shop lists modems as %q", row)
	}
	if out := say(t, env, p, ctx, "shop buy disk 3"); !strings.Contains(out, "The shop sells no 3 TB disk.") {
		t.Errorf("buying a disk the shop does not sell:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy disk 32"); !strings.Contains(out, "A 32 TB disk is in your gateway.") {
		t.Fatalf("buying a disk:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy disk 8"); !strings.Contains(out, "Your disk is no smaller than 8 TB already.") {
		t.Errorf("buying a smaller disk:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy modem 2500"); !strings.Contains(out, "A 2.5 Tbps modem is in your gateway.") {
		t.Fatalf("buying a modem:\n%s", out)
	}
	g := mustRun(t, env, p.AccountID).Gateway
	if g.StorageMB != 32_000_000 || g.ModemMbps != 2_500_000 {
		t.Errorf("the gateway has %d MB and %d Mbps, want 32 TB and 2.5 Tbps", g.StorageMB, g.ModemMbps)
	}
	v, err := env.RunState(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Upgrades.Disk) != 0 || len(v.Upgrades.Modem) != 0 {
		t.Errorf("with the biggest of each the panel is still offered %+v", v.Upgrades)
	}
}

// TestNetworkCardsMakeRoomForRelays: each network card carries one relay of a
// route. Two, a new gateway's, take two relays and no third; the shop sells
// more, and with four a route takes four.
func TestNetworkCardsMakeRoomForRelays(t *testing.T) {
	files := testCatalogue()
	files["hardware.yaml"] = &fstest.MapFile{Data: []byte(`
nic:
  - { cards: 4, price: 8000 }
  - { cards: 8, price: 25000 }
`)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	env, _, accounts := engineEnvIn(t, w, "agent")
	NewEngine(env, &recorder{}, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	ctx := context.Background()
	add := func(ip string) string { return say(t, env, p, ctx, "bounce add "+ip) }
	add("203.0.113.50")
	add("203.0.113.51")
	if out := add("203.0.113.52"); !strings.Contains(out, "Your gateway has 2 network card(s); that is the longest route it can hold.") {
		t.Errorf("a third relay on two cards:\n%s", out)
	}
	if row := rowOf(say(t, env, p, ctx, "shop"), "nic "); !strings.Contains(row, "2 cards") || !strings.Contains(row, "4 cards $8,000 · 8 cards $25,000") {
		t.Errorf("the shop lists network cards as %q", row)
	}
	if err := env.Store.Credit(ctx, mustRun(t, env, p.AccountID).ID, 10000, 0); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "shop buy nic 3"); !strings.Contains(out, "The shop sells no set of 3 network cards.") {
		t.Errorf("buying a set the shop does not sell:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy nic 4"); !strings.Contains(out, "A set of 4 network cards is in your gateway.") {
		t.Fatalf("buying network cards:\n%s", out)
	}
	if out := add("203.0.113.52"); strings.Contains(out, "longest route") {
		t.Errorf("a third relay on four cards:\n%s", out)
	}
	if out := add("172.16.0.1"); strings.Contains(out, "longest route") {
		t.Errorf("a fourth relay on four cards:\n%s", out)
	}
	if out := add("172.16.0.9"); !strings.Contains(out, "Your gateway has 4 network card(s); that is the longest route it can hold.") {
		t.Errorf("a fifth relay on four cards:\n%s", out)
	}
}
