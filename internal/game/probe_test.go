// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// probeSetup starts an engine for one player who has a run and a stream open.
func probeSetup(t *testing.T) (*Env, *Engine, *time.Time, Player, *recorder) {
	t.Helper()
	env, now, accounts := engineEnv(t, "agent")
	rec := &recorder{}
	e := NewEngine(env, rec, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	return env, e, now, p, rec
}

// probed reports whether the run has probed the server.
func probed(t *testing.T, env *Env, p Player, server string) bool {
	t.Helper()
	for _, k := range mustRun(t, env, p.AccountID).Known {
		if k.Server == server {
			return k.Probed
		}
	}
	t.Fatalf("the run does not know %s", server)
	return false
}

// TestAProbeTakesTwoSeconds: AddressProbe looks at a server for two seconds
// before it knows anything, and the browser is told how far it has got.
func TestAProbeTakesTwoSeconds(t *testing.T) {
	env, e, now, p, rec := probeSetup(t)
	ctx := context.Background()
	say(t, env, p, ctx, "probe 172.16.0.1")
	tickFor(env, e, now, ProbeTime-2*Tick)
	if probed(t, env, p, "home-bank") {
		t.Fatal("the server was probed before the probe had its time")
	}
	v, err := env.RunState(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if v.Probe == nil || v.Probe.IP != "172.16.0.1" || v.Probe.Progress < 0.8 || v.Probe.Progress >= 1 {
		t.Errorf("halfway, the state says %+v", v.Probe)
	}
	tickFor(env, e, now, 3*Tick)
	if !probed(t, env, p, "home-bank") {
		t.Fatal("two seconds on, the server is not probed")
	}
	if !alerted(rec, p.AccountID, "Security   5") {
		t.Error("the probe found the server and did not say what it found")
	}
	if v, _ := env.RunState(ctx, p); v.Probe != nil {
		t.Errorf("after the probe the state still says %+v", v.Probe)
	}
}

// TestAProbeLooksAtOneServerAtATime: a second probe while the first runs is
// refused, saying what AddressProbe is looking at; `probe stop` stops it, and
// an address the run does not know is refused at once, as before.
func TestAProbeLooksAtOneServerAtATime(t *testing.T) {
	env, e, now, p, _ := probeSetup(t)
	ctx := context.Background()
	say(t, env, p, ctx, "probe 172.16.0.1")
	if out := say(t, env, p, ctx, "probe 172.16.0.9"); !strings.Contains(out, "AddressProbe is looking at Home Bank (172.16.0.1). Wait for it, or `probe stop`.") {
		t.Errorf("a second probe at once:\n%s", out)
	}
	if out := say(t, env, p, ctx, "probe 10.0.0.9"); !strings.Contains(out, "do not know that address") {
		t.Errorf("a probe of an address nobody gave:\n%s", out)
	}
	if out := say(t, env, p, ctx, "probe stop"); !strings.Contains(out, "AddressProbe stopped.") {
		t.Errorf("stopping it:\n%s", out)
	}
	tickFor(env, e, now, ProbeTime+Tick)
	if probed(t, env, p, "home-bank") {
		t.Error("a probe that was stopped went on")
	}
	if out := say(t, env, p, ctx, "probe stop"); !strings.Contains(out, "not looking at anything") {
		t.Errorf("stopping it twice:\n%s", out)
	}
	if out := say(t, env, p, ctx, "probe 172.16.0.9"); !strings.Contains(out, "looking at") {
		t.Errorf("a probe after the stop:\n%s", out)
	}
}

// TestProbeAllGoesThroughEveryAddressInTurn: `probe all` takes the second
// version; with it AddressProbe goes through every address the run has not
// probed, one after another at the pace of a single probe, and can be cut
// short.
func TestProbeAllGoesThroughEveryAddressInTurn(t *testing.T) {
	env, e, now, p, _ := probeSetup(t)
	ctx := context.Background()
	if out := say(t, env, p, ctx, "probe all"); !strings.Contains(out, "takes AddressProbe v2") {
		t.Errorf("probe all with the first version:\n%s", out)
	}
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.InstallSoftware(ctx, run.ID, probeTool, 2); err != nil {
		t.Fatal(err)
	}
	unprobed := len(run.Known)
	if out := say(t, env, p, ctx, "probe all"); !strings.Contains(out, "going through 7 address(es)") || unprobed != 7 {
		t.Errorf("probe all over %d unprobed addresses:\n%s", unprobed, out)
	}
	count := func() int {
		n := 0
		for _, k := range mustRun(t, env, p.AccountID).Known {
			if k.Probed {
				n++
			}
		}
		return n
	}
	for i := 1; i <= 3; i++ {
		tickFor(env, e, now, ProbeTime)
		if got := count(); got != i {
			t.Fatalf("after %d probes' time, %d address(es) are probed, want %d", i, got, i)
		}
	}
	if out := say(t, env, p, ctx, "probe stop"); !strings.Contains(out, "4 address(es) left unprobed") {
		t.Errorf("stopping it partway:\n%s", out)
	}
	tickFor(env, e, now, 3*ProbeTime)
	if got := count(); got != 3 {
		t.Errorf("after the stop %d address(es) are probed, want the 3 done before it", got)
	}
	say(t, env, p, ctx, "probe all")
	tickFor(env, e, now, 5*ProbeTime)
	if out := say(t, env, p, ctx, "probe all"); !strings.Contains(out, "Every address you know has been probed.") {
		t.Errorf("probe all with nothing left:\n%s", out)
	}
}

// TestTwoProbesStartedAtOnceStartOne: starting the probe is decided and done
// under one lock, so of many asked at once exactly one starts.
func TestTwoProbesStartedAtOnceStartOne(t *testing.T) {
	env, e, _, p, _ := probeSetup(t)
	run := mustRun(t, env, p.AccountID)
	bank, _ := env.World.ServerByID("home-bank")
	var wg sync.WaitGroup
	begin := make(chan struct{})
	errs := make([]error, 16)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-begin
			errs[i] = e.StartProbe(p.AccountID, run.ID, []*world.Server{bank})
		}()
	}
	close(begin)
	wg.Wait()
	started := 0
	for _, err := range errs {
		if err == nil {
			started++
		} else if err != ErrProbeBusy {
			t.Fatalf("a probe was refused for %v", err)
		}
	}
	if started != 1 {
		t.Errorf("%d probes started at once", started)
	}
}

// TestAProbeOutlivingItsRunMarksNothing: a run that ends while AddressProbe is
// at work takes the probe with it; the next run's server stays unprobed and
// nothing is said of it.
func TestAProbeOutlivingItsRunMarksNothing(t *testing.T) {
	env, e, now, p, rec := probeSetup(t)
	ctx := context.Background()
	say(t, env, p, ctx, "probe 172.16.0.1")
	old := mustRun(t, env, p.AccountID)
	if err := env.Store.EndRun(ctx, old.ID, env.Now(), store.OutcomeArrest); err != nil {
		t.Fatal(err)
	}
	if err := env.StartRun(ctx, p); err != nil {
		t.Fatal(err)
	}
	tickFor(env, e, now, ProbeTime+Tick)
	if probed(t, env, p, "home-bank") {
		t.Error("a probe of the run that ended marked the new run's server")
	}
	if alerted(rec, p.AccountID, "PROBE 172.16.0.1") {
		t.Error("a probe of the run that ended told the new run what it found")
	}
}
