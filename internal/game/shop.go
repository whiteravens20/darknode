// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// The shop sells the programs and the processors of the catalogue, at the
// prices the catalogue names. Money earned through the mission board is clean,
// and clean money is what the shop takes first; what a player takes from a
// bank is dirty, spent once the clean runs out, and their own bank notices it
// (heat.go).
func (e *Env) shop(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) > 0 {
		return e.shopBuy(ctx, c)
	}

	// Each version for sale has a line of its own, with what sets it apart:
	// the reason to buy it.
	var rows [][]string
	why := map[string]bool{}
	var reasons []string
	note := func(p priced) {
		for _, w := range p.Why {
			if !why[w] {
				why[w] = true
				reasons = append(reasons, w)
			}
		}
	}
	for _, item := range e.shopViews(c.run) {
		var sale []string
		for _, v := range item.ForSale {
			p := priceOf(c.run, int64(e.listPrice(item.ID, v.Version)), researchPrograms[item.ID], v.Version == item.Owned+1)
			note(p)
			text := fmt.Sprintf("v%d %s", v.Version, p.short())
			if v.About != "" {
				text += ": " + v.About
			}
			sale = append(sale, text)
		}
		yours := "—"
		if item.Owned > 0 {
			yours = fmt.Sprintf("v%d", item.Owned)
		}
		if len(sale) == 0 {
			sale = []string{"nothing left to buy"}
		}
		rows = append(rows, []string{item.ID, yours, sale[0], item.Description})
		for _, more := range sale[1:] {
			rows = append(rows, []string{"", "", more, ""})
		}
	}
	out := Result{Lines: tableLines([]string{"PROGRAM", "YOURS", "FOR SALE", "WHAT IT DOES"}, KindHead, rows)}
	var hardware [][]string
	for _, h := range hardwareSold {
		if len(h.parts(e.World)) == 0 {
			continue
		}
		var sale []string
		for _, part := range h.parts(e.World) {
			if part.Size <= h.has(c.run.Gateway) {
				continue
			}
			p := priceOf(c.run, int64(part.Price), false, false)
			note(p)
			sale = append(sale, fmt.Sprintf("%s %s", h.size(part.Size), p.short()))
		}
		if len(sale) == 0 {
			sale = []string{h.nothing}
		}
		hardware = append(hardware, []string{h.word, h.size(h.has(c.run.Gateway)), strings.Join(sale, " · ")})
	}
	if len(hardware) > 0 {
		out.Lines = append(out.Lines, Line{Text: ""})
		out.Lines = append(out.Lines, tableLines([]string{"HARDWARE", "YOURS", "FOR SALE"}, KindHead, hardware)...)
	}
	for _, w := range reasons {
		out.Lines = append(out.Lines, Line{Text: "  " + strings.ToUpper(w[:1]) + w[1:] + ".", Kind: KindDim})
	}
	own := ownAccount(c.run)
	have := dollars(own.Clean) + " clean"
	if own.Dirty > 0 {
		have += " and " + dollars(own.Dirty) + " dirty, spent once the clean runs out"
	}
	out.Lines = append(out.Lines, Line{
		Text: fmt.Sprintf("  You have %s. `shop buy <program> [version]`, `shop buy cpu [MHz]`, `shop buy ram [MB]`, `shop buy disk [TB]`, `shop buy modem [Gbps]`, `shop buy nic [cards]`.", have),
		Kind: KindDim,
	})
	return out, nil
}

// ghz writes a processor's speed the way `status` does.
func ghz(mhz int) string {
	return fmt.Sprintf("%.1f GHz", float64(mhz)/1000)
}

// gb writes an amount of memory the way `status` does.
func gb(mb int) string {
	return fmt.Sprintf("%d GB", mb/1024)
}

// hardwareKind is a part of the gateway the shop sells, and how the shop
// speaks of it.
type hardwareKind struct {
	// word is what is typed after `shop buy`, and unit what follows it: in
	// how many of the units the part is kept in, scale, with none meaning one.
	word, unit string
	scale      int
	parts      func(*world.World) []world.Part
	has        func(store.Gateway) int
	size       func(int) string
	// thing names a model of it in a sentence, from its start.
	thing func(int) string
	// nothing, best, already and unknown are the shop's answers.
	nothing, best, already, unknown string
	buy                             func(*store.Store, context.Context, int64, int, store.Price, store.Watch) (store.Purchase, store.Paid, error)
	// keptByConnection says a connection keeps the part it opened with.
	keptByConnection bool
}

