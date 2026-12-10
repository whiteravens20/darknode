// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	"unicode/utf8"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// TestTransferTimeFollowsTheModem is the modem's one job, and the reason a
// big file is a long exposure.
func TestTransferTimeFollowsTheModem(t *testing.T) {
	for _, c := range []struct {
		sizeMB, modem int
		want          float64
	}{
		{15, 100, 1.2}, {50, 100, 4.0}, {50, 1000, 0.4}, {1, 100, 0.08},
	} {
		if got := TransferTime(c.sizeMB, c.modem).Seconds(); got != c.want {
			t.Errorf("%d MB at %d Mbps takes %.2f s, want %.2f s", c.sizeMB, c.modem, got, c.want)
		}
	}
}

// TestTheBoardDrawsWorkFromTheCatalogue keeps the generator from inventing
// anything: every contract points at a server that is in the world, that a
// player can reach, and that has something worth the trouble on it.
func TestTheBoardDrawsWorkFromTheCatalogue(t *testing.T) {
	env, p, ctx := start(t)
	out := say(t, env, p, ctx, "missions")
	if !strings.Contains(out, "ON OFFER") || !strings.Contains(out, "needs rep 0") {
		t.Fatalf("the board reads:\n%s", out)
	}

	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) == 0 {
		t.Fatal("the board is empty")
	}
	if len(missions) > MaxAvailable {
		t.Fatalf("%d contracts on a board of %d", len(missions), MaxAvailable)
	}
	seen := map[string]bool{}
	for _, m := range missions {
		target, ok := env.World.ServerByID(m.Target)
		if !ok {
			t.Fatalf("contract %d points at %q, which is not in the world", m.ID, m.Target)
		}
		if target.Type().Public() {
			t.Errorf("contract %d points at a public service", m.ID)
		}
		if seen[m.Target] {
			t.Errorf("two contracts point at %s at once", m.Target)
		}
		seen[m.Target] = true
		// Taking a server down is work on the server, not on a file.
		if m.Kind == MissionShutdown {
			if m.File != "" {
				t.Errorf("contract %d takes a server down and names %q", m.ID, m.File)
			}
			continue
		}
		// A trace is work on the catalogue's servers, not on a file: the
		// way it names runs through servers of the world, and ends where
		// none answers.
		if m.Kind == MissionTraceHack {
			origin, ok := addr(m.Value)
			_, answers := env.World.ServerByIP(origin)
			if m.Moment == nil || len(m.Route) == 0 || !ok || answers {
				t.Errorf("contract %d traces %+v", m.ID, m)
			}
			for _, id := range m.Route {
				if _, ok := env.World.ServerByID(id); !ok {
					t.Errorf("contract %d traces a visitor through %q, which is not in the world", m.ID, id)
				}
			}
			continue
		}
		found := false
		for _, f := range target.Files {
			if f.Path == m.File && f.Sensitive {
				found = true
			}
		}
		if !found {
			t.Errorf("contract %d asks for %q, which is not a sensitive file of %s", m.ID, m.File, m.Target)
		}
		if m.ReputationRequired > run.Reputation+8 {
			t.Errorf("contract %d wants a reputation of %d from a player with %d",
				m.ID, m.ReputationRequired, run.Reputation)
		}
		if m.Reward <= 0 || m.Kind != MissionSteal && m.Kind != MissionDestroy {
			t.Errorf("contract %d: %s for $%d", m.ID, m.Kind, m.Reward)
		}
	}

	// Looking at the board again draws nothing new: it is already full of
	// what the catalogue can offer.
	say(t, env, p, ctx, "missions")
	again, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != len(missions) {
		t.Errorf("a second look drew %d more contracts", len(again)-len(missions))
	}
}

