// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/auth"
	"github.com/whiteravens20/darknode/internal/config"
	"github.com/whiteravens20/darknode/internal/game"
	"github.com/whiteravens20/darknode/internal/legal"
	"github.com/whiteravens20/darknode/internal/server"
	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/store/storetest"
	"github.com/whiteravens20/darknode/internal/world"
)

// A tiny world, so the test does not depend on the catalogue that ships.
var testWorldFS = fstest.MapFS{
	"world.yaml": {Data: []byte(`
epoch: 2049-01-01T00:00:00Z
start:
  links: [practice, home-bank]
  bank: home-bank
  software: [{ id: pass_breaker, version: 1 }]
`)},
	"software.yaml": {Data: []byte(`
software:
  - id: pass_breaker
    name: PassBreaker
    description: A program.
    versions: [{ version: 1, price: 1000, size_mb: 2, cpu_mhz: 0, ram_mb: 0 }]
`)},
	"orgs/academy.yaml": {Data: []byte(`
id: academy
name: Practice Academy
type: DARKNODE_TEST
location: { x: 10, y: 10 }
servers: [{ id: practice, name: Practice Machine, ip: 10.0.0.1, security: 1 }]
`)},
	"orgs/bank.yaml": {Data: []byte(`
id: bank
name: Home Bank
type: BANK
location: { x: 20, y: 20 }
servers: [{ id: home-bank, name: Home Bank, ip: 172.16.0.1, security: 5 }]
`)},
}

// testServer is a running server with a database of its own, and a clock the
// test moves by hand.
type testServer struct {
	*httptest.Server
	t    *testing.T
	now  time.Time
	http *http.Client
	db   *store.Store
}

// testSecret is the server secret of every test server.
var testSecret = []byte("0123456789abcdef0123456789abcdef")

// newTestServer starts a server; opts change its settings before it starts.
func newTestServer(t *testing.T, opts ...func(*server.Options)) *testServer {
	t.Helper()
	db := storetest.Open(t)
	w, err := world.Load(testWorldFS)
	if err != nil {
		t.Fatal(err)
	}
	ts := &testServer{t: t, now: time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC), db: db}
	now := func() time.Time { return ts.now }

	cfg := config.Config{
		Listen:       ":0",
		Secret:       testSecret,
		Registration: config.RegistrationOpen,
		PowBits:      4, // cheap: the point here is the flow, not the cost
		CookieSecure: false,
	}
	env := &game.Env{
		Store: db,
		World: w,
		Clock: game.Clock{Epoch: w.Epoch, Launched: ts.now},
		Now:   now,
	}
	o := server.Options{
		Config: cfg, Store: db, Game: env,
		// Cheap hashing: these tests check the flow, not the cost of a hash.
		Hasher: auth.NewHasher(auth.Argon2Params{MemoryKiB: 8 * 1024, Time: 1, Threads: 1}, 2),
		Puzzle: auth.NewPuzzle(auth.PuzzleConfig{
			BaseBits: 4, MaxBits: 6, TTL: time.Minute, MinAge: 2 * time.Second,
			MaxOpen: 100, MaxOpenPerKey: 50,
		}),
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Version: "test",
		Now:     now,
	}
	for _, opt := range opts {
		opt(&o)
	}
	srv := server.New(o)

	ts.Server = httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	ts.http = &http.Client{Jar: jar}
	return ts
}