// hardwareSold are the parts the shop sells, in the order it lists them.
var hardwareSold = []hardwareKind{
	{
		word: "cpu", unit: "MHz",
		parts:   func(w *world.World) []world.Part { return w.CPUs },
		has:     func(g store.Gateway) int { return g.CPUMHz },
		size:    ghz,
		thing:   func(mhz int) string { return "A " + ghz(mhz) + " processor" },
		nothing: "nothing faster to buy", best: "Your processor is the fastest the shop sells.",
		already: "Your processor is no slower than %s already.", unknown: "The shop sells no %d MHz processor.",
		buy:              (*store.Store).BuyCPU,
		keptByConnection: true,
	},
	{
		word: "ram", unit: "MB",
		parts:   func(w *world.World) []world.Part { return w.RAM },
		has:     func(g store.Gateway) int { return g.RAMMB },
		size:    gb,
		thing:   func(mb int) string { return gb(mb) + " of memory" },
		nothing: "nothing more to buy", best: "Your gateway has the most memory the shop sells.",
		already: "Your gateway has no less than %s of memory already.", unknown: "The shop sells no %d MB of memory.",
		buy: (*store.Store).BuyRAM,
	},
	{
		word: "disk", unit: "TB", scale: world.MBPerTB,
		parts:   func(w *world.World) []world.Part { return w.Disks },
		has:     func(g store.Gateway) int { return g.StorageMB },
		size:    formatSize,
		thing:   func(mb int) string { return "A " + formatSize(mb) + " disk" },
		nothing: "nothing bigger to buy", best: "Your disk is the biggest the shop sells.",
		already: "Your disk is no smaller than %s already.", unknown: "The shop sells no %d TB disk.",
		buy: (*store.Store).BuyDisk,
	},
	{
		word: "modem", unit: "Gbps", scale: world.MbpsPerGbps,
		parts:   func(w *world.World) []world.Part { return w.Modems },
		has:     func(g store.Gateway) int { return g.ModemMbps },
		size:    formatSpeed,
		thing:   func(mbps int) string { return "A " + formatSpeed(mbps) + " modem" },
		nothing: "nothing faster to buy", best: "Your modem is the fastest the shop sells.",
		already: "Your modem is no slower than %s already.", unknown: "The shop sells no %d Gbps modem.",
		buy: (*store.Store).BuyModem,
	},
	{
		word: "nic", unit: "cards",
		parts:   func(w *world.World) []world.Part { return w.NICs },
		has:     func(g store.Gateway) int { return g.NICCount },
		size:    func(n int) string { return fmt.Sprintf("%d cards", n) },
		thing:   func(n int) string { return fmt.Sprintf("A set of %d network cards", n) },
		nothing: "nothing more to buy", best: "Your gateway has the most network cards the shop sells.",
		already: "Your gateway has no fewer than %s already.", unknown: "The shop sells no set of %d network cards.",
		buy: (*store.Store).BuyNIC,
	},
}

// offers are the models of a part bigger than the gateway's own, smallest
// first, at what they cost the run.
func (h hardwareKind) offers(w *world.World, run *store.Run) []PartView {
	out := []PartView{}
	for _, p := range h.parts(w) {
		if p.Size > h.has(run.Gateway) {
			price := priceOf(run, int64(p.Price), false, false)
			out = append(out, PartView{Size: p.Size, Price: price.List, Clean: price.Clean})
		}
	}
	return out
}

