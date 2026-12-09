// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"strconv"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Bank hacks. A bank's server holds accounts for people, listed in a file of
// its own; with root there a player reads the list and takes money out of
// an account with `bank hack <account> <amount>`. The money lands on the
// player's own account, dirty. An account holds what the catalogue says at
// the start of each day of the game's clock — wages and deposits fill it
// again — less what the run took from it that day.

// accountsToday are what the accounts of a bank's server hold now in the
// run: the catalogue's balances less what the run took today.
func (e *Env) accountsToday(ctx context.Context, run *store.Run, s *world.Server) (map[string]int64, error) {
	taken, err := e.Store.TakenOn(ctx, run.ID, s.ID, gameDay(e.Clock.Now(e.Now())))
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, a := range s.Accounts.List {
		out[a.Number] = a.Balance - taken[a.Number]
	}
	return out, nil
}

// accountLines are a bank's accounts as its list shows them, after the
// file's own text.
func (e *Env) accountLines(ctx context.Context, run *store.Run, s *world.Server) ([]Line, error) {
	today, err := e.accountsToday(ctx, run, s)
	if err != nil {
		return nil, err
	}
	var rows [][]string
	for _, a := range s.Accounts.List {
		rows = append(rows, []string{a.Number, a.Holder, dollars(today[a.Number])})
	}
	lines := []Line{{Text: ""}}
	lines = append(lines, tableLines([]string{"ACCOUNT", "HOLDER", "HOLDS"}, KindHead, rows, 2)...)
	return append(lines, Line{
		Text: "  `bank hack <account> <amount>` takes money out of one. It fills again every day.", Kind: KindDim,
	}), nil
}

// bankHack takes money out of an account the bank the player is on holds.
func (e *Env) bankHack(ctx context.Context, c cmd) (Result, error) {
	usage := errorResult("Usage: bank hack <account> <amount>")
	if len(c.args) != 3 {
		return usage, nil
	}
	amount, err := strconv.ParseInt(c.args[2], 10, 64)
	if err != nil || amount < 1 {
		return usage, nil
	}
	live, err := e.live()
	if err != nil {
		return Result{}, err
	}
	conn := live.Connection(c.p.AccountID)
	if conn == nil {
		return errorResult("You are not connected to anything. Type `connect <ip>`."), nil
	}
	target := conn.Target
	if target.Accounts == nil {
		return errorResult(fmt.Sprintf("%s holds no accounts.", target.Name)), nil
	}
	if !conn.Root {
		return errorResult("Not without root here. The accounts are not yours to touch yet."), nil
	}
	account, ok := target.Accounts.Account(c.args[1])
	if !ok {
		return errorResult(fmt.Sprintf("%s holds no account %s. `cat %s` lists them.", target.Name, c.args[1], target.Accounts.File)), nil
	}
	moved, err := e.Store.Transfer(ctx, c.run.ID, store.BankTransfer{
		Server: target.ID, Account: account.Number, Amount: amount,
		Day: gameDay(e.Clock.Now(e.Now())), MadeAt: e.Now(),
	}, account.Balance)
	if err != nil {
		return Result{}, err
	}
	if !moved {
		today, err := e.accountsToday(ctx, c.run, target)
		if err != nil {
			return Result{}, err
		}
		return errorResult(fmt.Sprintf("Account %s holds %s today.", account.Number, dollars(today[account.Number]))), nil
	}
	// Money out of somebody's account is the loudest thing a log can hold,
	// and it is what starts a trace.
	if err := e.logAct(ctx, c.run.ID, conn, ActionTransfer, true); err != nil {
		return Result{}, err
	}
	live.ArmTrace(c.p.AccountID, c.run)
	return Result{Changed: true, Lines: []Line{
		{Text: fmt.Sprintf("%s moved out of %s (%s) to your own account, dirty.", dollars(amount), account.Number, account.Holder), Kind: KindOK},
		{Text: "  The transfer is in the bank's log, like anything you do here.", Kind: KindDim},
	}}, nil
}