// do sends a request and returns the status and the decoded body.
func (ts *testServer) do(method, path, body string) (int, map[string]any) {
	ts.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, ts.URL+path, reader)
	if err != nil {
		ts.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := ts.http.Do(req)
	if err != nil {
		ts.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

// registerPlayer walks the whole registration: ask for a puzzle, solve it,
// wait out its minimum age, and send the form.
func (ts *testServer) registerPlayer(username, password string) map[string]any {
	ts.t.Helper()
	status, challenge := ts.do(http.MethodPost, "/api/auth/challenge", "{}")
	if status != http.StatusOK {
		ts.t.Fatalf("challenge: %d %v", status, challenge)
	}
	id, _ := challenge["id"].(string)
	bits, _ := challenge["bits"].(float64)
	minAge, _ := challenge["min_age_ms"].(float64)
	if minAge <= 0 {
		ts.t.Fatal("the challenge does not say its minimum age")
	}
	solution := auth.Solve(id, int(bits))

	ts.now = ts.now.Add(time.Duration(minAge) * time.Millisecond)
	body, _ := json.Marshal(map[string]string{
		"username": username, "password": password,
		"challenge": id, "solution": solution, "website": "",
	})
	status, out := ts.do(http.MethodPost, "/api/auth/register", string(body))
	if status != http.StatusOK {
		ts.t.Fatalf("register: %d %v", status, out)
	}
	return out
}

// command runs one terminal line and returns its output as text.
func (ts *testServer) command(line string) string {
	ts.t.Helper()
	body, _ := json.Marshal(map[string]string{"line": line})
	status, out := ts.do(http.MethodPost, "/api/cmd", string(body))
	if status != http.StatusOK {
		ts.t.Fatalf("command %q: %d %v", line, status, out)
	}
	lines, _ := out["lines"].([]any)
	var sb strings.Builder
	for _, l := range lines {
		m, _ := l.(map[string]any)
		text, _ := m["text"].(string)
		sb.WriteString(text + "\n")
	}
	return sb.String()
}

// TestTheWayIn is the milestone's exit path: register, see the session, start
// a run, read its status, sign out.
func TestTheWayIn(t *testing.T) {
	ts := newTestServer(t)

	out := ts.registerPlayer("zero_cool", "a-decent-password")
	codes, _ := out["recovery_codes"].([]any)
	if len(codes) != auth.RecoveryCodeCount {
		t.Fatalf("got %d recovery codes, want %d", len(codes), auth.RecoveryCodeCount)
	}

	status, session := ts.do(http.MethodGet, "/api/session", "")
	if status != http.StatusOK || session["username"] != "zero_cool" {
		t.Fatalf("session: %d %v", status, session)
	}

	if got := ts.command("status"); !strings.Contains(got, "run new") {
		t.Fatalf("status before a run: %q", got)
	}
	if got := ts.command("run new"); !strings.Contains(got, "New run started") {
		t.Fatalf("run new: %q", got)
	}
	got := ts.command("status")
	for _, want := range []string{"zero_cool", "$100 clean", "PassBreaker v1", "2 known servers"} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
	if got := ts.command("servers"); !strings.Contains(got, "10.0.0.1") {
		t.Errorf("servers: %q", got)
	}

	if status, _ := ts.do(http.MethodPost, "/api/auth/logout", ""); status != http.StatusOK {
		t.Fatalf("logout: %d", status)
	}
	if status, _ := ts.do(http.MethodGet, "/api/session", ""); status != http.StatusUnauthorized {
		t.Fatalf("session after signing out: %d", status)
	}
}

func TestSignInAgainKeepsTheRun(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("acid_burn", "a-decent-password")
	ts.command("run new")
	ts.do(http.MethodPost, "/api/auth/logout", "")

	// The name is matched without case.
	status, _ := ts.do(http.MethodPost, "/api/auth/login", `{"username":"ACID_BURN","password":"a-decent-password"}`)
	if status != http.StatusOK {
		t.Fatalf("sign in: %d", status)
	}
	if got := ts.command("status"); !strings.Contains(got, "$100 clean") {
		t.Fatalf("the run did not survive: %q", got)
	}
	if got := ts.command("run new"); !strings.Contains(got, "already have an active run") {
		t.Fatalf("a second run was allowed: %q", got)
	}
}

func TestWrongPasswordAndUnknownNameAnswerAlike(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("player", "a-decent-password")
	ts.do(http.MethodPost, "/api/auth/logout", "")

	_, wrong := ts.do(http.MethodPost, "/api/auth/login", `{"username":"player","password":"not-it"}`)
	_, unknown := ts.do(http.MethodPost, "/api/auth/login", `{"username":"nobody","password":"not-it"}`)
	if wrong["message"] != unknown["message"] || wrong["message"] == "" {
		t.Fatalf("the answers differ: %v vs %v", wrong, unknown)
	}
}

func TestRecoveryCodeWorksOnce(t *testing.T) {
	ts := newTestServer(t)
	out := ts.registerPlayer("player", "a-decent-password")
	codes, _ := out["recovery_codes"].([]any)
	code, _ := codes[0].(string)
	ts.do(http.MethodPost, "/api/auth/logout", "")

	body, _ := json.Marshal(map[string]string{"username": "player", "code": code, "password": "a-brand-new-one"})
	status, result := ts.do(http.MethodPost, "/api/auth/recover", string(body))
	if status != http.StatusOK {
		t.Fatalf("recover: %d %v", status, result)
	}
	if left, _ := result["codes_left"].(float64); int(left) != auth.RecoveryCodeCount-1 {
		t.Errorf("codes left = %v, want %d", result["codes_left"], auth.RecoveryCodeCount-1)
	}
	// The browser is signed in, and the new password works.
	if status, _ := ts.do(http.MethodGet, "/api/session", ""); status != http.StatusOK {
		t.Errorf("not signed in after recovery: %d", status)
	}
	ts.do(http.MethodPost, "/api/auth/logout", "")
	if status, _ := ts.do(http.MethodPost, "/api/auth/login", `{"username":"player","password":"a-brand-new-one"}`); status != http.StatusOK {
		t.Errorf("the new password does not work: %d", status)
	}
	ts.do(http.MethodPost, "/api/auth/logout", "")

	// The same code a second time is refused.
	status, _ = ts.do(http.MethodPost, "/api/auth/recover", string(body))
	if status != http.StatusUnauthorized {
		t.Errorf("a used code was accepted again: %d", status)
	}
}

func TestProtectedEndpointsNeedASession(t *testing.T) {
	ts := newTestServer(t)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/session", ""},
		{http.MethodPost, "/api/cmd", `{"line":"status"}`},
		{http.MethodGet, "/api/commands", ""},
		{http.MethodGet, "/api/stream", ""},
	} {
		if status, _ := ts.do(c.method, c.path, c.body); status != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d, want 401", c.method, c.path, status)
		}
	}
}

