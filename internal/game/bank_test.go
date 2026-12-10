// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math/rand/v2"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// savingsBank is Savings Bank's organisation file, whose server keeps two
// accounts listed in /data/accounts.db: Edwin Marr's with $8,400 at the start
// of each day, and Ines Ruiz's with $1,200.
const savingsBank = `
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
      - { path: /data/accounts.db, size_mb: 50000, sensitive: true, content: Every account the bank holds. }
    accounts:
      file: /data/accounts.db
      list:
        - { number: 4417-2209, holder: Edwin Marr, balance: 8400 }
        - { number: 5130-0071, holder: Ines Ruiz, balance: 1200 }
`

// bankWorldWith is the test world with Savings Bank, its organisation file
// changed by edit.
func bankWorldWith(t *testing.T, edit func(string) string) *world.World {
	t.Helper()
	files := testCatalogue()
	files["orgs/savings.yaml"] = &fstest.MapFile{Data: []byte(edit(savingsBank))}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// bankWorld is the test world with Savings Bank as savingsBank has it.
func bankWorld(t *testing.T) *world.World {
	t.Helper()
	return bankWorldWith(t, func(s string) string { return s })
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
	usage := "Usage: bank hack <account> <amount> [<client's account>]"
	refused("bank hack 4417-2209 lots", usage)
	refused("bank hack 4417-2209 0", usage)
	refused("bank hack 4417-2209", usage)
	refused("bank hack 4417-2209 100 2001-0042 2001-0043", usage)
	refused("bank rob 4417-2209 100", "Usage: bank, or bank hack <account> <amount> [<client's account>]")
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

// TestABankHackIsDealtOnTheAccountsABankHolds: a bank whose server holds
// accounts is offered, in its own band and beside the other work there, for
// money moved out of one of them — from a third of what the account holds
// in a day to all of it, in hundreds — to an account of a client who is not
// the bank.
func TestABankHackIsDealtOnTheAccountsABankHolds(t *testing.T) {
	env, _, accounts := engineEnvIn(t, bankWorld(t), "agent")
	run := mustRun(t, env, accounts[0])
	holds := map[string]int64{"4417-2209": 8400, "5130-0071": 1200}
	number := regexp.MustCompile(`^\d{4}-\d{4}$`)
	seen, amounts := map[string]bool{}, map[int64]bool{}
	least, most := map[string]int64{}, map[string]int64{}
	other := 0
	for seed := range uint64(400) {
		for _, band := range difficulties[:2] {
			st := boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}}
			m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 1)), st, band, "")
			if ok && m.Kind != MissionBankHack && band.name == difficulties[0].name {
				other++
			}
			if !ok || m.Kind != MissionBankHack {
				continue
			}
			balance, held := holds[m.Field]
			amount := hackAmount(m)
			if m.Target != "savings-main" || !held || m.File != "" || m.Client == "Savings Bank" || m.Difficulty != difficulties[0].name {
				t.Errorf("seed %d: the hack is offered as %+v", seed, m)
			}
			if amount < balance/3/100*100 || amount > balance || amount%100 != 0 {
				t.Errorf("seed %d: $%d asked of an account holding $%d", seed, amount, balance)
			}
			if !number.MatchString(m.ToAccount) {
				t.Errorf("seed %d: the client's account is %q", seed, m.ToAccount)
			}
			seen[m.Field] = true
			amounts[amount] = true
			if least[m.Field] == 0 || amount < least[m.Field] {
				least[m.Field] = amount
			}
			most[m.Field] = max(most[m.Field], amount)
		}
	}
	if len(seen) != 2 || len(amounts) < 3 {
		t.Errorf("the hacks dealt asked of %v, for %v", seen, amounts)
	}
	if least["5130-0071"] != 400 || most["5130-0071"] != 1200 {
		t.Errorf("an account holding $1,200 was asked for $%d to $%d, want $400 to $1,200", least["5130-0071"], most["5130-0071"])
	}
	if other < 200 {
		t.Errorf("a bank took over its band: %d draws of 400 were other work", other)
	}
}

// TestABandOfKeysAndBanksDealsBoth: where a band holds nothing but a key to
// deliver and a bank to take money from, both are dealt.
func TestABandOfKeysAndBanksDealsBoth(t *testing.T) {
	files := keyFiles(t)
	files["orgs/savings.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(savingsBank, "sensitive: true, ", "", 1))}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	env, _, accounts := engineEnvIn(t, w, "agent")
	run := mustRun(t, env, accounts[0])
	kinds := map[string]int{}
	for seed := range uint64(80) {
		st := boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}}
		for _, s := range w.Servers {
			st.taken[s.ID] = s.ID != "home-pc" && s.ID != "savings-main"
		}
		m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 1)), st, difficulties[0], "")
		if !ok {
			t.Fatalf("seed %d: nothing dealt", seed)
		}
		kinds[m.Kind]++
	}
	if len(kinds) != 2 || kinds[MissionDeliverKey] == 0 || kinds[MissionBankHack] == 0 {
		t.Errorf("a band of a key and a bank dealt %v", kinds)
	}
}