func (e *Env) shopBuy(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) < 2 || strings.ToLower(c.args[0]) != "buy" || len(c.args) > 3 {
		return errorResult("Usage: shop, shop buy <program> [version], or shop buy cpu [MHz], ram [MB], disk [TB], modem [Gbps], nic [cards]"), nil
	}
	id := strings.ToLower(c.args[1])
	for _, h := range hardwareSold {
		if id == h.word && len(h.parts(e.World)) > 0 {
			return e.buyHardware(ctx, c, h)
		}
	}
	sw, ok := e.World.SoftwareByID(id)
	if !ok {
		return errorResult(fmt.Sprintf("The shop has nothing called %q. `shop` lists what it sells.", c.args[1])), nil
	}
	owned := 0
	for _, i := range c.run.Software {
		if i.Software == sw.ID {
			owned = max(owned, i.Version)
		}
	}

	// Without a version, the next one up from what the player has.
	version := owned + 1
	if len(c.args) == 3 {
		n, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(c.args[2]), "v"))
		if err != nil {
			return errorResult("Usage: shop buy <program> [version]"), nil
		}
		version = n
	}
	v, ok := sw.Version(version)
	if !ok {
		return errorResult(fmt.Sprintf("%s has no version %d.", sw.Name, version)), nil
	}
	for _, i := range c.run.Software {
		if i.Software == sw.ID && i.Version == version {
			return errorResult(fmt.Sprintf("You already have %s v%d.", sw.Name, version)), nil
		}
	}
	// A program takes room on the disk like anything else there.
	free, err := e.diskFree(ctx, c.p.AccountID, c.run)
	if err != nil {
		return Result{}, err
	}
	if v.SizeMB > free {
		return noRoom(fmt.Sprintf("%s v%d", sw.Name, version), v.SizeMB, free), nil
	}

	price := priceOf(c.run, int64(v.Price), researchPrograms[sw.ID], version == owned+1)
	got, paid, err := e.Store.BuySoftware(ctx, c.run.ID, sw.ID, version, price.Price, watch)
	switch {
	case err != nil:
		return Result{}, err
	case got == store.AlreadyOwned:
		return errorResult(fmt.Sprintf("You already have %s v%d.", sw.Name, version)), nil
	case got == store.TooDear:
		own := ownAccount(c.run)
		return errorResult(fmt.Sprintf("%s v%d costs %s and you have %s.",
			sw.Name, version, price.text(), holdings(own.Clean, own.Dirty))), nil
	}
	installed := fmt.Sprintf("%s v%d installed.", sw.Name, version)
	if paid.Gift {
		installed = fmt.Sprintf("%s v%d installed, free: the universities give an ally one research program, once.", sw.Name, version)
	}
	return Result{Changed: true, Lines: append(append([]Line{
		{Text: fmt.Sprintf("%s %s left.", installed, holdings(paid.LeftClean, paid.LeftDirty)), Kind: KindOK},
	}, paidLines(paid)...), priceLines(price, paid)...)}, nil
}

// priceLines say what the factions did to a price paid, when they did
// something to the part that was paid: a discount on the clean money, a
// surcharge on the whole.
func priceLines(price priced, paid store.Paid) []Line {
	if paid.Gift {
		return nil
	}
	var out []Line
	for _, w := range price.Why {
		if strings.Contains(w, "paid clean") && paid.Clean == 0 {
			continue // nothing was paid clean, so nothing was taken off
		}
		out = append(out, Line{Text: "  " + strings.ToUpper(w[:1]) + w[1:] + ".", Kind: KindDim})
	}
	return out
}

// listPrice is the catalogue's price of a version of a program, 0 for one it
// does not have.
func (e *Env) listPrice(id string, version int) int {
	if sw, ok := e.World.SoftwareByID(id); ok {
		if v, ok := sw.Version(version); ok {
			return v.Price
		}
	}
	return 0
}