// TestTheTerminalIsToldTheCommands: the list a typed line is completed from
// is the server's own table of commands, with what each one needs.
func TestTheTerminalIsToldTheCommands(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("player", "a-decent-password")

	resp, err := ts.http.Get(ts.URL + "/api/commands")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list []game.CommandInfo
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("commands: %d %v", resp.StatusCode, err)
	}
	byName := map[string]game.CommandInfo{}
	for _, c := range list {
		byName[c.Name] = c
	}
	for name, want := range map[string]game.CommandInfo{
		"connect":    {Name: "connect", Usage: "connect <ip>", Needs: "run"},
		"disconnect": {Name: "disconnect", Usage: "disconnect", Needs: "connection"},
		"help":       {Name: "help", Usage: "help", Needs: ""},
		"run":        {Name: "run", Usage: "run new|<program>", Needs: ""},
	} {
		got, ok := byName[name]
		if !ok || got.Usage != want.Usage || got.Needs != want.Needs || got.Summary == "" {
			t.Errorf("%s: %+v, want usage %q and needs %q", name, got, want.Usage, want.Needs)
		}
	}
}

func TestRequestsFromAnotherSiteAreRefused(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("player", "a-decent-password")

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/cmd", strings.NewReader(`{"line":"status"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://somewhere-else.example")
	resp, err := ts.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a request from another site was allowed: %d", resp.StatusCode)
	}
}

func TestSecurityHeadersAndHealth(t *testing.T) {
	ts := newTestServer(t)
	resp, err := ts.http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health: %d", resp.StatusCode)
	}
	for header, want := range map[string]string{
		"Content-Security-Policy": "default-src 'self'",
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "no-referrer",
	} {
		if got := resp.Header.Get(header); !strings.Contains(got, want) {
			t.Errorf("%s = %q, want it to contain %q", header, got, want)
		}
	}
}

// TestTheConfigNamesTheVersionAndTheSource: the start page shows the version
// running and links to its source, which a fork points at its own repository.
func TestTheConfigNamesTheVersionAndTheSource(t *testing.T) {
	ts := newTestServer(t)
	status, out := ts.do(http.MethodGet, "/api/config", "")
	if status != http.StatusOK {
		t.Fatalf("config: %d %v", status, out)
	}
	if out["version"] != "test" {
		t.Errorf("version = %v, want the one the server was built with", out["version"])
	}
	if out["source"] != legal.SourceURL {
		t.Errorf("source = %v, want %q", out["source"], legal.SourceURL)
	}
	if out["registration"] != "open" {
		t.Errorf("registration = %v, want open", out["registration"])
	}
}

func TestBadBodiesAreRefused(t *testing.T) {
	ts := newTestServer(t)
	cases := map[string]struct {
		body        string
		contentType bool
	}{
		"not json":        {"{", true},
		"unknown field":   {`{"username":"a","password":"b","nonsense":1}`, true},
		"no content type": {`{"username":"a","password":"b"}`, false},
		"too large":       {`{"username":"` + strings.Repeat("x", 70*1024) + `"}`, true},
	}
	for name, tc := range cases {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/login", strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if tc.contentType {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := ts.http.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, resp.StatusCode)
		}
	}
}

