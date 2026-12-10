// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// depot is a server whose files are big enough to fill a gateway's disk: on
// the 2 TB a run starts with, beside the 12 MB of the test world's starting
// programs, full.db leaves no room at all. vault keeps a file bigger than
// that whole disk.
const depot = `
id: depot
name: Riverside Depot
type: CORPORATE
location: { x: 88, y: 12 }
servers:
  - id: depot-main
    name: Riverside Depot
    ip: 172.16.0.30
    security: 5
    files:
      - { path: /data/big.db, size_mb: 1500000, sensitive: true, content: Most of what there is. }
      - { path: /data/more.db, size_mb: 600000, sensitive: true, content: The rest of it. }
      - { path: /data/full.db, size_mb: 1999988, sensitive: true, content: All of it. }
  - id: depot-vault
    name: Riverside Depot, Vault
    ip: 172.16.0.31
    security: 9
    location: { x: 94, y: 20 }
    files:
      - { path: /data/everything.db, size_mb: 16000000, sensitive: true, content: "Everything, ever." }
`

// diskSetup is an agent online in the world with the depot, with root on its
// main server, connected to it, and the fastest modem the shop sells: a copy
// that size comes down before the administrator cuts the connection.
func diskSetup(t *testing.T) (*Env, *Engine, *time.Time, Player) {
	t.Helper()
	files := testCatalogue()
	files["orgs/depot.yaml"] = &fstest.MapFile{Data: []byte(depot)}
	files["hardware.yaml"] = &fstest.MapFile{Data: []byte(`
disk:
  - { tb: 8, price: 2000 }
modem:
  - { gbps: 250, price: 3000 }
  - { gbps: 10000, price: 45000 }
`)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	env, now, accounts := engineEnvIn(t, w, "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.Credit(ctx, run.ID, 60000, 0); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "shop buy modem 10000"); !strings.Contains(out, "A 10 Tbps modem is in your gateway.") {
		t.Fatalf("buying the modem:\n%s", out)
	}
	if err := env.Store.LearnServer(ctx, run.ID, "depot-main"); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "depot-main")
	connectTo(t, env, e, now, p, "172.16.0.30")
	return env, e, now, p
}

