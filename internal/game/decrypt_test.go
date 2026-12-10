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

// decryptWorld is the test world with the Decrypter's reach as shipped — the
// first version up to security 4, a later one on any — and two vaults with an
// encrypted file each: one at the first version's limit, one beyond it.
func decryptWorld(t *testing.T) *world.World {
	t.Helper()
	files := testCatalogue()
	text := string(files["software.yaml"].Data)
	old := "    versions: [{ version: 1, price: 3000, size_mb: 3, cpu_mhz: 3000, ram_mb: 8192 }]\n"
	if !strings.Contains(text, old) {
		t.Fatal("the test catalogue's Decrypter is not as this test expects")
	}
	text = strings.Replace(text, old, `    versions:
      - { version: 1, price: 3000, size_mb: 3, cpu_mhz: 3000, ram_mb: 8192, reach: 4 }
      - { version: 2, price: 7000, size_mb: 4, cpu_mhz: 3000, ram_mb: 8192 }
`, 1)
	files["software.yaml"] = &fstest.MapFile{Data: []byte(text)}
	files["orgs/vaults.yaml"] = &fstest.MapFile{Data: []byte(`
id: vaults
name: Vaults
type: CORPORATE
location: { x: 70, y: 70 }
servers:
  - id: edge
    name: Edge Vault
    ip: 172.16.9.4
    security: 4
    files:
      - { path: /plans.doc, size_mb: 200000, encrypted: true, sensitive: true, content: The plans the vault keeps. }
      - { path: /notice.txt, size_mb: 1, content: Nothing to hide here. }
  - id: deep
    name: Deep Vault
    ip: 172.16.9.6
    security: 6
    location: { x: 80, y: 80 }
    files:
      - { path: /deep.doc, size_mb: 2, encrypted: true, content: Deeper still. }
`)}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// decryptSetup is an agent in decryptWorld who knows both vaults and owns the
// Decrypter in the version given, none for 0, with money for the gateway the
// program asks for. A second agent plays beside them.
func decryptSetup(t *testing.T, version int) (*Env, *Engine, *time.Time, Player, *recorder) {
	t.Helper()
	env, now, accounts := engineEnvIn(t, decryptWorld(t), "agent", "other")
	rec := &recorder{}
	e := NewEngine(env, rec, quietLogger())
	ctx := context.Background()
	p := Player{AccountID: accounts[0], Username: "agent"}
	run := mustRun(t, env, p.AccountID)
	for _, id := range []string{"edge", "deep"} {
		if err := env.Store.LearnServer(ctx, run.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.Store.Credit(ctx, run.ID, 100_000, 0); err != nil {
		t.Fatal(err)
	}
	if version > 0 {
		if err := env.Store.InstallSoftware(ctx, run.ID, decrypter, version); err != nil {
			t.Fatal(err)
		}
	}
	e.Join(p.AccountID)
	return env, e, now, p, rec
}

// equip puts a processor and memory in the gateway: the Decrypter asks for
// 3.0 GHz and 8 GB.
func equip(t *testing.T, env *Env, p Player, mhz, mb int) {
	t.Helper()
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if _, _, err := env.Store.BuyCPU(ctx, run.ID, mhz, store.Price{}, watch); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.Store.BuyRAM(ctx, run.ID, mb, store.Price{}, watch); err != nil {
		t.Fatal(err)
	}
}

// rootOn gives the agent root on servers, as a password broken earlier would.
func rootOn(t *testing.T, env *Env, p Player, servers ...string) {
	t.Helper()
	for _, id := range servers {
		if err := env.Store.GrantRoot(context.Background(), mustRun(t, env, p.AccountID).ID, id, env.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

// connectTo connects to a server and lets the handshake pass.
func connectTo(t *testing.T, env *Env, e *Engine, now *time.Time, p Player, ip string) {
	t.Helper()
	say(t, env, p, context.Background(), "connect "+ip)
	*now = now.Add(Handshake)
	e.tick(context.Background(), Tick, env.Now())
}

// decryptions are the run's DECRYPT lines in a server's log.
func decryptions(t *testing.T, env *Env, p Player, server string) []store.LogEntry {
	t.Helper()
	entries, err := env.Store.LogsOn(context.Background(), mustRun(t, env, p.AccountID).ID, server)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.LogEntry
	for _, entry := range entries {
		if entry.Action == ActionDecrypt {
			out = append(out, entry)
		}
	}
	return out
}

// TestTheDecrypterMakesAFileReadable: the Decrypter works through a file on
// the processor's time — 19 ms a gigabyte at 2.0 GHz, so a 200 GB file takes
// about two and a half seconds on 3.0 GHz — starts the trace as it begins,
// and once it is done the file reads plain for this run and nobody else's,
// with a line in the server's log that was not there while it worked.
func TestTheDecrypterMakesAFileReadable(t *testing.T) {
	env, e, now, p, rec := decryptSetup(t, 1)
	ctx := context.Background()
	equip(t, env, p, 3000, 8192)
	rootOn(t, env, p, "edge")
	connectTo(t, env, e, now, p, "172.16.9.4")

	if out := say(t, env, p, ctx, "cat /plans.doc"); !strings.Contains(out, "The file is encrypted. `decrypt /plans.doc` sets a Decrypter to work on it.") {
		t.Errorf("reading the encrypted file:\n%s", out)
	}
	if tr, _ := e.Trace(p.AccountID); tr != nil {
		t.Fatal("a trace before anything was done")
	}
	if out := say(t, env, p, ctx, "decrypt /plans.doc"); !strings.Contains(out, "Decrypter v1 set to work on /plans.doc (200 GB) — about 2.5 s.") {
		t.Errorf("setting the Decrypter to work:\n%s", out)
	}
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Error("decrypting a file of the server did not start the trace")
	}
	if view := e.ConnectionView(p.AccountID); view == nil || len(view.Tools) != 1 || view.Tools[0].ID != decrypter {
		t.Errorf("the Decrypter is not at work on the connection: %+v", view)
	}
	if out := say(t, env, p, ctx, "decrypt /plans.doc"); !strings.Contains(out, "The Decrypter is already at work here.") {
		t.Errorf("setting it to work twice:\n%s", out)
	}

	tickFor(env, e, now, 2400*time.Millisecond)
	if out := say(t, env, p, ctx, "cat /plans.doc"); !strings.Contains(out, "The file is encrypted.") {
		t.Errorf("the file reads before the Decrypter is done:\n%s", out)
	}
	if got := decryptions(t, env, p, "edge"); len(got) != 0 {
		t.Errorf("the log has the decryption before it is done: %+v", got)
	}

	tickFor(env, e, now, time.Second)
	if !alerted(rec, p.AccountID, "Decrypter v1 finished: /plans.doc on Edge Vault reads plain now.") {
		t.Error("the player is not told the Decrypter finished")
	}
	if out := say(t, env, p, ctx, "cat /plans.doc"); !strings.Contains(out, "The plans the vault keeps.") {
		t.Errorf("the decrypted file does not read:\n%s", out)
	}
	if out := say(t, env, p, ctx, "ls"); !strings.Contains(out, "decrypted by you") || strings.Contains(out, "encrypted,") {
		t.Errorf("ls does not show the file decrypted:\n%s", out)
	}
	edge, _ := env.World.ServerByID("edge")
	views, err := env.filesOn(ctx, mustRun(t, env, p.AccountID), edge, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.Path == "/plans.doc" && (v.Encrypted || !v.Decrypted) {
			t.Errorf("the panel is shown the file as %+v", v)
		}
		if v.Path == "/notice.txt" && v.Decrypted {
			t.Errorf("a file never decrypted is shown decrypted: %+v", v)
		}
	}
	if got := decryptions(t, env, p, "edge"); len(got) != 1 || got[0].Severity != 2 {
		t.Errorf("the log keeps %+v of the decryption, want one line of severity 2", got)
	}

	them, err := env.Store.AccountByUsername(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := env.filesOnServer(ctx, mustRun(t, env, them.ID), edge)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range theirs {
		if f.Path == "/plans.doc" && !f.Encrypted {
			t.Error("the file reads plain for another run too")
		}
	}
}

// TestTheDecrypterIsRefused: what reading a file needs, a file that is
// encrypted, the program, and the processor and memory it asks for; and a
// version reaches only so far, without the refusal telling how far the
// server is. A refusal sets nothing to work and starts no trace.
func TestTheDecrypterIsRefused(t *testing.T) {
	ctx := context.Background()
	refused := func(t *testing.T, env *Env, e *Engine, p Player, line, want string) {
		t.Helper()
		out := say(t, env, p, ctx, line)
		if !strings.Contains(out, want) {
			t.Errorf("%s:\n%s\nwant %q", line, out, want)
		}
		if view := e.ConnectionView(p.AccountID); view != nil && len(view.Tools) != 0 {
			t.Errorf("%s: a refused Decrypter is at work: %+v", line, view.Tools)
		}
		if tr, _ := e.Trace(p.AccountID); tr != nil {
			t.Errorf("%s: a refusal started the trace", line)
		}
	}

	t.Run("without root", func(t *testing.T) {
		env, e, now, p, _ := decryptSetup(t, 1)
		equip(t, env, p, 3000, 8192)
		connectTo(t, env, e, now, p, "172.16.9.4")
		refused(t, env, e, p, "decrypt /plans.doc", "Not without root here.")
	})
	t.Run("a plain file", func(t *testing.T) {
		env, e, now, p, _ := decryptSetup(t, 1)
		equip(t, env, p, 3000, 8192)
		rootOn(t, env, p, "edge")
		connectTo(t, env, e, now, p, "172.16.9.4")
		refused(t, env, e, p, "decrypt /notice.txt", "/notice.txt is not encrypted: `cat` reads it.")
		refused(t, env, e, p, "decrypt /nothing.doc", `No file at "/nothing.doc".`)
	})
	t.Run("without the program", func(t *testing.T) {
		env, e, now, p, _ := decryptSetup(t, 0)
		equip(t, env, p, 3000, 8192)
		rootOn(t, env, p, "edge")
		connectTo(t, env, e, now, p, "172.16.9.4")
		refused(t, env, e, p, "decrypt /plans.doc", "That needs Decrypter, which you do not have.")
	})
	t.Run("on the starting gateway", func(t *testing.T) {
		env, e, now, p, _ := decryptSetup(t, 1)
		rootOn(t, env, p, "edge")
		connectTo(t, env, e, now, p, "172.16.9.4")
		refused(t, env, e, p, "decrypt /plans.doc", "The Decrypter needs a faster processor than this gateway has.")
	})
	t.Run("with too little memory", func(t *testing.T) {
		env, e, now, p, _ := decryptSetup(t, 1)
		equip(t, env, p, 3000, 4096)
		rootOn(t, env, p, "edge")
		connectTo(t, env, e, now, p, "172.16.9.4")
		refused(t, env, e, p, "decrypt /plans.doc", "The Decrypter needs more memory than this gateway has.")
	})
	t.Run("beyond the reach", func(t *testing.T) {
		env, e, now, p, _ := decryptSetup(t, 1)
		equip(t, env, p, 3000, 8192)
		rootOn(t, env, p, "deep")
		connectTo(t, env, e, now, p, "172.16.9.6")
		refused(t, env, e, p, "decrypt /deep.doc",
			"Decrypter v1 works on servers up to security 4, and this one is beyond it. `shop` sells versions that reach further.")
		if out := say(t, env, p, ctx, "decrypt /deep.doc"); strings.Contains(out, "security 6") {
			t.Errorf("the refusal tells the security a probe would:\n%s", out)
		}
		if err := env.Store.InstallSoftware(ctx, mustRun(t, env, p.AccountID).ID, decrypter, 2); err != nil {
			t.Fatal(err)
		}
		if out := say(t, env, p, ctx, "decrypt /deep.doc"); !strings.Contains(out, "Decrypter v2 set to work on /deep.doc") {
			t.Errorf("the second version on security 6:\n%s", out)
		}
	})
}

// TestADecryptionLeftUnfinishedIsLost: leaving before the Decrypter is done
// takes it off with the connection, and the file stays encrypted.
func TestADecryptionLeftUnfinishedIsLost(t *testing.T) {
	env, e, now, p, rec := decryptSetup(t, 1)
	ctx := context.Background()
	equip(t, env, p, 3000, 8192)
	rootOn(t, env, p, "edge")
	connectTo(t, env, e, now, p, "172.16.9.4")
	say(t, env, p, ctx, "decrypt /plans.doc")
	tickFor(env, e, now, 1200*time.Millisecond)
	say(t, env, p, ctx, "disconnect")
	tickFor(env, e, now, 10*time.Second)

	connectTo(t, env, e, now, p, "172.16.9.4")
	if out := say(t, env, p, ctx, "cat /plans.doc"); !strings.Contains(out, "The file is encrypted.") {
		t.Errorf("half a decryption made the file readable:\n%s", out)
	}
	if alerted(rec, p.AccountID, "reads plain now") {
		t.Error("the player is told a decryption they walked away from finished")
	}
	if got := decryptions(t, env, p, "edge"); len(got) != 0 {
		t.Errorf("the log keeps a decryption that never finished: %+v", got)
	}
}

// TestAFileDestroyedWhileItIsDecryptedTakesTheWorkWithIt: the Decrypter has
// nothing to show for a file destroyed under it, and says so.
func TestAFileDestroyedWhileItIsDecryptedTakesTheWorkWithIt(t *testing.T) {
	env, e, now, p, rec := decryptSetup(t, 1)
	ctx := context.Background()
	equip(t, env, p, 3000, 8192)
	rootOn(t, env, p, "edge")
	connectTo(t, env, e, now, p, "172.16.9.4")
	say(t, env, p, ctx, "decrypt /plans.doc")
	tickFor(env, e, now, 2*time.Second)
	if out := say(t, env, p, ctx, "rm /plans.doc"); strings.Contains(out, "needs") {
		t.Fatalf("destroying the file:\n%s", out)
	}
	tickFor(env, e, now, 7*time.Second)

	if !alerted(rec, p.AccountID, "Decrypter v1 came to nothing: /plans.doc was destroyed while it worked.") {
		t.Error("the player is not told the work came to nothing")
	}
	if alerted(rec, p.AccountID, "reads plain now") {
		t.Error("the player is told a destroyed file reads plain")
	}
	decrypted, err := env.Store.DecryptedFiles(ctx, mustRun(t, env, p.AccountID).ID, "edge")
	if err != nil {
		t.Fatal(err)
	}
	if decrypted["/plans.doc"] {
		t.Error("a file destroyed under the Decrypter is written down as decrypted")
	}
	if got := decryptions(t, env, p, "edge"); len(got) != 0 {
		t.Errorf("the log keeps a decryption of a file that was gone: %+v", got)
	}

	// Back from its owner's backup a day of play later, it is encrypted as
	// it was, and the Decrypter works on it as on any.
	play(t, env, p.AccountID, BackupAfter)
	say(t, env, p, ctx, "decrypt /plans.doc")
	tickFor(env, e, now, 9*time.Second)
	if !alerted(rec, p.AccountID, "Decrypter v1 finished: /plans.doc on Edge Vault reads plain now.") {
		t.Error("the file back from the backup could not be decrypted")
	}

	// Destroyed once decrypted, what comes back is the owner's own copy:
	// encrypted again.
	say(t, env, p, ctx, "rm /plans.doc")
	play(t, env, p.AccountID, BackupAfter)
	if out := say(t, env, p, ctx, "cat /plans.doc"); !strings.Contains(out, "The file is encrypted.") {
		t.Errorf("the owner's copy of a file the run decrypted reads:\n%s", out)
	}
	if out := say(t, env, p, ctx, "ls"); strings.Contains(out, "decrypted by you") {
		t.Errorf("the owner's copy is shown decrypted:\n%s", out)
	}
}