// sseStream is an open state stream the test reads event by event.
type sseStream struct {
	t     *testing.T
	lines *bufio.Reader
}

// openStream opens the signed-in player's state stream.
func (ts *testServer) openStream() *sseStream {
	ts.t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/stream", nil)
	if err != nil {
		ts.t.Fatal(err)
	}
	resp, err := ts.http.Do(req)
	if err != nil {
		ts.t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		ts.t.Fatalf("open the stream: %d", resp.StatusCode)
	}
	ts.t.Cleanup(func() { resp.Body.Close() })
	return &sseStream{t: ts.t, lines: bufio.NewReader(resp.Body)}
}

// next returns the next event of the stream: its name and its decoded data.
// A stream that says nothing fails the test rather than hanging it.
func (s *sseStream) next() (string, map[string]any) {
	s.t.Helper()
	type event struct {
		kind string
		data map[string]any
	}
	read := make(chan event, 1)
	go func() {
		kind := ""
		for {
			line, err := s.lines.ReadString('\n')
			if err != nil {
				close(read)
				return
			}
			line = strings.TrimRight(line, "\n")
			switch {
			case strings.HasPrefix(line, "event: "):
				kind = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				data := map[string]any{}
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &data); err != nil {
					close(read)
					return
				}
				read <- event{kind: kind, data: data}
				return
			}
		}
	}()
	select {
	case ev, ok := <-read:
		if !ok {
			s.t.Fatal("the stream ended without an event")
		}
		return ev.kind, ev.data
	case <-time.After(5 * time.Second):
		s.t.Fatal("no event arrived on the stream within five seconds")
		return "", nil
	}
}

// commandWithID runs one line under an id of the caller's choosing and
// returns the status and the raw answer.
func (ts *testServer) commandWithID(line, id string) (int, map[string]any) {
	ts.t.Helper()
	body, err := json.Marshal(map[string]string{"line": line, "client_cmd_id": id})
	if err != nil {
		ts.t.Fatal(err)
	}
	return ts.do(http.MethodPost, "/api/cmd", string(body))
}

// answerText joins the lines of a command's answer.
func answerText(out map[string]any) string {
	lines, _ := out["lines"].([]any)
	var sb strings.Builder
	for _, l := range lines {
		m, _ := l.(map[string]any)
		text, _ := m["text"].(string)
		sb.WriteString(text + "\n")
	}
	return sb.String()
}

// TestTheStreamOpensWithASnapshotAndThenSendsDeltas is the stream's whole
// protocol: the state once, then only what changed, numbered so a browser can
// tell that it missed something.
func TestTheStreamOpensWithASnapshotAndThenSendsDeltas(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("zero_cool", "a-decent-password")

	stream := ts.openStream()
	kind, data := stream.next()
	if kind != game.DeltaSnapshot {
		t.Fatalf("the stream opened with a %q event, want %q", kind, game.DeltaSnapshot)
	}
	if seq, _ := data["seq"].(float64); seq != 1 {
		t.Errorf("the snapshot is numbered %v, want 1", data["seq"])
	}
	if account, _ := data["account"].(map[string]any); account["username"] != "zero_cool" {
		t.Errorf("the snapshot is for %v, want zero_cool", account["username"])
	}
	if data["run"] != nil {
		t.Errorf("a new account already has a run: %v", data["run"])
	}
	if _, ok := data["world_time"].(string); !ok {
		t.Errorf("the snapshot carries no world time: %v", data)
	}

	// Starting a run changes the state, so what follows is a run delta — not
	// another snapshot, and not nothing.
	ts.command("run new")
	kind, data = stream.next()
	if kind != game.DeltaRun {
		t.Fatalf("after `run new` the stream sent a %q event, want %q", kind, game.DeltaRun)
	}
	if seq, _ := data["seq"].(float64); seq != 2 {
		t.Errorf("the delta is numbered %v, want 2: it follows the snapshot", data["seq"])
	}
	run, ok := data["run"].(map[string]any)
	if !ok {
		t.Fatalf("the run delta carries no run: %v", data)
	}
	balance, _ := run["balance"].(map[string]any)
	if clean, _ := balance["clean"].(float64); int64(clean) != game.StartBalance {
		t.Errorf("the run starts with %v credits, want %d", balance["clean"], game.StartBalance)
	}
}