// bankContract is a contract to move $5,000 out of Edwin Marr's account at
// Savings Bank to the client's 2001-0042, written by hand.
func bankContract(run *store.Run, at time.Time) store.Mission {
	return store.Mission{
		RunID: run.ID, Kind: MissionBankHack, Target: "savings-main", Field: "4417-2209", Value: "5000",
		ToAccount: "2001-0042", Client: "Somebody", Difficulty: "TRIVIAL", Reward: 700, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: at,
	}
}

// TestABankHackIsDoneForAClient: money goes to a client's account only for
// a contract the player holds that names both accounts, and the contract is
// done when the amount it names has gone that way since it was taken on —
// over as many hacks and days as it takes, out of the same day's money as
// the player's own. Money that came to the player instead, or went before
// the contract was taken on, is no part of it.
func TestABankHackIsDoneForAClient(t *testing.T) {
	env, _, now, p := bankSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	// The same accounts held for a contract on another server send nothing
	// from this one.
	elsewhere := bankContract(run, env.Now())
	elsewhere.Target, elsewhere.State = "fort-main", store.MissionAccepted
	if err := env.Store.AddMissions(ctx, []store.Mission{bankContract(run, env.Now()), elsewhere}); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "bank hack 4417-2209 100 2001-0042"); !strings.Contains(out,
		"No contract of yours sends money from 4417-2209 to 2001-0042. Leave the account out, and the money comes to yours.") {
		t.Errorf("sending money for a contract not taken on:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cat /data/accounts.db"); !strings.Contains(out, "$8,400") {
		t.Errorf("a refused hack moved money:\n%s", out)
	}
	// Money that went the client's way before the contract was taken on.
	sentAlready := func(server, account string) {
		t.Helper()
		if _, err := env.Store.Transfer(ctx, run.ID, store.BankTransfer{
			Server: server, Account: account, Amount: 1000, ToAccount: "2001-0042",
			Day: gameDay(env.Clock.Now(env.Now())), MadeAt: env.Now(),
		}, 8400); err != nil {
			t.Fatal(err)
		}
	}
	sentAlready("savings-main", "4417-2209")
	*now = now.Add(time.Second)
	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out,
		"Taken on: move $5,000 from 4417-2209 to 2001-0042 on Savings Bank at 172.16.80.1, for Somebody.") ||
		!strings.Contains(out, "`bank hack 4417-2209 5000 2001-0042` there, with root: the money goes to the client, and the reward is your cut.") {
		t.Fatalf("taking it on:\n%s", out)
	}
	// And money that went there since, out of another account, or out of
	// an account of the same number on another server.
	*now = now.Add(time.Second)
	sentAlready("savings-main", "5130-0071")
	sentAlready("fort-main", "4417-2209")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "$0 of $5,000 has reached account 2001-0042.") {
		t.Errorf("handing it in with money sent before it was taken on, and from elsewhere:\n%s", out)
	}
	for _, line := range []string{"bank hack 5130-0071 100 2001-0042", "bank hack 4417-2209 100 2001-0043"} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, "No contract of yours sends money from") {
			t.Errorf("%s:\n%s", line, out)
		}
	}
	if out := say(t, env, p, ctx, "bank hack 4417-2209 2000 2001-0042"); !strings.Contains(out,
		"$2,000 moved out of 4417-2209 (Edwin Marr) to 2001-0042, the account of Somebody.") ||
		!strings.Contains(out, "$2,000 of $5,000 has reached it.") {
		t.Errorf("sending the client part of it:\n%s", out)
	}
	if got := dirty(t, env, p); got != 0 {
		t.Errorf("money sent to the client came to the run: $%d dirty", got)
	}
	say(t, env, p, ctx, "bank hack 4417-2209 3000")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out,
		"$2,000 of $5,000 has reached account 2001-0042. `bank hack 4417-2209 <amount> 2001-0042` on Savings Bank, with root.") {
		t.Errorf("handing it in with the rest taken for the player:\n%s", out)
	}
	if out := say(t, env, p, ctx, "bank hack 4417-2209 3000 2001-0042"); !strings.Contains(out, "Account 4417-2209 holds $2,400 today.") {
		t.Errorf("sending more than the day has left:\n%s", out)
	}
	gameDays(now, 1)
	if out := say(t, env, p, ctx, "bank hack 4417-2209 2900 2001-0042"); !strings.Contains(out, "$4,900 of $5,000 has reached it.") {
		t.Errorf("sending all but $100 the next day:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "$4,900 of $5,000 has reached account 2001-0042.") {
		t.Errorf("handing it in $100 short:\n%s", out)
	}
	if out := say(t, env, p, ctx, "bank hack 4417-2209 100 2001-0042"); !strings.Contains(out, "The client has all of it: `mission submit 1`.") {
		t.Errorf("sending the last $100:\n%s", out)
	}
	lines, err := env.Store.LogsOn(ctx, run.ID, "savings-main")
	if err != nil {
		t.Fatal(err)
	}
	transfers := 0
	for _, l := range lines {
		if l.Action == ActionTransfer {
			transfers++
		}
	}
	if transfers != 4 {
		t.Errorf("the bank's log holds %d transfers after four hacks", transfers)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered. $700 paid") {
		t.Errorf("handing it in:\n%s", out)
	}
	if got := dirty(t, env, p); got != 3000 {
		t.Errorf("the run holds $%d dirty, having taken $3,000 for itself", got)
	}
}

