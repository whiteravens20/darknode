// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"strconv"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Laundering. Dirty money spent in the shop draws the attention of the
// player's own bank; laundered first, it comes back clean, less a fee and
// after a while of play, through accounts nobody connects to the player. A
// bank already looking into the run sees the transfers go, and they add to
// what it has on the run.
const (
	// LaunderFeePercent is what laundering keeps of every dollar, rounded
	// up to the dollar.
	LaunderFeePercent = 20
	// LaunderTime is how long the money takes to come back, in seconds of
	// play: six game hours.
	LaunderTime = 6 * GameHour
	// LaunderWeight is what a laundering adds to the weight of a bank's walk
	// on the run while it is in progress.
	LaunderWeight = 2
)

// launderFee is what laundering an amount costs.
func launderFee(amount int64) int64 {
	return (amount*LaunderFeePercent + 99) / 100
}

// launder starts laundering an amount of the run's dirty money, or without
// one lists what is being laundered.
func (e *Env) launder(ctx context.Context, c cmd) (Result, error) {
	if len(c.args) == 0 {
		list, err := e.Store.Launderings(ctx, c.run.ID)
		if err != nil {
			return Result{}, err
		}
		if len(list) == 0 {
			return Result{Lines: []Line{{Text: fmt.Sprintf("Nothing is being laundered. `launder <amount>` turns dirty money clean, less %d%%, in %s of play.",
				LaunderFeePercent, FormatGameDuration(LaunderTime)), Kind: KindDim}}}, nil
		}
		return Result{Lines: launderingLines(launderingViews(c.run, list))}, nil
	}
	amount, err := strconv.ParseInt(c.args[0], 10, 64)
	if len(c.args) != 1 || err != nil || amount < 1 {
		return errorResult("Usage: launder, or launder <amount>"), nil
	}
	l := store.Laundering{
		RunID: c.run.ID, Amount: amount, Fee: launderFee(amount),
		Due: c.run.ExposureSeconds + LaunderTime, StartedAt: e.Now(),
	}
	id, started, err := e.Store.StartLaundering(ctx, l)
	if err != nil {
		return Result{}, err
	}
	if !started {
		return errorResult(fmt.Sprintf("You have %s dirty.", dollars(ownAccount(c.run).Dirty))), nil
	}
	lines := []Line{{
		Text: fmt.Sprintf("%s goes out in %d transfers through accounts nobody connects to you. %s comes back clean in %s of play.",
			dollars(amount), 3+id%3, dollars(amount-l.Fee), FormatGameDuration(LaunderTime)),
		Kind: KindOK,
	}}
	if seen, err := e.noticeLaunderings(ctx, c.run.ID); err != nil {
		return Result{}, err
	} else if seen {
		lines = append(lines, Line{
			Text: "  A bank is looking into you right now, and it sees the transfers go: they add to what it has on you.",
			Kind: KindError,
		})
	}
	return Result{Changed: true, Lines: lines}, nil
}

// launderingViews are the run's launderings in progress.
func launderingViews(run *store.Run, list []store.Laundering) []LaunderingView {
	out := []LaunderingView{}
	for _, l := range list {
		out = append(out, LaunderingView{
			Amount: l.Amount, Back: l.Amount - l.Fee, Left: FormatGameDuration(max(l.Due-run.ExposureSeconds, 0)),
		})
	}
	return out
}

// launderingLines are launderings in progress, as `bank` and `launder` show
// them.
func launderingLines(views []LaunderingView) []Line {
	var lines []Line
	for _, l := range views {
		lines = append(lines, Line{
			Text: fmt.Sprintf("  Laundering %s: %s comes back clean in %s of play.", dollars(l.Amount), dollars(l.Back), l.Left),
			Kind: KindDim,
		})
	}
	return lines
}

// moneyView is what `bank` says of dirty money beside the accounts.
func (e *Env) moneyView(ctx context.Context, run *store.Run) (MoneyView, error) {
	list, err := e.Store.Launderings(ctx, run.ID)
	if err != nil {
		return MoneyView{}, err
	}
	return MoneyView{
		Attention: bankAttention(run), Laundering: launderingViews(run, list),
		Fee: LaunderFeePercent, Time: FormatGameDuration(LaunderTime),
	}, nil
}

// byBank reports whether a walk is a bank's: it started from a bank's
// server.
func (e *Env) byBank(in store.Investigation) bool {
	s, ok := e.World.ServerByID(in.Target)
	return ok && s.Type() == world.TypeBank
}

// noticeLaunderings lets a bank walking after the run see the launderings in
// progress that no bank has seen yet. It reports whether it saw any.
func (e *Env) noticeLaunderings(ctx context.Context, runID int64) (bool, error) {
	walks, err := e.Store.InvestigationsOfRun(ctx, runID)
	if err != nil {
		return false, err
	}
	for _, in := range walks {
		if in.State == store.InvestigationRunning && e.byBank(in) {
			n, err := e.Store.NoticeLaunderings(ctx, runID, in.ID, LaunderWeight)
			return n > 0, err
		}
	}
	return false, nil
}

// advanceLaunderings pays back the laundered money that is due. It runs with
// the online time the loop has just written down.
func (e *Engine) advanceLaunderings(ctx context.Context) {
	due, err := e.env.Store.DueLaunderings(ctx)
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("read the launderings that are due", "err", err)
		}
		return
	}
	for _, l := range due {
		paid, err := e.env.Store.PayLaundering(ctx, l.ID, e.env.Now())
		if err != nil {
			e.log.Error("pay back a laundering", "laundering", l.ID, "err", err)
			continue
		}
		if !paid {
			continue
		}
		e.out.Publish(l.AccountID, DeltaAlert, AlertDelta{
			Text: fmt.Sprintf("The %s you laundered is back: %s, clean.", dollars(l.Amount), dollars(l.Amount-l.Fee)),
			Kind: KindOK,
		})
		e.publishRun(ctx, l.AccountID)
	}
}