// TestAStreamOpensOnTheBoardAsTimeLeftIt: a player who comes back finds the
// board dealt again before the first snapshot — an offer on a file its owner
// no longer keeps withdrawn while they were away.
func TestAStreamOpensOnTheBoardAsTimeLeftIt(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("zero_cool", "a-decent-password")
	ts.command("run new")
	ctx := context.Background()
	account, err := ts.db.AccountByUsername(ctx, "zero_cool")
	if err != nil {
		t.Fatal(err)
	}
	run, err := ts.db.ActiveRun(ctx, account.ID)
	if err != nil || run == nil {
		t.Fatalf("no run: %v", err)
	}
	if err := ts.db.AddMissions(ctx, []store.Mission{{
		RunID: run.ID, Kind: game.MissionSteal, Target: "practice", File: "/gone.txt",
		Client: "Somebody", Difficulty: "TRIVIAL", Reward: 500, ReputationGain: 1,
		State: store.MissionAvailable, CreatedAt: ts.now,
	}}); err != nil {
		t.Fatal(err)
	}

	stream := ts.openStream()
	if kind, _ := stream.next(); kind != game.DeltaSnapshot {
		t.Fatalf("the stream opened with a %q event", kind)
	}
	missions, err := ts.db.MissionsOfRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if missions[0].State != store.MissionWithdrawn {
		t.Errorf("the offer on a file gone is %s once the player is back, want withdrawn", missions[0].State)
	}
}

// TestACommandRunsOnceHoweverOftenItIsSent is what the command id is for. The
// stream is one-way, so a browser whose answer never arrived cannot know
// whether the command ran; sending it again must not run it twice.
func TestACommandRunsOnceHoweverOftenItIsSent(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("zero_cool", "a-decent-password")

	status, first := ts.commandWithID("run new", "9f8c1a2b-run-new")
	if status != http.StatusOK {
		t.Fatalf("the first attempt: %d %v", status, first)
	}
	if !strings.Contains(answerText(first), "New run started") {
		t.Fatalf("the first attempt did not start a run: %q", answerText(first))
	}
	if first["replayed"] != nil {
		t.Errorf("the first attempt was answered as a repeat: %v", first)
	}

	status, again := ts.commandWithID("run new", "9f8c1a2b-run-new")
	if status != http.StatusOK {
		t.Fatalf("the repeat: %d %v", status, again)
	}
	if again["replayed"] != true {
		t.Errorf("the repeat was not marked as one: %v", again)
	}
	if answerText(again) != answerText(first) {
		t.Errorf("the repeat was answered %q, want the first answer %q", answerText(again), answerText(first))
	}

	// The same line under a new id is a new command, and the game answers it
	// as it would any second run: there is already one.
	status, third := ts.commandWithID("run new", "a-different-id")
	if status != http.StatusOK {
		t.Fatalf("the same line under a new id: %d %v", status, third)
	}
	if !strings.Contains(answerText(third), "already have an active run") {
		t.Errorf("a new id answered %q, want the game's refusal of a second run", answerText(third))
	}
}

// TestAnImpossibleCommandIDIsRefused keeps the log that remembers answers from
// being filled with whatever a client makes up.
func TestAnImpossibleCommandIDIsRefused(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("zero_cool", "a-decent-password")

	for _, id := range []string{strings.Repeat("x", 65), "has a space", "new\nline"} {
		status, out := ts.commandWithID("status", id)
		if status != http.StatusBadRequest {
			t.Errorf("the id %q was answered %d %v, want 400", id, status, out)
		}
	}
}

// TestTheStreamFollowsTheConnection is the path from the simulation loop to
// the browser: a command opens a connection, the loop holds it, and the
// stream says so without the page asking.
func TestTheStreamFollowsTheConnection(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("zero_cool", "a-decent-password")

	stream := ts.openStream()
	if kind, _ := stream.next(); kind != game.DeltaSnapshot {
		t.Fatalf("the stream opened with %q", kind)
	}
	ts.command("run new")
	kind, data := stream.next()
	if kind != game.DeltaRun {
		t.Fatalf("after `run new` the stream sent %q", kind)
	}
	run, _ := data["run"].(map[string]any)
	if run["connection"] != nil {
		t.Errorf("a new run is already connected: %v", run["connection"])
	}
	if route, ok := run["route"].([]any); !ok || len(route) != 0 {
		t.Errorf("a new run has a route: %v", run["route"])
	}

	if out := ts.command("connect 10.0.0.1"); !strings.Contains(out, "Connecting to") {
		t.Fatalf("connect: %q", out)
	}
	kind, data = stream.next()
	if kind != game.DeltaConnection {
		t.Fatalf("after `connect` the stream sent %q, want %q", kind, game.DeltaConnection)
	}
	if seq, _ := data["seq"].(float64); seq != 3 {
		t.Errorf("the connection delta is numbered %v, want 3", data["seq"])
	}
	conn, ok := data["connection"].(map[string]any)
	if !ok {
		t.Fatalf("the delta carries no connection: %v", data)
	}
	target, _ := conn["target"].(map[string]any)
	if target["ip"] != "10.0.0.1" {
		t.Errorf("connected to %v, want 10.0.0.1", target["ip"])
	}
	if conn["state"] != string(game.StateConnecting) {
		t.Errorf("the connection is %v, want %s", conn["state"], game.StateConnecting)
	}

	ts.command("disconnect")
	kind, data = stream.next()
	if kind != game.DeltaConnection {
		t.Fatalf("after `disconnect` the stream sent %q", kind)
	}
	if data["connection"] != nil {
		t.Errorf("after disconnecting the stream still reports %v", data["connection"])
	}
}

