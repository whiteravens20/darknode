// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"fmt"

	"github.com/whiteravens20/darknode/internal/store"
)

// Dirty money in the shop. Every payment from the run's own account takes
// clean money first and dirty money once the clean runs out; the bank pays
// attention to the dirty money spent, and past a limit it fines the run a
// share of it. Laundering is the way round that.
const (
	// HeatUnit is the dirty money that adds a point to the bank's
	// attention: a payment adds one for each unit in it and for any part of
	// one.
	HeatUnit = 5000
	// HeatLimit is the most attention the bank lets pass.
	HeatLimit = 3
	// HeatFinePercent is the share of the dirty money spent since the
	// attention last started from nothing that the bank fines, at most
	// FineCap, once the attention goes past its limit. The fine takes dirty
	// money first, then clean, and the attention starts again.
	HeatFinePercent = 30
)

// watch is the bank's watch, as every payment takes it.
var watch = store.Watch{Unit: HeatUnit, Limit: HeatLimit, Percent: HeatFinePercent, Cap: FineCap}

// ownAccount is the run's primary account.
func ownAccount(run *store.Run) store.BankAccount {
	for _, a := range run.Accounts {
		if a.Primary {
			return a
		}
	}
	return store.BankAccount{}
}

// holdings says what an account holds: its clean money, and its dirty money
// when it holds any.
func holdings(clean, dirty int64) string {
	if dirty == 0 {
		return dollars(clean)
	}
	return dollars(clean) + " clean and " + dollars(dirty) + " dirty"
}

// attention is the bank's attention as the player is told it.
func attention(heat int) string {
	return fmt.Sprintf("Your bank's attention: %d. Past %d, it fines you %d%% of the dirty money you spent.",
		heat, HeatLimit, HeatFinePercent)
}

// bankAttention is what `bank` says of the bank's attention, or nothing
// while there is neither dirty money nor attention.
func bankAttention(run *store.Run) string {
	own := ownAccount(run)
	if own.Dirty == 0 && own.Heat == 0 {
		return ""
	}
	return fmt.Sprintf("%s Each $%s of dirty money spent, or part of it, adds 1.", attention(own.Heat), money(HeatUnit))
}

// paidLines say what a payment took beyond clean money: the dirty money in
// it, and what the bank made of that.
func paidLines(p store.Paid) []Line {
	switch {
	case p.Fine > 0:
		return []Line{{Text: fmt.Sprintf("  %s of it was dirty money, and your bank's attention went past %d: a fine of %s, out of your dirty money first. Its attention starts again from nothing.",
			dollars(p.Dirty), HeatLimit, dollars(p.Fine)), Kind: KindError}}
	case p.Dirty > 0:
		return []Line{{Text: fmt.Sprintf("  %s of it was dirty money. %s", dollars(p.Dirty), attention(p.Heat)), Kind: KindDim}}
	}
	return nil
}
