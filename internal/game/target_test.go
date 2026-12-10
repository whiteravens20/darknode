// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/whiteravens20/darknode/internal/store"
)

// lastRun is the run state the browser was last sent, or nil.
func lastRun(out *recorder) *RunView {
	var last *RunView
	for _, s := range out.all() {
		if d, ok := s.delta.(RunDelta); ok {
			last = d.Run
		}
	}
	return last
}

// fileOf finds a file in the server the run state says the player is on.
func fileOf(t *testing.T, v *RunView, path string) FileView {
	t.Helper()
	if v == nil || v.Target == nil {
		t.Fatalf("no server the player is on in %+v", v)
	}
	for _, f := range v.Target.Files {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("%s is not among the files of %s: %+v", path, v.Target.IP, v.Target.Files)
	return FileView{}
}

// actions are the acts a log holds, in order.
func actions(lines []LogLineView) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Action)
	}
	return out
}

// TestThePanelIsToldTheServerItIsOn walks a break-in on the practice machine
// and checks that the panel hears of every change to the files and the log
// of the server, from whichever side it comes: a command the player typed or
// the loop finishing something.
func TestThePanelIsToldTheServerItIsOn(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	p := Player{AccountID: account, Username: "agent"}
	e.Join(account)
	tick := func(n int) {
		for range n {
			*now = now.Add(Tick)
			e.tick(ctx, Tick, env.Now())
		}
	}
	changed := func(line string) {
		t.Helper()
		r, err := env.Execute(ctx, p, line)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		if !r.Changed {
			t.Errorf("%q changed what the panel shows and did not say so:\n%s", line, text(r))
		}
	}

	// Coming up, the server shows nothing yet; once the loop has finished the
	// handshake, its files.
	say(t, env, p, ctx, "connect 10.0.0.1")
	if v, err := env.RunState(ctx, p); err != nil || v.Target != nil {
		t.Fatalf("the files were given before the connection was up: %+v %v", v.Target, err)
	}
	tick(int(Handshake/Tick) + 1)
	if f := fileOf(t, lastRun(out), "/readme.txt"); f.Readable {
		t.Error("a file on a machine nobody has root on was given as readable")
	}
	if lastRun(out).Target.Log != nil {
		t.Error("the log was given without root")
	}

	// Root opens the files and the log.
	if r := say(t, env, p, ctx, "run pass_breaker"); !strings.Contains(r, "PassBreaker") {
		t.Fatalf("run pass_breaker: %s", r)
	}
	tick(25)
	v := lastRun(out)
	if f := fileOf(t, v, "/notes/plans.txt"); !f.Readable || !f.Sensitive {
		t.Errorf("after root the sensitive file is %+v", f)
	}
	if got := actions(v.Target.Log); !slices.Contains(got, ActionConnect) || !slices.Contains(got, ActionRoot) {
		t.Errorf("after root the log holds %v, want the connection and the root", got)
	}

	// A read is written down, and the panel is told.
	changed("cat /readme.txt")
	if v, _ := env.RunState(ctx, p); !slices.Contains(actions(v.Target.Log), ActionRead) {
		t.Errorf("the read is not in the log: %v", actions(v.Target.Log))
	}

	// A copy lands while nobody types: the loop tells the panel.
	if r := say(t, env, p, ctx, "cp /notes/plans.txt"); !strings.Contains(r, "coming down") {
		t.Fatalf("cp: %s", r)
	}
	untilCopied(t, env, e, now, p)
	v = lastRun(out)
	if f := fileOf(t, v, "/notes/plans.txt"); !f.OnGateway {
		t.Error("the copy landed and the file is not marked as taken")
	}
	if !slices.Contains(actions(v.Target.Log), ActionCopy) {
		t.Errorf("the copy is not in the log: %v", actions(v.Target.Log))
	}
	if ls := say(t, env, p, ctx, "ls"); !strings.Contains(ls, "on your gateway") {
		t.Errorf("ls does not say what is taken already:\n%s", ls)
	}

	// Clearing the log and leaving are both news to the panel.
	changed("log wipe")
	tick(100) // ten seconds: a line a second on the starting gateway
	if v, _ := env.RunState(ctx, p); slices.ContainsFunc(v.Target.Log, func(l LogLineView) bool { return l.State == LineStands }) {
		t.Errorf("a line still stands after the wipe: %+v", v.Target.Log)
	}
	changed("disconnect")
	if v, _ := env.RunState(ctx, p); v.Target != nil {
		t.Errorf("after leaving, the server is still given: %+v", v.Target)
	}

	// A public service is up at once, so connecting to it is news straight
	// away: what it publishes can be read without root, the rest cannot.
	changed("connect 10.10.10.50")
	v, err := env.RunState(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if f := fileOf(t, v, "/pub/about.txt"); !f.Readable {
		t.Error("what a public service publishes was given as unreadable")
	}
	if f := fileOf(t, v, "/data/registry.db"); f.Readable {
		t.Error("a sensitive file on a public service was given as readable without root")
	}
}

// TestLosingRootReachesThePanel: an administrator closing the password layer
// takes root off the connection, so the files that needed it and the log go
// out again, shut.
func TestLosingRootReachesThePanel(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	target, _ := env.World.ServerByID("home-bank") // security 5: somebody is watching
	run, err := env.Store.ActiveRun(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	e.Join(account)
	if _, err := e.Connect(account, target, run); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())

	// Root on this connection with the password layer the only one open, so
	// it is the one the administrator closes, and a trace just short of the
	// point where they act.
	e.mu.Lock()
	e.live[account].conn.open[LayerPassword] = true
	e.live[account].conn.Root = true
	e.mu.Unlock()
	e.ArmTrace(account, run)
	e.mu.Lock()
	tr := e.live[account].trace
	if tr == nil || !tr.admin {
		e.mu.Unlock()
		t.Fatal("no trace with an administrator behind it")
	}
	tr.done = tr.total * (AdminClosesLayer - 0.01)
	e.mu.Unlock()

	sent := len(out.all())
	for range 100 {
		*now = now.Add(Tick)
		e.tick(ctx, Tick, env.Now())
		if tr, _ := e.Trace(account); tr == nil || tr.closedLayer {
			break
		}
	}
	var after *RunView
	for _, s := range out.all()[sent:] {
		if d, ok := s.delta.(RunDelta); ok {
			after = d.Run
		}
	}
	if after == nil || after.Connection == nil {
		t.Fatalf("no run state went out after the administrator acted: %+v", after)
	}
	if after.Connection.Root || after.Target == nil || after.Target.Log != nil {
		t.Errorf("after the password layer was closed: root %v, target %+v", after.Connection.Root, after.Target)
	}

	// The administrator then cuts the connection, and the server it was on
	// goes from the run's state with it.
	sent = len(out.all())
	for range 200 {
		*now = now.Add(Tick)
		e.tick(ctx, Tick, env.Now())
		if e.Connection(account) == nil {
			break
		}
	}
	if e.Connection(account) != nil {
		t.Fatal("the administrator never cut the connection")
	}
	after = nil
	for _, s := range out.all()[sent:] {
		if d, ok := s.delta.(RunDelta); ok {
			after = d.Run
		}
	}
	if after == nil || after.Connection != nil || after.Target != nil {
		t.Errorf("after the connection was cut the run went out as %+v", after)
	}
}

// TestTimeLeftGoesOutWhileItRunsDown: the time left on a contract is counted
// in online time, so each time the loop writes that down it sends the run
// again to a player holding a deadline, and only to one.
func TestTimeLeftGoesOutWhileItRunsDown(t *testing.T) {
	env, now, accounts := engineEnv(t, "agent", "other")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	holder, idle := accounts[0], accounts[1]
	run, err := env.Store.ActiveRun(ctx, holder)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: MissionSteal, Target: "fort-main", File: "/data/ledger.db",
		Client: "Somebody", Difficulty: "EASY", Reward: 1200, ReputationGain: 2, Deadline: 72 * GameHour,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}}); err != nil {
		t.Fatal(err)
	}
	missions, err := env.Store.MissionsOfRun(ctx, run.ID)
	if err != nil || len(missions) != 1 {
		t.Fatalf("missions: %+v %v", missions, err)
	}
	if err := env.Store.AcceptMission(ctx, run.ID, missions[0].ID, 0, env.Now(), missions[0].Reward); err != nil {
		t.Fatal(err)
	}

	e.Join(holder)
	e.Join(idle)
	for range 12 {
		*now = now.Add(Tick)
		e.tick(ctx, Tick, env.Now())
	}
	sent := len(out.all())
	e.refreshDeadlines(ctx, e.flush(ctx))
	var to []int64
	for _, s := range out.all()[sent:] {
		if _, ok := s.delta.(RunDelta); ok {
			to = append(to, s.account)
		}
	}
	if !slices.Equal(to, []int64{holder}) {
		t.Errorf("after online time was written down the run went to %v, want only %d", to, holder)
	}
}