// solvedChallenge asks for a puzzle and solves it, and returns its id, the
// solution and how long the server wants the form to have taken.
func (ts *testServer) solvedChallenge() (string, string, time.Duration) {
	ts.t.Helper()
	status, challenge := ts.do(http.MethodPost, "/api/auth/challenge", "{}")
	if status != http.StatusOK {
		ts.t.Fatalf("challenge: %d %v", status, challenge)
	}
	id, _ := challenge["id"].(string)
	bits, _ := challenge["bits"].(float64)
	minAge, _ := challenge["min_age_ms"].(float64)
	return id, auth.Solve(id, int(bits)), time.Duration(minAge) * time.Millisecond
}

// post sends one JSON request without failing the test, so that it can run
// beside others in goroutines, and returns the status and the error code.
func (ts *testServer) post(path string, body any) (int, string) {
	return ts.postWith(ts.http, path, body)
}

// postWith is post from the browser c.
func (ts *testServer) postWith(c *http.Client, path string, body any) (int, string) {
	raw, _ := json.Marshal(body)
	resp, err := c.Post(ts.URL+path, "application/json", strings.NewReader(string(raw)))
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	code, _ := out["error"].(string)
	return resp.StatusCode, code
}

// atOnce runs n requests at the same moment and returns their statuses.
func atOnce(n int, send func(i int) int) []int {
	statuses := make([]int, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			statuses[i] = send(i)
		}()
	}
	close(start)
	wg.Wait()
	return statuses
}

func count(statuses []int, status int) int {
	n := 0
	for _, s := range statuses {
		if s == status {
			n++
		}
	}
	return n
}

// TestRegistrationsSentAtOnceKeepToTheLimit sends six registrations from one
// address at the same moment, each with its own solved puzzle. The limit is
// three an hour, and requests that arrive together cannot all pass a check
// nothing has been counted against yet.
func TestRegistrationsSentAtOnceKeepToTheLimit(t *testing.T) {
	ts := newTestServer(t)
	type form struct{ id, solution string }
	var forms []form
	var wait time.Duration
	for range 6 {
		id, solution, minAge := ts.solvedChallenge()
		forms = append(forms, form{id, solution})
		wait = max(wait, minAge)
	}
	ts.now = ts.now.Add(wait)

	statuses := atOnce(len(forms), func(i int) int {
		status, _ := ts.post("/api/auth/register", map[string]string{
			"username": fmt.Sprintf("agent%d", i), "password": "correct horse battery",
			"challenge": forms[i].id, "solution": forms[i].solution,
		})
		return status
	})
	if made, refused := count(statuses, http.StatusOK), count(statuses, http.StatusTooManyRequests); made != 3 || refused != 3 {
		t.Errorf("of six registrations at once %d were made and %d refused (%v), want 3 and 3", made, refused, statuses)
	}
}

// TestARegistrationThatFailsGivesItsPlaceBack: only accounts made count
// against the limit, so a name already taken costs the next try nothing.
func TestARegistrationThatFailsGivesItsPlaceBack(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("agent", "correct horse battery")
	for range 3 {
		if status, code := ts.tryRegister("Agent", "correct horse battery", ""); status != http.StatusConflict {
			t.Fatalf("a taken name: %d %s", status, code)
		}
	}
	ts.registerPlayer("second", "correct horse battery")
	ts.registerPlayer("third", "correct horse battery")
	if status, code := ts.tryRegister("fourth", "correct horse battery", ""); status != http.StatusTooManyRequests {
		t.Errorf("a fourth account in the hour: %d %s, want the limit", status, code)
	}
}