// TestABankHackIsWithdrawnWithItsAccount: a contract on an account the
// bank no longer holds — the catalogue changed under it — is withdrawn by
// its client, not paid; so is one on a bank that holds no accounts at all.
func TestABankHackIsWithdrawnWithItsAccount(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(string) string
	}{
		{"the account gone", func(s string) string {
			return strings.Replace(s, "        - { number: 4417-2209, holder: Edwin Marr, balance: 8400 }\n", "", 1)
		}},
		{"every account gone", func(s string) string {
			s, _, _ = strings.Cut(s, "    accounts:\n")
			return s
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			env, _, _, p := bankSetup(t)
			ctx := context.Background()
			run := mustRun(t, env, p.AccountID)
			if err := env.Store.AddMissions(ctx, []store.Mission{bankContract(run, env.Now())}); err != nil {
				t.Fatal(err)
			}
			say(t, env, p, ctx, "mission accept 1")
			env.World = bankWorldWith(t, c.edit)
			if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out,
				"The client withdrew it: Savings Bank holds no account 4417-2209 any more.") {
				t.Errorf("handing it in:\n%s", out)
			}
			if missions, _ := env.Store.MissionsOfRun(ctx, run.ID); len(missions) == 0 || missions[0].State != store.MissionWithdrawn {
				t.Errorf("the contract was left %+v", missions)
			}
		})
	}
}

// TestARootedBankShowsItsAccountsInThePanel: with root on a bank's server
// the panel is given its accounts as the list shows them today, and on each
// the contracts the player holds on it with what has reached the client;
// without root, or on a server that holds none, it is given nothing.
func TestARootedBankShowsItsAccountsInThePanel(t *testing.T) {
	env, e, now, p := bankSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	// One taken on; one still an offer; and one on the same account number
	// of another server, held.
	offer, elsewhere := bankContract(run, env.Now()), bankContract(run, env.Now())
	elsewhere.Target, elsewhere.State = "fort-main", store.MissionAccepted
	if err := env.Store.AddMissions(ctx, []store.Mission{bankContract(run, env.Now()), offer, elsewhere}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Second)
	say(t, env, p, ctx, "mission accept 1")
	say(t, env, p, ctx, "bank hack 4417-2209 2000 2001-0042")
	say(t, env, p, ctx, "bank hack 5130-0071 200")
	v, err := env.RunState(ctx, p)
	if err != nil || v.Target == nil || v.Target.Accounts == nil {
		t.Fatalf("no accounts in the panel: %+v (%v)", v, err)
	}
	want := AccountsView{File: "/data/accounts.db", List: []CustomerAccountView{
		{Number: "4417-2209", Holder: "Edwin Marr", Holds: 6400, Contracts: []HackView{
			{Number: 1, To: "2001-0042", Client: "Somebody", Amount: 5000, Sent: 2000},
		}},
		{Number: "5130-0071", Holder: "Ines Ruiz", Holds: 1000, Contracts: []HackView{}},
	}}
	if got := *v.Target.Accounts; !reflect.DeepEqual(got, want) {
		t.Errorf("the panel is given %+v,\nwant %+v", got, want)
	}

	// Without root there is nothing to show.
	say(t, env, p, ctx, "disconnect")
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, RootLasts); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "172.16.80.1")
	if v, err := env.RunState(ctx, p); err != nil || v.Target == nil || v.Target.Accounts != nil {
		t.Errorf("without root the panel is given %+v (%v)", v.Target, err)
	}
	// Nor on a server that holds no accounts.
	say(t, env, p, ctx, "disconnect")
	rootOn(t, env, p, "fort-main")
	connectTo(t, env, e, now, p, "172.16.0.9")
	if v, err := env.RunState(ctx, p); err != nil || v.Target == nil || v.Target.Accounts != nil {
		t.Errorf("on Fort Holdings the panel is given %+v (%v)", v.Target, err)
	}
}