// onTarget connects the player to a server they already hold root on, with
// the loop running, and returns the engine driving it.
func onTarget(t *testing.T, env *Env, e *Engine, now *time.Time, account int64, server string) *store.Run {
	t.Helper()
	ctx := context.Background()
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	target, ok := env.World.ServerByID(server)
	if !ok {
		t.Fatalf("no server %q in the test world", server)
	}
	if err := env.Store.GrantRoot(ctx, run.ID, target.ID, env.Now()); err != nil {
		t.Fatal(err)
	}
	run, err = env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	return run
}

// untilCopied runs the loop until the copy coming down to the player has
// arrived, or been lost with the connection: the files worth taking take a
// while to come down.
func untilCopied(t *testing.T, env *Env, e *Engine, now *time.Time, p Player) {
	t.Helper()
	for range 20000 {
		if e.TransferMB(p.AccountID) == 0 {
			return
		}
		tickFor(env, e, now, Tick)
	}
	t.Fatal("the copy never came down")
}

// tickFor runs the loop for a stretch of real time.
func tickFor(env *Env, e *Engine, now *time.Time, d time.Duration) {
	for range int(d / Tick) {
		*now = now.Add(Tick)
		e.tick(context.Background(), Tick, env.Now())
	}
}

// TestAContractIsDoneByDoingIt is the rule the prototype broke: what counts
// is the state of the run — the copy on the gateway, the file that is gone —
// and never what the client claims.
func TestAContractIsDoneByDoingIt(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}

	// A contract to steal the ledger of the company, written by hand so the
	// test does not depend on the draw.
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-main", File: "/data/ledger.db",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 900, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}

	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "Taken on") {
		t.Fatalf("accepting the contract:\n%s", out)
	}
	// Taking the only contract on left the board empty, and it was filled
	// again then: looking at it deals nothing the panel has not been sent.
	if r, err := env.Execute(ctx, p, "missions"); err != nil || r.Changed {
		t.Errorf("after a contract was taken on, looking at the board dealt more work (%v)", err)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "You do not have /data/ledger.db") {
		t.Errorf("submitting without having done it:\n%s", out)
	}

	// Do the work: on the target, with root, take the copy.
	onTarget(t, env, e, now, account, "fort-main")
	if out := say(t, env, p, ctx, "cp /data/ledger.db"); !strings.Contains(out, "(50 GB) coming down at 100 Gbps") {
		t.Fatalf("copying the file:\n%s", out)
	}
	// Four megabytes at a hundred megabits is a third of a second.
	untilCopied(t, env, e, now, p)
	files, err := env.Store.GatewayFiles(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != "/data/ledger.db" {
		t.Fatalf("the gateway holds %+v", files)
	}
	if out := say(t, env, p, ctx, "status"); !strings.Contains(out, "On gateway  /data/ledger.db") {
		t.Errorf("status does not show what was taken:\n%s", out)
	}

	out := say(t, env, p, ctx, "mission submit 1")
	if !strings.Contains(out, "Delivered") || !strings.Contains(out, "$900") {
		t.Fatalf("submitting after doing it:\n%s", out)
	}
	after, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(StartBalance + 900); balance(after) != want {
		t.Errorf("the account holds $%d, want $%d", balance(after), want)
	}
	if after.Reputation != 1 {
		t.Errorf("the reputation is %d, want 1", after.Reputation)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "not one of yours") {
		t.Errorf("submitting a finished contract:\n%s", out)
	}
	// The board was filled again when the contract was done, so looking at it
	// now deals nothing the panel has not been sent.
	if r, err := env.Execute(ctx, p, "missions"); err != nil || r.Changed {
		t.Errorf("after a contract was done, looking at the board dealt more work (%v)", err)
	}
}