// buyHardware puts a bigger part in the gateway: the model asked for, or
// without one the next up from what the gateway has. A connection that is up
// keeps the processor it opened with; the new one sets the pace from the next.
func (e *Env) buyHardware(ctx context.Context, c cmd, h hardwareKind) (Result, error) {
	parts := h.parts(e.World)
	var want *world.Part
	if len(c.args) == 3 {
		size, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(c.args[2]), strings.ToLower(h.unit)))
		if err != nil {
			return errorResult(fmt.Sprintf("Usage: shop buy %s [%s]", h.word, h.unit)), nil
		}
		for i := range parts {
			if parts[i].Size == size*max(h.scale, 1) {
				want = &parts[i]
			}
		}
		if want == nil {
			return errorResult(fmt.Sprintf(h.unknown+" `shop` lists the ones it does.", size)), nil
		}
	} else {
		for i := range parts {
			if parts[i].Size > h.has(c.run.Gateway) {
				want = &parts[i]
				break
			}
		}
		if want == nil {
			return errorResult(h.best), nil
		}
	}

	price := priceOf(c.run, int64(want.Price), false, false)
	got, paid, err := h.buy(e.Store, ctx, c.run.ID, want.Size, price.Price, watch)
	switch {
	case err != nil:
		return Result{}, err
	case got == store.AlreadyOwned:
		return errorResult(fmt.Sprintf(h.already, h.size(want.Size))), nil
	case got == store.TooDear:
		own := ownAccount(c.run)
		return errorResult(fmt.Sprintf("%s costs %s and you have %s.",
			h.thing(want.Size), price.text(), holdings(own.Clean, own.Dirty))), nil
	}
	lines := append(append([]Line{{
		Text: fmt.Sprintf("%s is in your gateway. %s left.", h.thing(want.Size), holdings(paid.LeftClean, paid.LeftDirty)),
		Kind: KindOK,
	}}, paidLines(paid)...), priceLines(price, paid)...)
	if live, err := e.live(); err == nil && h.keptByConnection && live.Connection(c.p.AccountID) != nil {
		lines = append(lines, Line{
			Text: "  The connection you are on keeps the old one; the next sets its pace with this.",
			Kind: KindDim,
		})
	}
	return Result{Changed: true, Lines: lines}, nil
}

// PartView is a model of a part the shop sells, bigger than the gateway's
// own, at what it costs the run: Price, or Clean paid in clean money alone
// when the factions take something off that.
type PartView struct {
	Size  int   `json:"size"`
	Price int64 `json:"price"`
	Clean int64 `json:"clean,omitempty"`
}

// UpgradesView are the parts the shop sells that are bigger than the
// gateway's own, smallest first: processors by MHz, memory and disks by MB,
// modems by Mbps, network cards by how many.
type UpgradesView struct {
	CPU   []PartView `json:"cpu"`
	RAM   []PartView `json:"ram"`
	Disk  []PartView `json:"disk"`
	Modem []PartView `json:"modem"`
	NIC   []PartView `json:"nic"`
}

// upgradeViews are the parts the shop sells this run. `shop` writes its lines
// from the same offers.
func (e *Env) upgradeViews(run *store.Run) UpgradesView {
	return UpgradesView{
		CPU: hardwareSold[0].offers(e.World, run), RAM: hardwareSold[1].offers(e.World, run),
		Disk: hardwareSold[2].offers(e.World, run), Modem: hardwareSold[3].offers(e.World, run),
		NIC: hardwareSold[4].offers(e.World, run),
	}
}

// ShopItemView is a program as the shop shows it: what the player has of it,
// and the versions after that, with their prices.
type ShopItemView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Owned is the newest version the player has, 0 for none.
	Owned int `json:"owned"`
	// OwnedAbout is what sets the version owned apart, as versionAbout says
	// it.
	OwnedAbout string `json:"owned_about"`
	// ForSale are the versions newer than that.
	ForSale []PriceView `json:"for_sale"`
}

// PriceView is one version of a program, what it costs the run and what
// sets it apart: Price, or Clean paid in clean money alone when the factions
// take something off that, or nothing at all when Free — the universities'
// gift to an ally.
type PriceView struct {
	Version int    `json:"version"`
	Price   int64  `json:"price"`
	Clean   int64  `json:"clean,omitempty"`
	Free    bool   `json:"free,omitempty"`
	About   string `json:"about"`
}

