// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"strings"
	"testing"

	"github.com/whiteravens20/darknode/internal/store"
)

// holding sets what the run's own account holds, clean and dirty.
func holding(t *testing.T, env *Env, p Player, clean, dirty int64) {
	t.Helper()
	run := mustRun(t, env, p.AccountID)
	own := ownAccount(run)
	if err := env.Store.Credit(context.Background(), run.ID, clean-own.Clean, dirty-own.Dirty); err != nil {
		t.Fatal(err)
	}
}

// TestTheShopTakesCleanMoneyFirst: a purchase takes the clean money first
// and dirty money only for what the clean cannot pay, and says so; one the
// two together cannot pay is refused. The bank's attention shows in `bank`
// once there is dirty money to spend.
func TestTheShopTakesCleanMoneyFirst(t *testing.T) {
	env, p, ctx := start(t)
	if out := say(t, env, p, ctx, "bank"); strings.Contains(out, "attention") {
		t.Errorf("`bank` without dirty money:\n%s", out)
	}
	holding(t, env, p, 2500, 4000)
	if out := say(t, env, p, ctx, "shop"); !strings.Contains(out, "You have $2,500 clean and $4,000 dirty, spent once the clean runs out.") {
		t.Errorf("the shop:\n%s", out)
	}
	if out := say(t, env, p, ctx, "bank"); !strings.Contains(out,
		"Your bank's attention: 0. Past 3, it fines you 30% of the dirty money you spent. Each $5,000 of dirty money spent, or part of it, adds 1.") {
		t.Errorf("`bank` with dirty money:\n%s", out)
	}
	out := say(t, env, p, ctx, "shop buy log_wiper 2")
	if !strings.Contains(out, "LogWiper v2 installed. $500 clean and $4,000 dirty left.") || strings.Contains(out, "dirty money") {
		t.Errorf("a purchase clean money pays:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy informant 1"); !strings.Contains(out, "Informant v1 installed. $0 clean and $2,000 dirty left.") ||
		!strings.Contains(out, "$2,000 of it was dirty money. Your bank's attention: 1. Past 3, it fines you 30% of the dirty money you spent.") {
		t.Errorf("a purchase clean money pays part of:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy pass_breaker 2"); !strings.Contains(out, "PassBreaker v2 costs $3,000 and you have $0 clean and $2,000 dirty.") {
		t.Errorf("a purchase the two cannot pay:\n%s", out)
	}
	if own := ownAccount(mustRun(t, env, p.AccountID)); own.Clean != 0 || own.Dirty != 2000 || own.Heat != 1 {
		t.Errorf("the account holds %+v", own)
	}
	if out := say(t, env, p, ctx, "bank"); !strings.Contains(out, "Your bank's attention: 1.") {
		t.Errorf("`bank` after spending dirty money:\n%s", out)
	}
	// The attention stays when the dirty money is gone.
	holding(t, env, p, 0, 0)
	if out := say(t, env, p, ctx, "bank"); !strings.Contains(out, "Your bank's attention: 1.") {
		t.Errorf("`bank` with the dirty money gone:\n%s", out)
	}
}

// TestDirtyMoneyPastTheLimitIsFined: the purchase that takes the bank's
// attention past 3 is fined 30% of the dirty money spent, out of the dirty
// money first and then the clean, into debt if need be; the attention starts
// again from nothing.
func TestDirtyMoneyPastTheLimitIsFined(t *testing.T) {
	env, p, ctx := start(t)
	holding(t, env, p, 0, 12000)
	for _, buy := range []string{"shop buy informant 1", "shop buy log_wiper 2", "shop buy decrypter"} {
		if out := say(t, env, p, ctx, buy); !strings.Contains(out, "installed") || strings.Contains(out, "a fine of") {
			t.Fatalf("%s:\n%s", buy, out)
		}
	}
	if out := say(t, env, p, ctx, "shop buy pass_breaker 2"); !strings.Contains(out,
		"$3,000 of it was dirty money, and your bank's attention went past 3: a fine of $3,150, out of your dirty money first. Its attention starts again from nothing.") {
		t.Errorf("the purchase past the limit:\n%s", out)
	}
	if own := ownAccount(mustRun(t, env, p.AccountID)); own.Clean != -1650 || own.Dirty != 0 || own.Heat != 0 {
		t.Errorf("after the fine the account holds %+v", own)
	}

	// However much was spent, the fine is no more than an investigation's.
	holding(t, env, p, 0, 100000)
	_, paid, err := env.Store.BuySoftware(ctx, mustRun(t, env, p.AccountID).ID, "informant", 2, store.Price{List: 70000}, watch)
	if err != nil || paid.Fine != FineCap {
		t.Errorf("$70,000 spent dirty at once is fined $%d (%v), want $%d", paid.Fine, err, int64(FineCap))
	}
}

// TestAPartIsPaidWithDirtyMoney: a part for the gateway is paid like a
// program, and dirty money still pays while the run owes.
func TestAPartIsPaidWithDirtyMoney(t *testing.T) {
	env, _, accounts := engineEnvIn(t, processorWorld(t), "agent")
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	holding(t, env, p, -1650, 1000)
	if out := say(t, env, p, ctx, "shop buy cpu 3000"); !strings.Contains(out, "A 3.0 GHz processor costs $4,000 and you have -$1,650 clean and $1,000 dirty.") {
		t.Errorf("a processor the dirty money cannot pay:\n%s", out)
	}
	holding(t, env, p, -1650, 9000)
	if out := say(t, env, p, ctx, "shop buy cpu 3000"); !strings.Contains(out, "A 3.0 GHz processor is in your gateway. -$1,650 clean and $5,000 dirty left.") ||
		!strings.Contains(out, "$4,000 of it was dirty money. Your bank's attention: 1.") {
		t.Errorf("a processor paid with dirty money while owing:\n%s", out)
	}
}