// TestWhatWasAlreadyDoneDoesNotCount closes the obvious way round a contract:
// take the file first, accept the work afterwards.
func TestWhatWasAlreadyDoneDoesNotCount(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, _ := env.Store.ActiveRun(ctx, account)

	// The copy is taken first.
	onTarget(t, env, e, now, account, "fort-main")
	say(t, env, p, ctx, "cp /data/ledger.db")
	untilCopied(t, env, e, now, p)
	*now = now.Add(time.Second)

	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-main", File: "/data/ledger.db",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 900, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out,
		"You had that copy before you took the contract. Take it again: `cp /data/ledger.db` on Fort Holdings replaces it.") {
		t.Errorf("submitting work done beforehand:\n%s", out)
	}

	// The copy on the gateway says why it does not count, in the panel and
	// in `ls`, and the panel offers to take it again, which replaces it with
	// one that does.
	early := func() bool {
		t.Helper()
		target, _ := env.World.ServerByID("fort-main")
		files, err := env.filesOn(ctx, mustRun(t, env, account), target, true)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(files, func(f FileView) bool { return f.Path == "/data/ledger.db" })
		if i < 0 || !files[i].OnGateway {
			t.Fatalf("the ledger is not on the gateway: %+v", files)
		}
		return files[i].BeforeContract
	}
	if !early() {
		t.Error("the panel does not say the copy was taken before the contract")
	}
	if out := say(t, env, p, ctx, "ls"); !strings.Contains(out, "on your gateway, taken before the contract") {
		t.Errorf("ls does not say the copy was taken before the contract:\n%s", out)
	}
	*now = now.Add(time.Second)
	say(t, env, p, ctx, "cp /data/ledger.db")
	untilCopied(t, env, e, now, p)
	if early() {
		t.Error("the copy taken again still shows as taken before the contract")
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered") {
		t.Errorf("submitting the copy taken again:\n%s", out)
	}

	// Only a contract held, and one a copy does, makes the copy one taken
	// too early: neither a contract to destroy the file nor one dropped.
	take := func(kind string) string {
		t.Helper()
		*now = now.Add(time.Second)
		if err := env.Store.AddMissions(ctx, []store.Mission{{
			RunID: run.ID, Kind: kind, Target: "fort-main", File: "/data/ledger.db",
			Client: "Somebody", Difficulty: "TRIVIAL", Reward: 900, ReputationGain: 1,
			State: store.MissionAvailable, CreatedAt: env.Now(),
		}}); err != nil {
			t.Fatal(err)
		}
		missions, err := env.Store.MissionsOfRun(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		number := itoa(len(missions))
		if out := say(t, env, p, ctx, "mission accept "+number); !strings.Contains(out, "Taken on") {
			t.Fatalf("taking on a contract to %s:\n%s", kind, out)
		}
		return number
	}
	number := take(MissionDestroy)
	if early() {
		t.Error("a contract to destroy the file makes the copy one taken too early")
	}
	say(t, env, p, ctx, "mission abandon "+number)
	number = take(MissionSteal)
	if !early() {
		t.Error("a second contract to take the file does not make the copy one taken too early")
	}
	say(t, env, p, ctx, "mission abandon "+number)
	if early() {
		t.Error("a contract dropped still makes the copy one taken too early")
	}
}