// used is the room the gateway's disk has taken, as the panel is told it.
func used(t *testing.T, env *Env, p Player) int {
	t.Helper()
	v, err := env.RunState(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return v.Gateway.UsedMB
}

// TestACopyHasToFit: a copy takes its size on the gateway's disk, and one
// that does not fit is refused, saying how much it needs and how much is
// free. A copy taken again replaces the one there, and needs no more room
// than it grew by; a copy deleted makes room; a bigger disk makes more.
func TestACopyHasToFit(t *testing.T) {
	env, e, now, p := diskSetup(t)
	ctx := context.Background()

	if out := say(t, env, p, ctx, "cp /data/big.db"); !strings.Contains(out, "/data/big.db (1.5 TB) coming down at 10 Tbps — about 1.2 s.") {
		t.Fatalf("taking the big copy:\n%s", out)
	}
	untilCopied(t, env, e, now, p)
	if got := used(t, env, p); got != 1_500_012 {
		t.Errorf("with the copy the disk holds %d MB, want 1,500,012", got)
	}
	if out := say(t, env, p, ctx, "gateway"); !strings.Contains(out, "1.5 TB of your 2 TB disk used.") {
		t.Errorf("gateway does not say how full the disk is:\n%s", out)
	}
	if row := rowOf(say(t, env, p, ctx, "ls"), "/data/more.db"); !strings.Contains(row, "600 GB") {
		t.Errorf("ls lists %q", row)
	}
	if out := say(t, env, p, ctx, "cp /data/more.db"); !strings.Contains(out,
		"There is no room on your gateway for /data/more.db: it needs 600 GB, 100 GB more than is free. Delete a copy with `gateway rm <path>`, or buy a bigger disk.") {
		t.Errorf("a copy that does not fit:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cp /data/big.db"); !strings.Contains(out, "coming down") {
		t.Errorf("taking the same copy again, which replaces the one there:\n%s", out)
	}
	untilCopied(t, env, e, now, p)
	if out := say(t, env, p, ctx, "gateway rm /data/big.db"); !strings.Contains(out, "Deleted /data/") {
		t.Fatalf("deleting the copy:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cp /data/more.db"); !strings.Contains(out, "coming down") {
		t.Errorf("a copy that fits once another is deleted:\n%s", out)
	}
	untilCopied(t, env, e, now, p)
	if out := say(t, env, p, ctx, "cp /data/full.db"); !strings.Contains(out, "There is no room on your gateway for /data/full.db: it needs 2 TB, 600 GB more than is free.") {
		t.Errorf("a copy bigger than the room left:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy disk 8"); !strings.Contains(out, "A 8 TB disk is in your gateway.") {
		t.Fatalf("buying a bigger disk:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cp /data/full.db"); !strings.Contains(out, "coming down") {
		t.Errorf("a copy that fits on the bigger disk:\n%s", out)
	}
	untilCopied(t, env, e, now, p)
	if got := used(t, env, p); got != 2_600_000 {
		t.Errorf("the disk holds %d MB, want 2,600,000", got)
	}
}

// TestAFullDiskTakesNothingMore: with no room left, the shop does not install
// a program, and a client sends no evidence, neither with a contract nor
// another copy of it; and a copy coming down holds its room before it lands.
func TestAFullDiskTakesNothingMore(t *testing.T) {
	env, e, now, p := diskSetup(t)
	ctx := context.Background()
	full := func() {
		t.Helper()
		if out := say(t, env, p, ctx, "cp /data/full.db"); !strings.Contains(out, "coming down") {
			t.Fatalf("filling the disk:\n%s", out)
		}
		untilCopied(t, env, e, now, p)
		if got := used(t, env, p); got != 2_000_000 {
			t.Fatalf("the disk holds %d MB, want all 2,000,000", got)
		}
	}
	full()
	if out := say(t, env, p, ctx, "shop buy pass_breaker"); !strings.Contains(out,
		"There is no room on your gateway for PassBreaker v2: it needs 3 MB, and nothing is free.") {
		t.Errorf("buying a program with the disk full:\n%s", out)
	}
	frameOn(t, env, mustRun(t, env, p.AccountID).ID, "payments.csv")
	missions, err := env.Store.MissionsOfRun(ctx, mustRun(t, env, p.AccountID).ID)
	if err != nil {
		t.Fatal(err)
	}
	number := itoa(len(missions))
	if out := say(t, env, p, ctx, "mission accept "+number); !strings.Contains(out,
		"There is no room on your gateway for the client's payments.csv: it needs 1 MB, and nothing is free.") {
		t.Errorf("taking on a contract whose evidence does not fit:\n%s", out)
	}

	// Room made and taken again by a copy still coming down.
	say(t, env, p, ctx, "gateway rm /data/full.db")
	if out := say(t, env, p, ctx, "cp /data/full.db"); !strings.Contains(out, "coming down") {
		t.Fatalf("taking the copy again:\n%s", out)
	}
	if out := say(t, env, p, ctx, "shop buy pass_breaker"); !strings.Contains(out, "it needs 3 MB, and nothing is free.") {
		t.Errorf("buying a program while a copy that fills the disk comes down:\n%s", out)
	}
	untilCopied(t, env, e, now, p)

	// With room, the evidence comes; planted where it does not count, the
	// contract asks for another, which a full disk again refuses.
	say(t, env, p, ctx, "gateway rm /data/full.db")
	if out := say(t, env, p, ctx, "mission accept "+number); !strings.Contains(out, "Taken on") {
		t.Fatalf("taking on the contract with room for its evidence:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cp /data/full.db"); !strings.Contains(out, "it needs 2 TB, 1 MB more than is free.") ||
		!strings.Contains(out, "There is no room") {
		t.Errorf("a copy that does not fit beside the evidence held:\n%s", out)
	}
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, register); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, register)
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "192.0.2.80")
	if out := say(t, env, p, ctx, "plant payments.csv /home/bkeeper"); !strings.Contains(out, "payments.csv is in /home/bkeeper now.") {
		t.Fatalf("planting the evidence among somebody else's files:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.0.30")
	full()
	if out := say(t, env, p, ctx, "mission evidence "+number); !strings.Contains(out,
		"There is no room on your gateway for another payments.csv: it needs 1 MB, and nothing is free.") {
		t.Errorf("asking for another copy of the evidence with the disk full:\n%s", out)
	}
}

// TestWorkBiggerThanTheDiskIsNoWork: a contract to take a file bigger than the
// whole disk is work nobody can do with it, however much they delete first;
// a disk big enough makes it work again.
func TestWorkBiggerThanTheDiskIsNoWork(t *testing.T) {
	env, _, _, p := diskSetup(t)
	run := mustRun(t, env, p.AccountID)
	take := store.Mission{
		RunID: run.ID, Kind: MissionSteal, Target: "depot-vault", File: "/data/everything.db",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 900, State: store.MissionAvailable, CreatedAt: env.Now(),
	}
	k := env.kitOf(run)
	k.reach = map[Layer]int{LayerProxy: 99, LayerFirewall: 99, LayerPassword: 99}
	if env.workable(run, k, take) {
		t.Error("16 TB to take onto a 2 TB disk counts as work")
	}
	k.disk = 32 * world.MBPerTB
	if !env.workable(run, k, take) {
		t.Error("16 TB to take onto a 32 TB disk is no work")
	}
}