// TestAGuestReadsWhatIsPublished: without root a player is a guest, who reads
// what any server publishes under /pub and nothing else there, and changes
// nothing.
func TestAGuestReadsWhatIsPublished(t *testing.T) {
	env, now, accounts := engineEnvIn(t, collegeWorldWith(t, func(s string) string {
		return strings.Replace(s, "      - { path: /pub/courses.txt,", "      - { path: /pub/notice.txt, size_mb: 1, content: \"Open days on Thursdays.\" }\n"+
			"      - { path: /publicity/plan.txt, size_mb: 1, content: \"Next year's posters.\" }\n      - { path: /pub/courses.txt,", 1)
	}), "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	ctx := context.Background()
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, "college-cs"); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "192.0.2.10")
	if out := say(t, env, p, ctx, "cat /pub/notice.txt"); !strings.Contains(out, "Open days on Thursdays.") {
		t.Errorf("a guest reading what is published:\n%s", out)
	}
	// Looking around is safe: no trace, and nothing in the log but the visit.
	if tr, _ := e.Trace(p.AccountID); tr != nil {
		t.Error("reading what is published started the trace")
	}
	lines, err := env.Store.LogsOn(ctx, mustRun(t, env, p.AccountID).ID, "college-cs")
	if err != nil || slices.ContainsFunc(lines, func(l store.LogEntry) bool { return l.Action == ActionRead }) {
		t.Errorf("reading what is published left %+v (%v)", lines, err)
	}
	for line, want := range map[string]string{
		"cat /academic/records.db":            "Not without root here.",
		"rm /pub/notice.txt":                  "Not without root here.",
		"edit " + ivosTranscript + " cs340=A": "Not without root here.",
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s as a guest:\n%s\nwant %q", line, out, want)
		}
	}
	v, err := env.RunState(ctx, p)
	if err != nil || v.Target == nil {
		t.Fatalf("no target in the panel: %+v (%v)", v, err)
	}
	// A public service keeps its secrets behind root too.
	say(t, env, p, ctx, "disconnect")
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, "registry"); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "10.10.10.50")
	if out := say(t, env, p, ctx, "cat /data/registry.db"); !strings.Contains(out, "Not without root here.") {
		t.Errorf("a guest reading a public service's secret:\n%s", out)
	}
	// What needed root still starts the trace when it is read.
	say(t, env, p, ctx, "disconnect")
	rootOn(t, env, p, "college-cs")
	connectTo(t, env, e, now, p, "192.0.2.10")
	say(t, env, p, ctx, "cat /academic/records.db")
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Error("reading what needed root started no trace")
	}
	readable := map[string]bool{}
	for _, f := range v.Target.Files {
		readable[f.Path] = f.Readable
	}
	if !readable["/pub/notice.txt"] || !readable["/pub/courses.txt"] || readable["/publicity/plan.txt"] || readable["/academic/records.db"] || readable[ivosTranscript] {
		t.Errorf("a guest is told these are readable: %v", readable)
	}
}