// TestADestroyedFileIsGoneForThisRunAlone is the whole of the per-run
// overlay: the player's deletion is real for them and invisible to everybody
// else, and the catalogue is untouched.
func TestADestroyedFileIsGoneForThisRunAlone(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent", "other")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account, other := accounts[0], accounts[1]
	p := Player{AccountID: account, Username: "agent"}
	run, _ := env.Store.ActiveRun(ctx, account)

	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionDestroy, Target: "fort-main", File: "/data/ledger.db",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 700, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	onTarget(t, env, e, now, account, "fort-main")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "is still there") {
		t.Errorf("submitting before destroying anything:\n%s", out)
	}

	if out := say(t, env, p, ctx, "rm /data/ledger.db"); !strings.Contains(out, "is gone") {
		t.Fatalf("destroying the file:\n%s", out)
	}
	if out := say(t, env, p, ctx, "ls"); strings.Contains(out, "/data/ledger.db") {
		t.Errorf("the file is still listed after being destroyed:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cat /data/ledger.db"); !strings.Contains(out, "No file at") {
		t.Errorf("a destroyed file can still be read:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered") {
		t.Errorf("submitting after destroying it:\n%s", out)
	}

	// Another player's run sees the file exactly as it was.
	otherP := Player{AccountID: other, Username: "other"}
	onTarget(t, env, e, now, other, "fort-main")
	if out := say(t, env, otherP, ctx, "ls"); !strings.Contains(out, "/data/ledger.db") {
		t.Errorf("one player's deletion reached another player's world:\n%s", out)
	}
}

// TestADeadlineRunsOnTheClockOfPlay is what makes online time something to
// spend carefully: the deadline does not pass while the player is away.
func TestADeadlineRunsOnTheClockOfPlay(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, _ := env.Store.ActiveRun(ctx, account)

	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionDestroy, Target: "fort-main", File: "/data/ledger.db",
		Client: "Somebody", Difficulty: "EASY", Reward: 2000, ReputationGain: 2,
		Deadline: 72 * GameHour, State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	if out := say(t, env, p, ctx, "missions"); !strings.Contains(out, "of play left") {
		t.Errorf("the board does not show the time left:\n%s", out)
	}

	// Three days of the game's clock pass while the player plays.
	if err := env.Store.AddExposure(ctx, []int64{account}, 72*GameHour+1); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "past the deadline") {
		t.Errorf("submitting out of time:\n%s", out)
	}
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if missions[0].State != store.MissionFailed {
		t.Errorf("the contract is %s, want FAILED", missions[0].State)
	}
	// The closed contract freed its target, and the board was filled again
	// then: looking at it deals nothing the panel has not been sent.
	if r, err := env.Execute(ctx, p, "missions"); err != nil || r.Changed {
		t.Errorf("after a contract ran out of time, looking at the board dealt more work (%v)", err)
	}
}