// versionAbout is what sets a version of a program apart, as the shop says
// it: what it gives, how far it reaches where the versions differ in that,
// and what it needs of the gateway. It is empty for a program with nothing
// to tell its versions apart.
func versionAbout(sw *world.Software, v world.SoftwareVersion) string {
	var about []string
	if v.Gives != "" {
		about = append(about, v.Gives)
	}
	if sw.Capped() {
		about = append(about, reachPhrase(v.Reach))
	}
	var needs []string
	if v.CPUMHz > 0 {
		needs = append(needs, "a "+ghz(v.CPUMHz)+" processor")
	}
	if v.RAMMB > 0 {
		needs = append(needs, gb(v.RAMMB)+" of memory")
	}
	if len(needs) > 0 {
		about = append(about, "needs "+strings.Join(needs, " and "))
	}
	return strings.Join(about, " · ")
}

// shopViews are the catalogue's programs as the shop sells them to this run.
// `shop` writes its table from the same views.
func (e *Env) shopViews(run *store.Run) []ShopItemView {
	owned := map[string]int{}
	for _, i := range run.Software {
		owned[i.Software] = max(owned[i.Software], i.Version)
	}
	out := make([]ShopItemView, 0, len(e.World.Software))
	for _, sw := range e.World.Software {
		item := ShopItemView{
			ID: sw.ID, Name: sw.Name, Description: sw.Description, Owned: owned[sw.ID],
			ForSale: []PriceView{},
		}
		for _, v := range sw.Versions {
			if v.Version == item.Owned {
				item.OwnedAbout = versionAbout(sw, v)
			}
			if v.Version > item.Owned {
				price := priceOf(run, int64(v.Price), researchPrograms[sw.ID], v.Version == item.Owned+1)
				item.ForSale = append(item.ForSale, PriceView{
					Version: v.Version, Price: price.List, Clean: price.Clean, Free: price.Gift, About: versionAbout(sw, v),
				})
			}
		}
		out = append(out, item)
	}
	return out
}

// BankAccountView is one of the run's accounts.
type BankAccountView struct {
	Bank    string `json:"bank"`
	Clean   int64  `json:"clean"`
	Dirty   int64  `json:"dirty"`
	Primary bool   `json:"primary"`
}

// bankViews are the run's accounts. `bank` writes its table from the same views.
func (e *Env) bankViews(run *store.Run) []BankAccountView {
	out := make([]BankAccountView, 0, len(run.Accounts))
	for _, a := range run.Accounts {
		name := a.Server
		if s, ok := e.World.ServerByID(a.Server); ok {
			name = s.Name
		}
		out = append(out, BankAccountView{Bank: name, Clean: a.Clean, Dirty: a.Dirty, Primary: a.Primary})
	}
	return out
}

func (e *Env) bank(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) > 0 {
		if strings.ToLower(c.args[0]) != "hack" {
			return errorResult("Usage: bank, or bank hack <account> <amount> [<client's account>]"), nil
		}
		return e.bankHack(ctx, c)
	}
	var rows [][]string
	for _, a := range e.bankViews(c.run) {
		name := a.Bank
		if a.Primary {
			name += " (yours)"
		}
		rows = append(rows, []string{name, dollars(a.Clean), dollars(a.Dirty)})
	}
	out := Result{Lines: tableLines([]string{"BANK", "CLEAN", "DIRTY"}, KindHead, rows, 1, 2)}
	m, err := e.moneyView(ctx, c.run)
	if err != nil {
		return Result{}, err
	}
	if m.Attention != "" {
		out.Lines = append(out.Lines, Line{Text: "  " + m.Attention, Kind: KindDim})
	}
	out.Lines = append(out.Lines, launderingLines(m.Laundering)...)
	if balance(c.run) < 0 {
		out.Lines = append(out.Lines, Line{
			Text: "  You owe money. Interest runs while you play.",
			Kind: KindError,
		})
	}
	return out, nil
}

// balance is the clean money in the run's primary account.
func balance(run *store.Run) int64 {
	return ownAccount(run).Clean
}

// money writes an amount the way the terminal shows it, in thousands.
// dollars writes an amount of money with its sign before the dollar: -$330,
// as an amount that can fall below nothing is read.
func dollars(amount int64) string {
	if amount < 0 {
		return "-$" + money(-amount)
	}
	return "$" + money(amount)
}

func money(amount int64) string {
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	text := strconv.FormatInt(amount, 10)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return sign + text
}