// tryRegister walks a registration with a fresh puzzle and returns the status
// and the error code, without judging them.
func (ts *testServer) tryRegister(username, password, invite string) (int, string) {
	ts.t.Helper()
	body := map[string]string{"username": username, "password": password, "invite": invite}
	if invite == "" {
		id, solution, minAge := ts.solvedChallenge()
		ts.now = ts.now.Add(minAge)
		body["challenge"], body["solution"] = id, solution
	}
	return ts.post("/api/auth/register", body)
}

// TestSignInsSentAtOnceAreSlowedDown sends twelve wrong passwords for one
// account at the same moment. Three are free, and the rest have to wait,
// however the requests interleave.
func TestSignInsSentAtOnceAreSlowedDown(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("agent", "correct horse battery")
	attacker := ts.stranger() // a browser that never signed in to the account
	statuses := atOnce(12, func(i int) int {
		status, _ := ts.postWith(attacker, "/api/auth/login", map[string]string{
			"username": "agent", "password": fmt.Sprintf("wrong guess %d", i),
		})
		return status
	})
	if checked := count(statuses, http.StatusUnauthorized); checked != 3 {
		t.Errorf("of twelve wrong passwords at once %d were checked (%v), want the 3 free ones", checked, statuses)
	}
}

// TestAnInviteIsCheckedBeforeTheName: on an invite-only instance a code that
// does not work is refused before anything else, so without one nothing says
// which names are taken, and wrong codes are slowed down.
func TestAnInviteIsCheckedBeforeTheName(t *testing.T) {
	ts := newTestServer(t, func(o *server.Options) { o.Config.Registration = config.RegistrationInvite })
	ctx := context.Background()
	if _, err := ts.db.CreateAccount(ctx, store.NewAccount{
		Username: "taken", PasswordHash: "x", SessionHash: []byte("s"),
		SessionStarted: ts.now, SessionExpires: ts.now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	for i := range 3 {
		if status, code := ts.tryRegister("taken", "correct horse battery", "AAAA-BBBB-CCCC"); status != http.StatusForbidden || code != "invite" {
			t.Fatalf("wrong code %d for a taken name: %d %s, want 403 invite", i+1, status, code)
		}
	}
	if status, _ := ts.tryRegister("newcomer", "correct horse battery", "AAAA-BBBB-CCCC"); status != http.StatusTooManyRequests {
		t.Errorf("a fourth wrong code right after the others: %d, want to be slowed down", status)
	}

	code := auth.NewCode()
	normalized, err := auth.NormalizeCode(code)
	if err != nil {
		t.Fatal(err)
	}
	if err := ts.db.CreateInvites(ctx, [][]byte{auth.CodeMAC(testSecret, auth.InviteCode, normalized)}); err != nil {
		t.Fatal(err)
	}
	ts.now = ts.now.Add(time.Minute)
	if status, why := ts.tryRegister("taken", "correct horse battery", code); status != http.StatusConflict {
		t.Errorf("a taken name with a working code: %d %s, want 409", status, why)
	}
	if status, why := ts.tryRegister("newcomer", "correct horse battery", code); status != http.StatusOK {
		t.Fatalf("a working code: %d %s", status, why)
	}
	if status, why := ts.tryRegister("another", "correct horse battery", code); status != http.StatusForbidden {
		t.Errorf("a used code: %d %s, want 403", status, why)
	}
}

// TestNamesAreASCIILettersAndDigits: a digit of another script looks like an
// ASCII one, and a name made with it would pass for somebody else's.
func TestNamesAreASCIILettersAndDigits(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("agent3", "correct horse battery")
	for _, name := range []string{"agent\uff13", "agent\u0663", "\u0430gent"} {
		if status, code := ts.tryRegister(name, "correct horse battery", ""); status != http.StatusBadRequest || code != "username" {
			t.Errorf("%q: %d %s, want 400 username", name, status, code)
		}
	}
}

// TestAStreamEndsWhenItsSessionIsGone: a session can end where the stream
// cannot hear of it, such as the operator's recovery reset from another
// process. The stream reads its session again and ends.
func TestAStreamEndsWhenItsSessionIsGone(t *testing.T) {
	ts := newTestServer(t, func(o *server.Options) { o.StreamPing = 50 * time.Millisecond })
	ts.registerPlayer("agent", "correct horse battery")
	stream := ts.openStream()
	if kind, _ := stream.next(); kind != "snapshot" {
		t.Fatalf("the stream opened with %q", kind)
	}
	acct, err := ts.db.AccountByUsername(context.Background(), "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := ts.db.ReplaceRecoveryCodes(context.Background(), acct.ID, nil); err != nil {
		t.Fatal(err)
	}
	if kind, _ := stream.next(); kind != "ended" {
		t.Errorf("after the session was ended the stream sent %q, want ended", kind)
	}
}

// stranger returns another browser: a client with cookies of its own.
func (ts *testServer) stranger() *http.Client {
	ts.t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		ts.t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

// signIn tries a name and a password from the browser c.
func (ts *testServer) signIn(c *http.Client, username, password string) int {
	status, _ := ts.postWith(c, "/api/auth/login", map[string]string{"username": username, "password": password})
	return status
}

// TestAPlayerCannotBeKeptOutFromElsewhere: wrong passwords sent in a player's
// name from another browser slow down every browser that has not signed in to
// the account, but not the player's own, which carries the mark of its last
// sign-in.
func TestAPlayerCannotBeKeptOutFromElsewhere(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("agent", "correct horse battery")
	if status, _ := ts.do(http.MethodPost, "/api/auth/logout", "{}"); status != http.StatusOK {
		t.Fatalf("sign out: %d", status)
	}

	attacker := ts.stranger()
	for i := range 12 {
		ts.signIn(attacker, "agent", fmt.Sprintf("wrong guess %d", i))
	}
	if status := ts.signIn(attacker, "agent", "correct horse battery"); status != http.StatusTooManyRequests {
		t.Errorf("a browser that never signed in, after the failures: %d, want to be slowed down", status)
	}
	if status := ts.signIn(ts.http, "agent", "correct horse battery"); status != http.StatusOK {
		t.Errorf("the player's own browser was kept out by somebody else's failures: %d", status)
	}
}

// TestAKnownBrowserMarkHelpsOnlyItsOwnAccount: a mark is bound to the account
// it was given for, and is worth nothing for another.
func TestAKnownBrowserMarkHelpsOnlyItsOwnAccount(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("victim", "correct horse battery")
	ts.registerPlayer("agent", "correct horse battery") // this browser's mark is now agent's

	attacker := ts.stranger()
	for i := range 12 {
		ts.signIn(attacker, "victim", fmt.Sprintf("wrong guess %d", i))
	}
	if status := ts.signIn(ts.http, "victim", "correct horse battery"); status != http.StatusTooManyRequests {
		t.Errorf("agent's mark let a browser past victim's slow-down: %d", status)
	}
}

// TestAKnownBrowserIsSlowedByItsOwnFailures: the mark spares a browser the
// failures of others, not its own.
func TestAKnownBrowserIsSlowedByItsOwnFailures(t *testing.T) {
	ts := newTestServer(t)
	ts.registerPlayer("agent", "correct horse battery")
	for i := range 5 {
		if status := ts.signIn(ts.http, "agent", fmt.Sprintf("wrong guess %d", i)); status != http.StatusUnauthorized {
			t.Fatalf("free failure %d of the known browser: %d", i+1, status)
		}
	}
	if status := ts.signIn(ts.http, "agent", "wrong guess 6"); status != http.StatusTooManyRequests {
		t.Errorf("a sixth failure right after, from the known browser: %d, want to be slowed down", status)
	}
}

// TestAMarkEndsWithThePasswordItWasGivenUnder: a recovery sets a new password,
// and every mark given under the old one stops counting, so marks gathered by
// somebody who once knew the password are worth nothing afterwards. The
// browser that recovered the account gets a mark of its own.
func TestAMarkEndsWithThePasswordItWasGivenUnder(t *testing.T) {
	ts := newTestServer(t)
	registered := ts.registerPlayer("agent", "correct horse battery")
	codes, _ := registered["recovery_codes"].([]any)
	code, _ := codes[0].(string)

	recovering := ts.stranger()
	if status, why := ts.postWith(recovering, "/api/auth/recover", map[string]string{
		"username": "agent", "code": code, "password": "a new password entirely",
	}); status != http.StatusOK {
		t.Fatalf("recover: %d %s", status, why)
	}

	attacker := ts.stranger()
	for i := range 12 {
		ts.signIn(attacker, "agent", fmt.Sprintf("wrong guess %d", i))
	}
	if status := ts.signIn(ts.http, "agent", "a new password entirely"); status != http.StatusTooManyRequests {
		t.Errorf("a mark given under the old password still let a browser past the slow-down: %d", status)
	}
	if status := ts.signIn(recovering, "agent", "a new password entirely"); status != http.StatusOK {
		t.Errorf("the browser that recovered the account was kept out: %d", status)
	}
}
