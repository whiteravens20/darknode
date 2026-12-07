// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"strings"
	"testing"

	"github.com/whiteravens20/darknode/internal/store"
)

// TestTheGatewayKeepsCopiesUntilTheyAreDeleted: what the player takes stays on
// the gateway, listed with the server it came from, until `gateway rm`
// deletes it; two copies of one path are told apart by address; evidence is
// listed too, but goes only with its contract; and a copy deleted no longer
// delivers a theft.
func TestTheGatewayKeepsCopiesUntilTheyAreDeleted(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	run := mustRun(t, env, account)
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-main", File: "/data/ledger.db",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 600, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	frameOn(t, env, run.ID, "payments.csv")
	say(t, env, p, ctx, "mission accept 1")
	say(t, env, p, ctx, "mission accept 2")
	*now = now.Add(Tick)
	for _, f := range []store.GatewayFile{
		{Server: "fort-main", Path: "/data/ledger.db", SizeMB: 4},
		{Server: "fort-annex", Path: "/pub/notice.txt", SizeMB: 1},
		{Server: register, Path: "/pub/notice.txt", SizeMB: 1},
	} {
		f.CopiedAt = env.Now()
		if err := env.Store.CopyToGateway(ctx, run.ID, f); err != nil {
			t.Fatal(err)
		}
	}

	out := say(t, env, p, ctx, "gateway")
	for _, want := range []string{
		"/data/ledger.db", "from Fort Holdings", "from Fort Holdings, Annex", "from Test Social Register",
		"payments.csv", "evidence for contract #2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("gateway does not say %q:\n%s", want, out)
		}
	}
	for line, want := range map[string]string{
		"gateway rm":                 "Usage",
		"gateway rm /nothing.txt":    "There is no /nothing.txt on your gateway",
		"gateway rm payments.csv":    "evidence a client sent: it goes when the contract does",
		"gateway rm /pub/notice.txt": "from Fort Holdings, Annex (172.16.0.10) and Test Social Register (192.0.2.80)",
	} {
		if got := say(t, env, p, ctx, line); !strings.Contains(got, want) {
			t.Errorf("%q answered:\n%s\nwant %q", line, got, want)
		}
	}
	r, err := env.Execute(ctx, p, "gateway rm /pub/notice.txt 192.0.2.80")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Changed || !strings.Contains(text(r), "Deleted /pub/notice.txt, the copy from Test Social Register.") {
		t.Errorf("deleting one of two copies answered %v:\n%s", r.Changed, text(r))
	}
	views, err := env.gatewayFileViews(ctx, mustRun(t, env, account))
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 2 || views[1] != (GatewayFileView{
		Path: "/pub/notice.txt", SizeMB: 1, From: "Fort Holdings, Annex", FromIP: "172.16.0.10", server: "fort-annex",
	}) {
		t.Errorf("the gateway holds %+v", views)
	}

	say(t, env, p, ctx, "gateway rm /data/ledger.db")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "You do not have /data/ledger.db") {
		t.Errorf("handing in a theft whose copy was deleted:\n%s", out)
	}
}
