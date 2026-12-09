// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// bankWorld is the test world with Savings Bank, whose server keeps two
// accounts listed in /data/accounts.db: Edwin Marr's with $8,400 at the start
// of each day, and Ines Ruiz's with $1,200.
func bankWorld(t *testing.T) *world.World {
	t.Helper()
	files := testCatalogue()
	files["orgs/savings.yaml"] = &fstest.MapFile{Data: []byte(`
id: savings
name: Savings Bank
type: BANK
location: { x: 85, y: 60 }
servers:
  - id: savings-main
    name: Savings Bank
    ip: 172.16.80.1
    security: 2
    files:
      - { path: /data/accounts.db, size_mb: 2, sensitive: true, content: Every account the bank holds. }
    accounts:
      file: /data/accounts.db
      list:
        - { number: 4417-2209, holder: Edwin Marr, balance: 8400 }
        - { number: 5130-0071, holder: Ines Ruiz, balance: 1200 }
`)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// bankSetup is an agent in bankWorld with root on Savings Bank, connected to
// it straight from the gateway.
func bankSetup(t *testing.T) (*Env, *Engine, *time.Time, Player) {
	t.Helper()
	env, now, accounts := engineEnvIn(t, bankWorld(t), "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	if err := env.Store.LearnServer(context.Background(), mustRun(t, env, p.AccountID).ID, "savings-main"); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "savings-main")
	e.Join(p.AccountID)
	connectTo(t, env, e, now, p, "172.16.80.1")
	return env, e, now, p
}

// dirty is the dirty money in the run's own account.
func dirty(t *testing.T, env *Env, p Player) int64 {
	t.Helper()
	for _, a := range mustRun(t, env, p.AccountID).Accounts {
		if a.Primary {
			return a.Dirty
		}
	}
	return 0
}

// TestABankHackMovesMoneyToTheRunDirty: the bank's list shows what each
// account holds today; a hack moves money out of one to the run's own
// account, dirty — as loud an act as the log knows — never more than the
// account holds that day, and the account is full again the next.
func TestABankHackMovesMoneyToTheRunDirty(t *testing.T) {
	env, _, now, p := bankSetup(t)
	ctx := context.Background()
	out := say(t, env, p, ctx, "cat /data/accounts.db")
	for _, want := range []string{"Every account the bank holds.", "4417-2209", "Edwin Marr", "$8,400", "5130-0071", "Ines Ruiz", "$1,200",
		"`bank hack <account> <amount>` takes money out of one."} {
		if !strings.Contains(out, want) {
			t.Errorf("the list lacks %q:\n%s", want, out)
		}
	}
	if out := say(t, env, p, ctx, "bank hack 4417-2209 3000"); !strings.Contains(out, "$3,000 moved out of 4417-2209 (Edwin Marr) to your own account, dirty.") {
		t.Fatalf("a hack:\n%s", out)
	}
	if got := dirty(t, env, p); got != 3000 {
		t.Errorf("the run holds $%d dirty after taking $3,000", got)
	}
	lines, err := env.Store.LogsOn(ctx, mustRun(t, env, p.AccountID).ID, "savings-main")
	if err != nil {
		t.Fatal(err)
	}
	transfers := 0
	for _, l := range lines {
		if l.Action == ActionTransfer && l.Severity == 5 {
			transfers++
		}
	}
	if transfers != 1 {
		t.Errorf("the bank's log holds %d transfers of weight 5: %+v", transfers, lines)
	}
	if out := say(t, env, p, ctx, "cat /data/accounts.db"); !strings.Contains(out, "$5,400") {
		t.Errorf("the list after the hack:\n%s", out)
	}
	if out := say(t, env, p, ctx, "bank hack 4417-2209 6000"); !strings.Contains(out, "Account 4417-2209 holds $5,400 today.") {
		t.Errorf("taking more than is left:\n%s", out)
	}
	if got := dirty(t, env, p); got != 3000 {
		t.Errorf("a refused hack moved money: $%d dirty", got)
	}

	// The next day of the game's clock the account is full again.
	gameDays(now, 1)
	if out := say(t, env, p, ctx, "cat /data/accounts.db"); !strings.Contains(out, "$8,400") {
		t.Errorf("the list the next day:\n%s", out)
	}
	if out := say(t, env, p, ctx, "bank hack 4417-2209 8400"); !strings.Contains(out, "$8,400 moved out of 4417-2209") {
		t.Errorf("taking the whole of a refilled account:\n%s", out)
	}
}

// TestABankHackIsRefused: no connection, a server that holds no accounts, a
// bank without root, an account it does not hold, and an amount that is not
// one — each refused, with nothing moved.
func TestABankHackIsRefused(t *testing.T) {
	env, e, now, p := bankSetup(t)
	ctx := context.Background()
	refused := func(line, want string) {
		t.Helper()
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s:\n%s\nwant %q", line, out, want)
		}
		if got := dirty(t, env, p); got != 0 {
			t.Errorf("%s moved $%d", line, got)
		}
	}
	refused("bank hack 9999-9999 100", "Savings Bank holds no account 9999-9999. `cat /data/accounts.db` lists them.")
	refused("bank hack 4417-2209 lots", "Usage: bank hack <account> <amount>")
	refused("bank hack 4417-2209 0", "Usage: bank hack <account> <amount>")
	refused("bank hack 4417-2209", "Usage: bank hack <account> <amount>")
	refused("bank rob 4417-2209 100", "Usage: bank, or bank hack <account> <amount>")
	say(t, env, p, ctx, "disconnect")
	refused("bank hack 4417-2209 100", "You are not connected to anything.")
	connectTo(t, env, e, now, p, "172.16.0.9")
	refused("bank hack 4417-2209 100", "Fort Holdings holds no accounts.")
	say(t, env, p, ctx, "disconnect")

	// Without root the accounts are not yet the player's to touch.
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, RootLasts); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "172.16.80.1")
	refused("bank hack 4417-2209 100", "Not without root here.")
}

// TestHacksAtOnceTakeTheMoneyOnce: transfers of an account's whole day made
// at once — ten, let go together — move it once.
func TestHacksAtOnceTakeTheMoneyOnce(t *testing.T) {
	env, _, _, p := bankSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	day := gameDay(env.Clock.Now(env.Now()))
	var wg sync.WaitGroup
	start := make(chan struct{})
	moved := make([]bool, 10)
	for i := range moved {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ok, err := env.Store.Transfer(ctx, run.ID, store.BankTransfer{
				Server: "savings-main", Account: "4417-2209", Amount: 8400, Day: day, MadeAt: env.Now(),
			}, 8400)
			if err != nil {
				t.Error(err)
			}
			moved[i] = ok
		}()
	}
	close(start)
	wg.Wait()
	n := 0
	for _, ok := range moved {
		if ok {
			n++
		}
	}
	if n != 1 {
		t.Errorf("ten transfers of the whole account at once moved it %d times", n)
	}
	if got := dirty(t, env, p); got != 8400 {
		t.Errorf("the run holds $%d dirty", got)
	}
}

// TestABankHackStartsTheTrace: taking money out of an account is an act
// against the bank, and the first one starts the trace.
func TestABankHackStartsTheTrace(t *testing.T) {
	env, e, _, p := bankSetup(t)
	if tr, _ := e.Trace(p.AccountID); tr != nil {
		t.Fatal("a trace before anything was done")
	}
	say(t, env, p, context.Background(), "bank hack 5130-0071 100")
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Error("a hack started no trace")
	}
}
