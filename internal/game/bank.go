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
// player's own account, dirty — or, named after the amount, on the account
// of a client whose contract asks for it. An account holds what the
// catalogue says at the start of each day of the game's clock — wages and
// deposits fill it again — less what the run took from it that day.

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

// AccountsView are a bank's accounts as a player with root there sees them.
type AccountsView struct {
	// File is the list they are kept in.
	File string                `json:"file"`
	List []CustomerAccountView `json:"list"`
}

// CustomerAccountView is an account a bank holds for one of its customers.
type CustomerAccountView struct {
	Number string `json:"number"`
	Holder string `json:"holder"`
	// Holds is what it holds today, less what the run has taken.
	Holds int64 `json:"holds"`
	// Contracts are the player's contracts asking for money out of it.
	Contracts []HackView `json:"contracts"`
}

// HackView is a contract the player holds to move money out of an account
// to a client's.
type HackView struct {
	Number int    `json:"number"`
	To     string `json:"to"`
	Client string `json:"client"`
	Amount int64  `json:"amount"`
	// Sent is what has reached the client's account since it was taken on.
	Sent int64 `json:"sent"`
}

// accountsView is a bank's accounts as a player with root on its server sees
// them, with the contracts they hold on each.
func (e *Env) accountsView(ctx context.Context, run *store.Run, s *world.Server) (*AccountsView, error) {
	today, err := e.accountsToday(ctx, run, s)
	if err != nil {
		return nil, err
	}
	missions, err := e.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	v := &AccountsView{File: s.Accounts.File, List: []CustomerAccountView{}}
	for _, a := range s.Accounts.List {
		row := CustomerAccountView{Number: a.Number, Holder: a.Holder, Holds: today[a.Number], Contracts: []HackView{}}
		for i, m := range missions {
			if m.Kind != MissionBankHack || m.State != store.MissionAccepted || m.Target != s.ID || m.Field != a.Number {
				continue
			}
			sent, err := e.sentFor(ctx, run, m)
			if err != nil {
				return nil, err
			}
			row.Contracts = append(row.Contracts, HackView{
				Number: i + 1, To: m.ToAccount, Client: m.Client, Amount: hackAmount(m), Sent: sent,
			})
		}
		v.List = append(v.List, row)
	}
	return v, nil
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
	usage := errorResult("Usage: bank hack <account> <amount> [<client's account>]")
	if len(c.args) != 3 && len(c.args) != 4 {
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
	// Money goes to somebody else's account only for a client whose
	// contract names both accounts.
	var contract store.Mission
	number := 0
	if len(c.args) == 4 {
		missions, err := e.Store.MissionsOfRun(ctx, c.run.ID)
		if err != nil {
			return Result{}, err
		}
		for i, m := range missions {
			if m.Kind == MissionBankHack && m.State == store.MissionAccepted && m.Target == target.ID &&
				m.Field == account.Number && m.ToAccount == c.args[3] {
				contract, number = m, i+1
			}
		}
		if number == 0 {
			return errorResult(fmt.Sprintf("No contract of yours sends money from %s to %s. Leave the account out, and the money comes to yours.",
				account.Number, c.args[3])), nil
		}
	}
	moved, err := e.Store.Transfer(ctx, c.run.ID, store.BankTransfer{
		Server: target.ID, Account: account.Number, Amount: amount, ToAccount: contract.ToAccount,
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
	logged := Line{Text: "  The transfer is in the bank's log, like anything you do here.", Kind: KindDim}
	if number == 0 {
		return Result{Changed: true, Lines: []Line{
			{Text: fmt.Sprintf("%s moved out of %s (%s) to your own account, dirty.", dollars(amount), account.Number, account.Holder), Kind: KindOK},
			logged,
		}}, nil
	}
	sent, err := e.sentFor(ctx, c.run, contract)
	if err != nil {
		return Result{}, err
	}
	progress := fmt.Sprintf("  %s of %s has reached it.", dollars(sent), dollars(hackAmount(contract)))
	if sent >= hackAmount(contract) {
		progress = fmt.Sprintf("  The client has all of it: `mission submit %d`.", number)
	}
	return Result{Changed: true, Lines: []Line{
		{Text: fmt.Sprintf("%s moved out of %s (%s) to %s, the account of %s.",
			dollars(amount), account.Number, account.Holder, contract.ToAccount, contract.Client), Kind: KindOK},
		{Text: progress, Kind: KindDim},
		logged,
	}}, nil
}
