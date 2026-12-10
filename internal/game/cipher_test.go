// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/world"
)

// cipherWorld is the test world with an encrypted login on Vault Seven, a
// bank's server of security 7 behind a proxy, and Decipher for sale: its
// first version reaches security 8, its second 9, its third every server.
func cipherWorld(t *testing.T) *world.World {
	t.Helper()
	files := testCatalogue()
	files["software.yaml"] = &fstest.MapFile{Data: []byte(string(files["software.yaml"].Data) + `
  - id: decipher
    name: Decipher
    description: Breaks an encrypted login.
    versions:
      - { version: 1, price: 5000, size_mb: 3, cpu_mhz: 0, ram_mb: 0, reach: 8 }
      - { version: 2, price: 12000, size_mb: 4, cpu_mhz: 0, ram_mb: 0, reach: 9 }
      - { version: 3, price: 25000, size_mb: 5, cpu_mhz: 0, ram_mb: 0 }
`)}
	files["orgs/vault.yaml"] = &fstest.MapFile{Data: []byte(`
id: vault
name: Vault Bank
type: BANK
location: { x: 75, y: 85 }
servers:
  - id: vault-7
    name: Vault Seven
    ip: 172.16.70.7
    security: 7
    encryption: true
    proxy: true
    files:
      - { path: /data/gold.db, size_mb: 2000000, sensitive: true, content: Where the gold is. }
`)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// cipherSetup is an agent in cipherWorld who knows Vault Seven and owns
// Decipher v1.
func cipherSetup(t *testing.T) (*Env, *Engine, *time.Time, Player, *recorder) {
	t.Helper()
	env, now, accounts := engineEnvIn(t, cipherWorld(t), "agent")
	rec := &recorder{}
	e := NewEngine(env, rec, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.LearnServer(ctx, run.ID, "vault-7"); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.InstallSoftware(ctx, run.ID, "decipher", 1); err != nil {
		t.Fatal(err)
	}
	e.Join(p.AccountID)
	return env, e, now, p, rec
}

// login is the encrypted login of the player's connection, as the engine
// keeps it.
func login(e *Engine, p Player) cipherLogin {
	e.mu.Lock()
	defer e.mu.Unlock()
	return *e.live[p.AccountID].conn.cipher
}

// cipherLayer is the encryption layer of the player's connection as the
// browser sees it.
func cipherLayer(t *testing.T, e *Engine, p Player) LayerView {
	t.Helper()
	view := e.ConnectionView(p.AccountID)
	i := slices.IndexFunc(view.Layers, func(l LayerView) bool { return l.Name == "encryption" })
	if i < 0 {
		t.Fatalf("no encryption layer in %+v", view.Layers)
	}
	return view.Layers[i]
}

// TestAnEncryptedLoginIsTracedFromTheConnection: an encrypted login stands
// before every other layer, and the trace runs from the moment of
// connecting, before the player has done anything.
func TestAnEncryptedLoginIsTracedFromTheConnection(t *testing.T) {
	env, e, _, p, _ := cipherSetup(t)
	ctx := context.Background()
	vault, _ := env.World.ServerByID("vault-7")
	if got := probeView(vault).Layers; !slices.Equal(got, []string{"encryption", "proxy", "password"}) {
		t.Errorf("a probe of Vault Seven shows %v", got)
	}
	out := say(t, env, p, ctx, "connect 172.16.70.7")
	if !strings.Contains(out, "The login is encrypted, and the trace runs from now. `cipher` shows it.") {
		t.Errorf("connecting:\n%s", out)
	}
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Error("an encrypted login is not traced from the connection")
	}
}

// TestTheLoginIsTheRunsShiftOfNewWords: the login reads as three words
// shifted along the alphabet by the run's number for the server — the same
// number on every connection, new words each time — and `cipher` and the
// panel show it with the wrong answers it takes.
func TestTheLoginIsTheRunsShiftOfNewWords(t *testing.T) {
	env, e, now, p, _ := cipherSetup(t)
	ctx := context.Background()
	shift := cipherShift(mustRun(t, env, p.AccountID).ID, "vault-7")
	connectTo(t, env, e, now, p, "172.16.70.7")
	first := login(e, p)
	if len(strings.Fields(first.plain)) != 3 || first.text != rotate(first.plain, shift) || first.text == first.plain {
		t.Fatalf("the login is %+v for a shift of %d", first, shift)
	}
	out := say(t, env, p, ctx, "cipher")
	if !strings.Contains(out, "The login of Vault Seven is encrypted: "+first.text) ||
		!strings.Contains(out, "3 wrong answer(s) and Vault Seven cuts you off.") {
		t.Errorf("cipher:\n%s", out)
	}
	if l := cipherLayer(t, e, p); l.Cipher == nil || *l.Cipher != (CipherView{Text: first.text, Left: 3}) {
		t.Errorf("the panel shows the login as %+v", l.Cipher)
	}

	for range 10 {
		say(t, env, p, ctx, "disconnect")
		connectTo(t, env, e, now, p, "172.16.70.7")
		next := login(e, p)
		if next.text != rotate(next.plain, shift) {
			t.Fatalf("the shift changed between connections: %+v", next)
		}
		if next.plain != first.plain {
			return
		}
	}
	t.Error("ten connections met the same words")
}

// TestTheRightPlaintextOpensTheEncryption: before the encryption opens
// nothing behind it can be worked on; the plaintext, however it is typed,
// opens it at once, and Decipher at work there has nothing left to do.
func TestTheRightPlaintextOpensTheEncryption(t *testing.T) {
	env, e, now, p, _ := cipherSetup(t)
	ctx := context.Background()
	connectTo(t, env, e, now, p, "172.16.70.7")
	if out := say(t, env, p, ctx, "run proxy_bypass"); !strings.Contains(out, "Not yet: the encryption layer is outside it and still closed.") {
		t.Errorf("the proxy before the encryption:\n%s", out)
	}
	if out := say(t, env, p, ctx, "run decipher"); !strings.Contains(out, "Decipher v1 running") {
		t.Fatalf("setting Decipher to work:\n%s", out)
	}
	answer := "  " + strings.ToLower(strings.ReplaceAll(login(e, p).plain, " ", "   ")) + " "
	if out := say(t, env, p, ctx, "cipher "+answer); !strings.Contains(out, "The encryption of Vault Seven is open.") {
		t.Fatalf("the plaintext:\n%s", out)
	}
	if l := cipherLayer(t, e, p); !l.Open || l.Cipher != nil {
		t.Errorf("the encryption shows as %+v", l)
	}
	if view := e.ConnectionView(p.AccountID); len(view.Tools) != 0 {
		t.Errorf("Decipher is still at work on an open encryption: %+v", view.Tools)
	}
	if out := say(t, env, p, ctx, "cipher"); !strings.Contains(out, "The encryption is open already.") {
		t.Errorf("cipher once open:\n%s", out)
	}
	if out := say(t, env, p, ctx, "run proxy_bypass"); !strings.Contains(out, "ProxyBypass v1 running") {
		t.Errorf("the proxy once the encryption is open:\n%s", out)
	}
}

// TestThreeWrongAnswersCutTheConnection: a wrong answer counts down to the
// third, when the server cuts the connection, and what the connection left
// in the logs is read as after any other.
func TestThreeWrongAnswersCutTheConnection(t *testing.T) {
	env, e, now, p, _ := cipherSetup(t)
	ctx := context.Background()
	connectTo(t, env, e, now, p, "172.16.70.7")
	if out := say(t, env, p, ctx, "cipher NOT THE WORDS"); !strings.Contains(out, "That is not it. 2 more wrong answer(s) and Vault Seven cuts you off.") {
		t.Errorf("a first wrong answer:\n%s", out)
	}
	if l := cipherLayer(t, e, p); l.Cipher == nil || l.Cipher.Left != 2 {
		t.Errorf("after a wrong answer the panel shows %+v", l.Cipher)
	}
	if out := say(t, env, p, ctx, "cipher NOT THE WORDS"); !strings.Contains(out, "That is not it. 1 more wrong answer(s)") {
		t.Errorf("a second wrong answer:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cipher NOT THE WORDS"); !strings.Contains(out, "3 wrong answers: Vault Seven closed the connection.") {
		t.Errorf("a third wrong answer:\n%s", out)
	}
	if view := e.ConnectionView(p.AccountID); view != nil {
		t.Errorf("the connection outlived the third wrong answer: %+v", view)
	}
	walks, err := env.Store.InvestigationsOfRun(ctx, mustRun(t, env, p.AccountID).ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(walks) != 1 || walks[0].Target != "vault-7" {
		t.Errorf("the connection that was cut left investigations %+v", walks)
	}
}

// TestTheCipherIsRefused: a server without an encrypted login, and a
// connection still coming up.
func TestTheCipherIsRefused(t *testing.T) {
	env, e, now, p, _ := cipherSetup(t)
	ctx := context.Background()
	say(t, env, p, ctx, "connect 172.16.70.7")
	if out := say(t, env, p, ctx, "cipher"); !strings.Contains(out, "The connection is still coming up.") {
		t.Errorf("cipher during the handshake:\n%s", out)
	}
	*now = now.Add(Handshake)
	e.tick(ctx, Tick, env.Now())
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.0.9")
	if out := say(t, env, p, ctx, "cipher"); !strings.Contains(out, "Fort Holdings has no encrypted login.") {
		t.Errorf("cipher without an encrypted login:\n%s", out)
	}
}

// TestDecipherWorksByTheLengthOfTheKey: Decipher's work is CipherBase over
// the 128-bit key of security 7 and 8, doubling to 192 bits at 9 and 256 at
// 10; finished, it opens the encryption.
func TestDecipherWorksByTheLengthOfTheKey(t *testing.T) {
	for security, want := range map[int]time.Duration{7: CipherBase, 8: CipherBase, 9: 2 * CipherBase, 10: 4 * CipherBase} {
		if got := cipherWork(security) / CPURef; got != want.Seconds() {
			t.Errorf("against security %d Decipher works %.0f s at %d MHz, want %.0f", security, got, CPURef, want.Seconds())
		}
	}
	env, e, now, p, _ := cipherSetup(t)
	ctx := context.Background()
	connectTo(t, env, e, now, p, "172.16.70.7")
	if out := say(t, env, p, ctx, "run decipher"); !strings.Contains(out, "Decipher v1 running against Vault Seven — about 40.0 s.") {
		t.Errorf("setting Decipher to work:\n%s", out)
	}
	view := e.ConnectionView(p.AccountID)
	if len(view.Tools) != 1 || view.Tools[0].Left != CipherBase.Seconds() {
		t.Fatalf("Decipher at work: %+v", view.Tools)
	}
	e.mu.Lock()
	t0 := e.live[p.AccountID].conn.tools[0]
	t0.done = t0.work - CPURef*Tick.Seconds()/2
	e.mu.Unlock()
	e.tick(ctx, Tick, env.Now())
	if l := cipherLayer(t, e, p); !l.Open {
		t.Error("Decipher finished and the encryption is shut")
	}
}