// TestAContractTooBigIsRefused keeps the reputation gate real.
func TestAContractTooBigIsRefused(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, _ := env.Store.ActiveRun(ctx, account)

	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-main", File: "/data/ledger.db",
		Client: "Somebody", Difficulty: "INSANE", Reward: 20000, ReputationRequired: 25,
		ReputationGain: 8, State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "wants a reputation of 25") {
		t.Errorf("accepting beyond the player's name:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission accept 9"); !strings.Contains(out, "no contract 9") {
		t.Errorf("accepting a contract that does not exist:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission sideways 1"); !strings.Contains(out, "Usage") {
		t.Errorf("an invented subcommand:\n%s", out)
	}
}

// TestTheBoardAlwaysOffersSomethingWithinReach is a lock-out that only
// playing found. The draw reaches one band above the player's name on
// purpose, and a run of those filled the board with work nobody at that name
// could take; with the board full, nothing new was ever drawn, and the run
// could not go on.
func TestTheBoardAlwaysOffersSomethingWithinReach(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	ctx := context.Background()
	run, err := env.Store.ActiveRun(ctx, accounts[0])
	if err != nil {
		t.Fatal(err)
	}

	// A board full of work far beyond a new agent's name.
	var beyond []store.Mission
	for i := range MaxAvailable {
		beyond = append(beyond, store.Mission{
			RunID: run.ID, Kind: MissionSteal, Target: fmt.Sprintf("out-of-reach-%d", i),
			File: "/data/something.db", Client: "Somebody", Difficulty: "INSANE",
			Reward: 20000, ReputationRequired: 25, ReputationGain: 8,
			State: store.MissionAvailable, CreatedAt: env.Now(),
		})
	}
	if err := env.Store.AddMissions(ctx, beyond); err != nil {
		t.Fatal(err)
	}

	missions, _, err := env.fillBoard(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	within := 0
	for _, m := range missions {
		if m.State == store.MissionAvailable && m.ReputationRequired <= run.Reputation {
			within++
		}
	}
	if within == 0 {
		t.Fatalf("a board of %d contracts and not one a player of reputation %d could take",
			len(missions), run.Reputation)
	}
}

// TestNothingIsOfferedOnAFileThisRunDestroyed is the second thing a
// playthrough found: a contract asked for a file the same run had destroyed
// an hour before, which no amount of play could deliver.
func TestNothingIsOfferedOnAFileThisRunDestroyed(t *testing.T) {
	env, _, accounts := engineEnv(t, "agent")
	ctx := context.Background()
	run, err := env.Store.ActiveRun(ctx, accounts[0])
	if err != nil {
		t.Fatal(err)
	}

	// Destroy everything the catalogue has worth taking but one file.
	const spared = "/data/ledger.db"
	for _, s := range env.World.Servers {
		for _, f := range s.Files {
			if !f.Sensitive || f.Encrypted || f.Path == spared {
				continue
			}
			if err := env.Store.DeleteFile(ctx, run.ID, s.ID, f.Path, env.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}

	missions, _, err := env.fillBoard(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) == 0 {
		t.Fatal("the board is empty although one file is still there")
	}
	for _, m := range missions {
		if m.File != spared {
			t.Errorf("a contract asks for %s on %s, which this run destroyed", m.File, m.Target)
		}
	}
}

// together runs the same command line from several requests at once, the way
// two windows or a script could send it, and returns what each printed.
func together(t *testing.T, env *Env, p Player, line string, n int) []string {
	t.Helper()
	outs := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r, err := env.Execute(context.Background(), p, line)
			outs[i], errs[i] = text(r), err
		}()
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
	return outs
}

// TestAContractIsPaidOnceHoweverOftenItIsSubmitted sends the same submit from
// sixteen requests at once: one is paid, the others find the contract closed.
func TestAContractIsPaidOnceHoweverOftenItIsSubmitted(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-main", File: "/data/ledger.db",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 900, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	onTarget(t, env, e, now, account, "fort-main")
	say(t, env, p, ctx, "cp /data/ledger.db")
	untilCopied(t, env, e, now, p)

	delivered := 0
	for _, out := range together(t, env, p, "mission submit 1", 16) {
		if strings.Contains(out, "Delivered") {
			delivered++
		} else if !strings.Contains(out, "not one of yours") {
			t.Errorf("a submit that was not paid said:\n%s", out)
		}
	}
	after, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	if delivered != 1 || balance(after) != StartBalance+900 || after.Reputation != 1 {
		t.Errorf("%d submits were paid: the run has $%d and reputation %d, want one payout ($%d, reputation 1)",
			delivered, balance(after), after.Reputation, StartBalance+900)
	}
}

// TestTheBoardIsFilledOnceWhenReadTwiceAtOnce reads the board from several
// requests at the same moment. Each would fill it with the same draw, and the
// same work standing on it twice would let one copy of a file pay two
// contracts.
func TestTheBoardIsFilledOnceWhenReadTwiceAtOnce(t *testing.T) {
	env, p, ctx := start(t)
	together(t, env, p, "missions", 12)

	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(missions) == 0 || len(missions) > MaxAvailable {
		t.Fatalf("the board holds %d contracts, want 1 to %d", len(missions), MaxAvailable)
	}
	targets := map[string]bool{}
	for _, m := range missions {
		if targets[m.Target] {
			t.Errorf("%s is the target of two contracts on the board", m.Target)
		}
		targets[m.Target] = true
	}
}

// TestThePanelSeesTheBoardMissionsWouldShow: the board is dealt the first
// time somebody looks at it, which is news to the panel, and filled again
// after every move of a contract, so that looking again deals nothing the
// panel has not been sent. A board nobody has looked at goes out as null,
// never as an empty one.
func TestThePanelSeesTheBoardMissionsWouldShow(t *testing.T) {
	env, p, ctx := start(t)
	look := func(want bool, when string) {
		t.Helper()
		r, err := env.Execute(ctx, p, "missions")
		if err != nil {
			t.Fatal(err)
		}
		if r.Changed != want {
			t.Errorf("%s, looking at the board reported a change: %v, want %v", when, r.Changed, want)
		}
	}
	if v, err := env.RunState(ctx, p); err != nil || v.Contracts != nil {
		t.Fatalf("a board nobody looked at went out as %+v (%v)", v.Contracts, err)
	}
	look(true, "the first time")
	look(false, "the second time")

	v, err := env.RunState(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	offer := -1
	for _, c := range v.Contracts {
		if !c.Yours && c.Reputation == 0 {
			offer = c.Number
			break
		}
	}
	if offer < 0 {
		t.Fatalf("nothing on the board a new agent can take: %+v", v.Contracts)
	}
	if out := say(t, env, p, ctx, fmt.Sprintf("mission accept %d", offer)); !strings.Contains(out, "Taken on") {
		t.Fatalf("accepting %d:\n%s", offer, out)
	}
	look(false, "after a contract was taken on")
	if out := say(t, env, p, ctx, fmt.Sprintf("mission abandon %d", offer)); !strings.Contains(out, "Dropped") {
		t.Fatalf("abandoning %d:\n%s", offer, out)
	}
	look(false, "after a contract was dropped")
}

// TestAnOfferSaysOnlyWhatTheBoardPrints: an offer goes out with what the
// board prints of it — the work, the target's name, the pay and the
// reputation it asks — and the address, the time left and the kind of work
// only once the contract is the player's.
func TestAnOfferSaysOnlyWhatTheBoardPrints(t *testing.T) {
	env, p, ctx := start(t)
	say(t, env, p, ctx, "missions")
	v, err := env.RunState(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	taken := -1
	for _, c := range v.Contracts {
		if c.Reputation == 0 {
			taken = c.Number
			break
		}
	}
	if taken < 0 {
		t.Fatalf("nothing on the board a new agent can take: %+v", v.Contracts)
	}
	say(t, env, p, ctx, fmt.Sprintf("mission accept %d", taken))
	if v, err = env.RunState(ctx, p); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(v.Contracts, func(c ContractView) bool { return c.Yours }) {
		t.Fatal("the contract taken on is not the player's")
	}
	for _, c := range v.Contracts {
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var keys map[string]any
		if err := json.Unmarshal(raw, &keys); err != nil {
			t.Fatal(err)
		}
		want := []string{"number", "reputation", "reward", "target", "work", "yours"}
		if c.Yours {
			want = []string{"address", "kind", "left", "number", "reputation", "reward", "target", "work", "yours"}
		}
		got := slices.Sorted(maps.Keys(keys))
		if !slices.Equal(got, want) {
			t.Errorf("contract %d (yours=%v) went out with %v, want %v", c.Number, c.Yours, got, want)
		}
	}
}

// TestTheBoardGivesEachContractTwoLines: the work and what it pays on one
// line, where it is and what it needs on the next, so that a long change does
// not push the rest past the edge of the terminal; the amounts line up.
func TestTheBoardGivesEachContractTwoLines(t *testing.T) {
	env, p, ctx := start(t)
	run, err := env.Store.ActiveRun(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionChange, Target: register, File: record, Field: "employer", Value: "Home Bank",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 700, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	r, err := env.Execute(ctx, p, "missions")
	if err != nil {
		t.Fatal(err)
	}
	if r.Lines[0] != (Line{Text: "ON OFFER", Kind: KindHead}) {
		t.Fatalf("the board opens with %+v", r.Lines[0])
	}
	work := regexp.MustCompile(`^  #\d+\s+\S.*\S   +\$[\d,]+$`)
	where := regexp.MustCompile(`^      on .+ · needs rep \d+$`)
	widths := map[int]bool{}
	var contracts []Line
	for _, l := range r.Lines[1:] {
		if l.Kind == KindDim && strings.HasPrefix(l.Text, "  rep ") {
			break // the line that says how to take one
		}
		contracts = append(contracts, l)
	}
	if len(contracts) < 2 || len(contracts)%2 != 0 {
		t.Fatalf("the contracts take %d lines:\n%+v", len(contracts), contracts)
	}
	for i := 0; i < len(contracts); i += 2 {
		first, second := contracts[i], contracts[i+1]
		if !work.MatchString(first.Text) || first.Kind != "" {
			t.Errorf("a contract's first line reads %+v", first)
		}
		if !where.MatchString(second.Text) || second.Kind != KindDim {
			t.Errorf("a contract's second line reads %+v", second)
		}
		widths[utf8.RuneCountInString(first.Text)] = true
	}
	if len(widths) != 1 {
		t.Errorf("the amounts do not line up: the first lines are %v long", widths)
	}
	if !strings.Contains(text(r), "#1  set employer to Home Bank in "+record) {
		t.Errorf("the change is not on the board:\n%s", text(r))
	}
}

// TestTheFirstBoardShowsEveryKindOfTheFirstBand: a run's first board leads
// with one contract of each kind of work the first band has — taking,
// destroying, changing, framing, in that order, each on a target of its own
// — even where one target could take two kinds; the rest is drawn as ever,
// and a second look draws nothing new.
func TestTheFirstBoardShowsEveryKindOfTheFirstBand(t *testing.T) {
	files := testCatalogue()
	files["orgs/first.yaml"] = &fstest.MapFile{Data: []byte(`
id: first
name: First Steps
type: CORPORATE
location: { x: 90, y: 90 }
servers:
  - id: first-office
    name: First Steps, Office
    ip: 172.16.5.1
    security: 1
    files:
      - { path: /data/books.db, size_mb: 50000, sensitive: true, content: The books. }
      - { path: /home/jlow/notes.txt, size_mb: 1, content: Notes. }
      - path: /records/jlow.rec
        size_mb: 1
        content: A staff record.
        fields:
          - { name: grade, value: junior, wanted: [senior] }
    people:
      - name: Jo Low
        role: clerk
        home: /home/jlow
        evidence:
          - { name: memo.txt, size_mb: 1, content: A memo she did not write. }
  - id: first-store
    name: First Steps, Store
    ip: 172.16.5.2
    location: { x: 90, y: 78 }
    security: 2
    files:
      - { path: /data/stock.db, size_mb: 50000, sensitive: true, content: The stock. }
      - path: /records/stock.rec
        size_mb: 1
        content: A stock record.
        fields:
          - { name: count, value: "12", wanted: ["0"] }
  - id: first-depot
    name: First Steps, Depot
    ip: 172.16.5.3
    location: { x: 78, y: 90 }
    security: 2
    files:
      - { path: /data/crates.db, size_mb: 50000, sensitive: true, content: The crates. }
`)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	env, _, accounts := engineEnvIn(t, w, "one", "two", "three", "four")
	ctx := context.Background()
	for _, account := range accounts {
		p := Player{AccountID: account, Username: "agent"}
		if r, err := env.Execute(ctx, p, "missions"); err != nil || !r.Changed {
			t.Fatalf("dealing the board: %v %v", r.Changed, err)
		}
		run := mustRun(t, env, account)
		missions, err := env.Store.MissionsOfRun(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(missions) < 4 {
			t.Fatalf("the first board holds %d contracts", len(missions))
		}
		targets := map[string]bool{}
		for i, want := range []string{MissionSteal, MissionDestroy, MissionChange, MissionFrame} {
			m := missions[i]
			if m.Kind != want || m.Difficulty != "TRIVIAL" || targets[m.Target] {
				t.Errorf("run %d: contract %d is %s %s on %s, want %s in the first band on a target of its own",
					run.ID, i+1, m.Difficulty, m.Kind, m.Target, want)
			}
			targets[m.Target] = true
		}
		if r, err := env.Execute(ctx, p, "missions"); err != nil || r.Changed {
			t.Errorf("run %d: a second look reported a change: %v %v", run.ID, r.Changed, err)
		}
	}
}
