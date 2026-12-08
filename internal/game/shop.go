// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/whiteravens20/darknode/internal/store"
)

// The shop sells the programs of the catalogue, at the prices the catalogue
// names. Money earned through the mission board is clean, and clean money is
// what the shop takes: what a player takes from a bank is not spent here
// until it has been laundered, which is a system of its own.
func (e *Env) shop(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) > 0 {
		return e.shopBuy(ctx, c)
	}

	var rows [][]string
	for _, item := range e.shopViews(c.run) {
		var sale []string
		for _, v := range item.ForSale {
			sale = append(sale, fmt.Sprintf("v%d $%s", v.Version, money(v.Price)))
		}
		yours := "—"
		if item.Owned > 0 {
			yours = fmt.Sprintf("v%d", item.Owned)
		}
		if len(sale) == 0 {
			sale = []string{"nothing left to buy"}
		}
		rows = append(rows, []string{item.ID, yours, strings.Join(sale, " · "), item.Description})
	}
	out := Result{Lines: tableLines([]string{"PROGRAM", "YOURS", "FOR SALE", "WHAT IT DOES"}, KindHead, rows)}
	out.Lines = append(out.Lines,
		Line{Text: fmt.Sprintf("  You have %s clean. `shop buy <program> [version]`.", dollars(balance(c.run))), Kind: KindDim},
		Line{Text: "  Hardware is not sold yet.", Kind: KindDim},
	)
	return out, nil
}

func (e *Env) shopBuy(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) < 2 || strings.ToLower(c.args[0]) != "buy" || len(c.args) > 3 {
		return errorResult("Usage: shop, or shop buy <program> [version]"), nil
	}
	id := strings.ToLower(c.args[1])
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

	switch got, err := e.Store.BuySoftware(ctx, c.run.ID, sw.ID, version, int64(v.Price)); {
	case err != nil:
		return Result{}, err
	case got == store.AlreadyOwned:
		return errorResult(fmt.Sprintf("You already have %s v%d.", sw.Name, version)), nil
	case got == store.TooDear:
		return errorResult(fmt.Sprintf("%s v%d costs $%s and you have %s.",
			sw.Name, version, money(int64(v.Price)), dollars(balance(c.run)))), nil
	}
	return Result{Changed: true, Lines: []Line{
		{Text: fmt.Sprintf("%s v%d installed. $%s left.", sw.Name, version,
			money(balance(c.run)-int64(v.Price))), Kind: KindOK},
	}}, nil
}

// ShopItemView is a program as the shop shows it: what the player has of it,
// and the versions after that, with their prices.
type ShopItemView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Owned is the newest version the player has, 0 for none.
	Owned int `json:"owned"`
	// ForSale are the versions newer than that.
	ForSale []PriceView `json:"for_sale"`
}

// PriceView is one version of a program and what it costs.
type PriceView struct {
	Version int   `json:"version"`
	Price   int64 `json:"price"`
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
			ID: sw.ID, Name: sw.Name, Description: sw.Description, Owned: owned[sw.ID], ForSale: []PriceView{},
		}
		for _, v := range sw.Versions {
			if v.Version > item.Owned {
				item.ForSale = append(item.ForSale, PriceView{Version: v.Version, Price: int64(v.Price)})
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

func (e *Env) bank(_ context.Context, c cmd) (Result, error) {
	var rows [][]string
	for _, a := range e.bankViews(c.run) {
		name := a.Bank
		if a.Primary {
			name += " (yours)"
		}
		rows = append(rows, []string{name, dollars(a.Clean), dollars(a.Dirty)})
	}
	out := Result{Lines: tableLines([]string{"BANK", "CLEAN", "DIRTY"}, KindHead, rows, 1, 2)}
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
	for _, a := range run.Accounts {
		if a.Primary {
			return a.Clean
		}
	}
	return 0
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
