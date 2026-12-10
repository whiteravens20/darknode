// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// cityPolice is the test world's city police: a records server keeping two
// people's criminal records, put back from its archive a day after a
// change, which a file of the records server names.
const cityPolice = `
id: police
name: City Police
type: CRIMINAL_DATABASE
faction: GOVERNMENT
location: { x: 10, y: 85 }
servers:
  - id: police-records
    name: City Police, Records
    ip: 172.16.40.1
    security: 5
    files:
      - { path: /records/criminal.db, size_mb: 500000, sensitive: true, content: Everybody on file. }
      - { path: /sys/backup.cfg, size_mb: 1, content: "Nightly copy of the records to the archive.", reveals: [police-archive] }
    criminal:
      file: /records/criminal.db
      backup: { server: police-archive, file: /backup/criminal.db }
      list:
        - { person: Owen Pryce, entries: ["2047-03 theft of a vehicle", "2048-11 assault"] }
        - { person: Tilda Vale, entries: ["2046-08 fraud"] }
  - id: police-archive
    name: City Police, Archive
    ip: 172.16.40.7
    security: 4
    location: { x: 18, y: 92 }
    files:
      - { path: /backup/criminal.db, size_mb: 200000, sensitive: true, content: Last night's copy of everybody on file. }
      - { path: /sys/restore.cfg, size_mb: 1, content: "The records terminal is put back from here a day after a change." }
`

// policeWorldWith is the test world with the city police, its file changed
// by edit.
func policeWorldWith(t *testing.T, edit func(string) string) *world.World {
	t.Helper()
	files := testCatalogue()
	files["orgs/police.yaml"] = &fstest.MapFile{Data: []byte(edit(cityPolice))}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// policeSetup is an agent in the police world, with root held on the
// records server and the archive, knowing the records server, and connected
// to it.
func policeSetup(t *testing.T) (*Env, *Engine, *time.Time, Player) {
	t.Helper()
	env, now, accounts := engineEnvIn(t, policeWorldWith(t, func(s string) string { return s }), "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	if err := env.Store.LearnServer(context.Background(), mustRun(t, env, p.AccountID).ID, "police-records"); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "police-records", "police-archive")
	connectTo(t, env, e, now, p, "172.16.40.1")
	return env, e, now, p
}

// TestARecordIsClearedWhereItIsKeptAndOnItsBackup: the records file lists
// who is on file and for what; `record clear` clears a record with root, a
// loud line in the log that starts the trace. Cleared there alone, the
// record is put back from the backup a game day of play later; cleared on
// the backup too, it stays cleared. The records server's own files name the
// archive.
func TestARecordIsClearedWhereItIsKeptAndOnItsBackup(t *testing.T) {
	env, e, now, p := policeSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	out := say(t, env, p, ctx, "cat /records/criminal.db")
	for _, want := range []string{"Everybody on file.", "Owen Pryce", "2047-03 theft of a vehicle; 2048-11 assault", "Tilda Vale", "on file",
		"`record clear <person>` clears one. City Police puts its records back from a backup a day after a change."} {
		if !strings.Contains(out, want) {
			t.Errorf("the records lack %q:\n%s", want, out)
		}
	}
	if out := say(t, env, p, ctx, "cat /sys/backup.cfg"); !strings.Contains(out, "You note the address of City Police, Archive: 172.16.40.7.") ||
		strings.Contains(out, "Owen Pryce") {
		t.Errorf("the backup's configuration:\n%s", out)
	}
	if out := say(t, env, p, ctx, "record clear owen pryce"); !strings.Contains(out, "Owen Pryce's record is cleared here.") ||
		!strings.Contains(out, "City Police puts its records back from a backup a day after a change: clear it there too, or it is back in 1d 00h 00m of play.") {
		t.Fatalf("clearing the record:\n%s", out)
	}
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Error("clearing a record started no trace")
	}
	lines, err := env.Store.LogsOn(ctx, run.ID, "police-records")
	if err != nil || !slices.ContainsFunc(lines, func(l store.LogEntry) bool { return l.Action == ActionClear && l.Severity == 3 }) {
		t.Errorf("the records server's log holds %+v (%v)", lines, err)
	}
	if out := say(t, env, p, ctx, "cat /records/criminal.db"); !strings.Contains(out, "cleared, back from the backup in 1d 00h 00m") {
		t.Errorf("the records after clearing one:\n%s", out)
	}
	if out := say(t, env, p, ctx, "record clear Owen Pryce"); !strings.Contains(out, "Owen Pryce's record is cleared here already.") {
		t.Errorf("clearing it twice:\n%s", out)
	}

	// A day of play on, the backup has put it back. Root won a day ago has
	// run out with it, and is won again.
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, BackupAfter); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "police-records", "police-archive")
	if row := rowOf(say(t, env, p, ctx, "cat /records/criminal.db"), "Owen Pryce"); !strings.HasSuffix(row, "on file") {
		t.Errorf("Owen Pryce's row a day on: %q", row)
	}
	if out := say(t, env, p, ctx, "record clear Owen Pryce"); !strings.Contains(out, "Owen Pryce's record is cleared here.") {
		t.Errorf("clearing it again:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.7")
	out = say(t, env, p, ctx, "cat /backup/criminal.db")
	if row := rowOf(out, "Owen Pryce"); !strings.HasSuffix(row, "on file") || !strings.Contains(out, "This is the copy City Police, Records puts its records back from a day after a change.") {
		t.Errorf("the backup, with the record cleared where it is kept:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cat /sys/restore.cfg"); strings.Contains(out, "Owen Pryce") {
		t.Errorf("another file on the backup lists the records:\n%s", out)
	}
	if out := say(t, env, p, ctx, "record clear Owen Pryce"); !strings.Contains(out, "The backup of Owen Pryce's record is gone.") ||
		!strings.Contains(out, "Nothing is left to put it back from: it stays cleared at City Police, Records.") {
		t.Errorf("clearing the backup:\n%s", out)
	}
	if out := say(t, env, p, ctx, "record clear Owen Pryce"); !strings.Contains(out, "Owen Pryce's record is cleared here already.") {
		t.Errorf("clearing the backup twice:\n%s", out)
	}
	out = say(t, env, p, ctx, "cat /backup/criminal.db")
	if row := rowOf(out, "Owen Pryce"); !strings.HasSuffix(row, "cleared") {
		t.Errorf("Owen Pryce's row on the backup cleared: %q", row)
	}
	if row := rowOf(out, "Tilda Vale"); !strings.HasSuffix(row, "on file") {
		t.Errorf("Tilda Vale's row on the backup: %q", row)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, BackupAfter); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "police-records")
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.1")
	out = say(t, env, p, ctx, "cat /records/criminal.db")
	if row := rowOf(out, "Owen Pryce"); !strings.HasSuffix(row, "cleared") {
		t.Errorf("Owen Pryce's row a day after the backup was cleared: %q", row)
	}
	if row := rowOf(out, "Tilda Vale"); !strings.HasSuffix(row, "on file") {
		t.Errorf("Tilda Vale's row: %q", row)
	}
}

// rowOf is the line of a listing that names somebody, without the spaces
// around it.
func rowOf(out, person string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, person) {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

// TestABackupClearedFirstKeepsTheRecordCleared: with the backup cleared
// first, the record cleared after it stays cleared.
func TestABackupClearedFirstKeepsTheRecordCleared(t *testing.T) {
	env, e, now, p := policeSetup(t)
	ctx := context.Background()
	say(t, env, p, ctx, "disconnect")
	if err := env.Store.LearnServer(ctx, mustRun(t, env, p.AccountID).ID, "police-archive"); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "172.16.40.7")
	if tr, _ := e.Trace(p.AccountID); tr != nil {
		t.Fatal("a trace runs before anything was done")
	}
	if out := say(t, env, p, ctx, "record clear Tilda Vale"); !strings.Contains(out, "The backup of Tilda Vale's record is gone.") ||
		strings.Contains(out, "Nothing is left") {
		t.Errorf("clearing the backup first:\n%s", out)
	}
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Error("clearing a record started no trace")
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.1")
	if out := say(t, env, p, ctx, "record clear Tilda Vale"); !strings.Contains(out, "Tilda Vale's record is cleared, and with its backup gone, it stays cleared.") {
		t.Errorf("clearing the record after its backup:\n%s", out)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 3*BackupAfter); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "record clear Tilda Vale"); !strings.Contains(out, "cleared here already") {
		t.Errorf("three days on:\n%s", out)
	}
	// Tilda Vale's backup gone keeps nobody else's record cleared.
	if out := say(t, env, p, ctx, "record clear Owen Pryce"); !strings.Contains(out, "Owen Pryce's record is cleared here.") ||
		!strings.Contains(out, "or it is back in 1d 00h 00m of play.") {
		t.Errorf("clearing another record:\n%s", out)
	}
}

// TestRecordClearIsRefused: only on a server that keeps records or their
// backup, only with root, only somebody on file, and only as `record clear
// <person>`.
func TestRecordClearIsRefused(t *testing.T) {
	env, e, now, p := policeSetup(t)
	ctx := context.Background()
	for line, want := range map[string]string{
		"record clear Ada Byrne": "City Police, Records keeps no record of Ada Byrne. `cat /records/criminal.db` lists them.",
		"record clear":           "Usage: record clear <person>",
		"record wipe Owen Pryce": "Usage: record clear <person>",
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s:\n%s\nwant %q", line, out, want)
		}
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.0.9")
	if out := say(t, env, p, ctx, "record clear Owen Pryce"); !strings.Contains(out, "Fort Holdings keeps no criminal records.") {
		t.Errorf("on a server with no records:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, RootLasts); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "172.16.40.1")
	if out := say(t, env, p, ctx, "record clear Owen Pryce"); !strings.Contains(out, "Not without root here.") {
		t.Errorf("without root:\n%s", out)
	}
	clears, err := env.Store.RecordClears(ctx, mustRun(t, env, p.AccountID).ID)
	if err != nil || len(clears) != 0 {
		t.Errorf("refused clearings cleared %+v (%v)", clears, err)
	}
}

// recordContract is a contract to clear Owen Pryce's record, written by
// hand.
func recordContract(run *store.Run, env *Env) store.Mission {
	return store.Mission{
		RunID: run.ID, Kind: MissionClearRecord, Target: "police-records", Person: "Owen Pryce",
		Client: "Somebody", Difficulty: "MEDIUM", Reward: 5000, ReputationGain: 4,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}
}

// TestAClearedRecordIsDone: a contract to clear somebody's record is done
// once the record is cleared where it is kept and on its backup, the backup
// before the record was put back; until then it says what is left.
func TestAClearedRecordIsDone(t *testing.T) {
	env, e, now, p := policeSetup(t)
	ctx := context.Background()
	if err := env.Store.AddMissions(ctx, []store.Mission{recordContract(mustRun(t, env, p.AccountID), env)}); err != nil {
		t.Fatal(err)
	}
	if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "Taken on: clear the criminal record of Owen Pryce on City Police, Records at 172.16.40.1") ||
		!strings.Contains(out, "A day after a change it is put back from a backup kept on another machine, which the records' own files name. Clear it in both places: `record clear Owen Pryce`.") {
		t.Fatalf("taking it on:\n%s", out)
	}
	submit := func(want string) {
		t.Helper()
		if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, want) {
			t.Errorf("handing it in:\n%s\nwant %q", out, want)
		}
	}
	submit("Owen Pryce's record is still on file at City Police, Records. `record clear Owen Pryce` there, with root.")
	say(t, env, p, ctx, "record clear Owen Pryce")
	submit("Owen Pryce's record is cleared at City Police, Records, but not on its backup: it is back in 1d 00h 00m of play.")

	// A day on, the backup has put it back.
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, BackupAfter); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "police-records", "police-archive")
	submit("Owen Pryce's record is back on file at City Police, Records, put back from its backup. Clear the backup, then the record again.")
	say(t, env, p, ctx, "cat /sys/backup.cfg")
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.7")
	say(t, env, p, ctx, "record clear Owen Pryce")
	submit("Owen Pryce's record is back on file at City Police, Records. With its backup cleared now, clear it again.")
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.1")
	say(t, env, p, ctx, "record clear Owen Pryce")
	submit("Delivered. $5,000 paid")
}

// TestARecordIsDealtWhereItIsKept: the board deals a record to clear on the
// server that keeps it, in its band, naming somebody on file; kept to the
// programs, only where they open the backup as well.
func TestARecordIsDealtWhereItIsKept(t *testing.T) {
	env, _, accounts := engineEnvIn(t, policeWorldWith(t, func(s string) string { return s }), "agent")
	run := mustRun(t, env, accounts[0])
	board := func() boardState {
		return boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}, records: map[string]bool{}}
	}
	people := map[string]int{}
	for seed := range uint64(120) {
		for _, band := range difficulties {
			m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 5)), board(), band, "")
			if !ok || m.Kind != MissionClearRecord {
				continue
			}
			if m.Target != "police-records" || band.name != "MEDIUM" || m.File != "" {
				t.Errorf("seed %d: %s deals %+v", seed, band.name, m)
			}
			people[m.Person]++
		}
	}
	if len(people) != 2 || people["Owen Pryce"] == 0 || people["Tilda Vale"] == 0 {
		t.Errorf("records dealt for %v", people)
	}
	// Programs that open the records server and not the archive.
	archive, _ := env.World.ServerByID("police-archive")
	archive.Firewall = true
	defer func() { archive.Firewall = false }()
	k := kit{reach: map[Layer]int{LayerPassword: 99}}
	st := board()
	st.kit = &k
	for seed := range uint64(120) {
		if m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 5)), st, difficulties[2], ""); ok && m.Kind == MissionClearRecord {
			t.Fatalf("seed %d: a record was dealt to programs that cannot open its backup", seed)
		}
	}
	if offer := recordContract(run, env); env.workable(run, k, offer) {
		t.Error("a record is workable without the programs for its backup")
	}
	k.reach[LayerFirewall] = 99
	if offer := recordContract(run, env); !env.workable(run, k, offer) {
		t.Error("a record is not workable with programs for both servers")
	}
}

// TestTheBoardLeavesAClearedRecordAlone: while a record the run cleared
// stays cleared, the board deals no contract on it, and does on the other
// one the server keeps; once the backup has put it back, it may again.
func TestTheBoardLeavesAClearedRecordAlone(t *testing.T) {
	env, _, _, p := policeSetup(t)
	ctx := context.Background()
	say(t, env, p, ctx, "record clear owen pryce")
	// Boards dealt and dealt again, every offer withdrawn between them.
	deal := func() map[string]int {
		t.Helper()
		run := mustRun(t, env, p.AccountID)
		run.Reputation = difficulties[2].reputationRequired
		dealt := map[string]int{}
		for range 100 {
			missions, _, err := env.fillBoard(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range missions {
				if m.State != store.MissionAvailable {
					continue
				}
				if m.Kind == MissionClearRecord {
					dealt[m.Person]++
				}
				if err := env.Store.WithdrawMission(ctx, run.ID, m.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
		return dealt
	}
	if dealt := deal(); dealt["Owen Pryce"] != 0 || dealt["Tilda Vale"] == 0 {
		t.Errorf("with Owen Pryce's record cleared the board dealt records for %v", dealt)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, BackupAfter); err != nil {
		t.Fatal(err)
	}
	if dealt := deal(); dealt["Owen Pryce"] == 0 {
		t.Errorf("with Owen Pryce's record back the board dealt records for %v", dealt)
	}
}

// TestARecordGoneIsWithdrawn: a contract on a record the server no longer
// keeps is withdrawn by its client.
func TestARecordGoneIsWithdrawn(t *testing.T) {
	env, _, _, p := policeSetup(t)
	ctx := context.Background()
	if err := env.Store.AddMissions(ctx, []store.Mission{recordContract(mustRun(t, env, p.AccountID), env)}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	env.World = policeWorldWith(t, func(s string) string {
		return strings.Replace(s, "        - { person: Owen Pryce, entries: [\"2047-03 theft of a vehicle\", \"2048-11 assault\"] }\n", "", 1)
	})
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out,
		"The client withdrew it: City Police, Records keeps no record of Owen Pryce any more.") {
		t.Errorf("handing in a record gone:\n%s", out)
	}
}

// TestEarlierClearsCount: a record cleared for good counts for the contract
// on it however the clearing falls around taking the contract on: both
// before, the record before and its backup after, or the other way round.
func TestEarlierClearsCount(t *testing.T) {
	const records, archive = "172.16.40.1", "172.16.40.7"
	for name, before := range map[string][]string{
		"both before":                         {records, archive},
		"the record before, the backup after": {records},
		"the backup before, the record after": {archive},
	} {
		t.Run(name, func(t *testing.T) {
			env, e, now, p := policeSetup(t)
			ctx := context.Background()
			run := mustRun(t, env, p.AccountID)
			if err := env.Store.LearnServer(ctx, run.ID, "police-archive"); err != nil {
				t.Fatal(err)
			}
			if err := env.Store.AddMissions(ctx, []store.Mission{recordContract(run, env)}); err != nil {
				t.Fatal(err)
			}
			clearOn := func(ip string) {
				t.Helper()
				say(t, env, p, ctx, "disconnect")
				connectTo(t, env, e, now, p, ip)
				if out := say(t, env, p, ctx, "record clear Owen Pryce"); !strings.Contains(out, "Owen Pryce's record") || strings.Contains(out, "already") {
					t.Fatalf("clearing it on %s:\n%s", ip, out)
				}
			}
			for _, ip := range before {
				clearOn(ip)
			}
			*now = now.Add(time.Second)
			if out := say(t, env, p, ctx, "mission accept 1"); !strings.Contains(out, "Taken on") {
				t.Fatalf("taking it on:\n%s", out)
			}
			for _, ip := range []string{records, archive} {
				if !slices.Contains(before, ip) {
					clearOn(ip)
				}
			}
			if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered. $5,000 paid") {
				t.Errorf("handing it in:\n%s", out)
			}
		})
	}
}

// TestDestroyingTheListClearsEveryRecord: `rm` on the file that lists the
// records clears every record on it, with a louder line in the log than one
// record cleared. The backup puts them back with the file a day later, unless
// the backup's own file is destroyed too, which leaves nothing to put them
// back from.
func TestDestroyingTheListClearsEveryRecord(t *testing.T) {
	env, e, now, p := policeSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	out := say(t, env, p, ctx, "rm /records/criminal.db")
	if !strings.Contains(out, "/records/criminal.db is gone, and every record it listed with it.") ||
		!strings.Contains(out, "City Police puts its records back from a backup a day after a change: what the backup still holds is back in 1d 00h 00m of play.") {
		t.Fatalf("destroying the list:\n%s", out)
	}
	if tr, _ := e.Trace(p.AccountID); tr == nil {
		t.Error("destroying the list started no trace")
	}
	lines, err := env.Store.LogsOn(ctx, run.ID, "police-records")
	if err != nil {
		t.Fatal(err)
	}
	var acts []string
	for _, l := range lines {
		acts = append(acts, fmt.Sprintf("%s/%d", l.Action, l.Severity))
	}
	if !slices.Contains(acts, "PURGE/5") || slices.ContainsFunc(acts, func(a string) bool { return strings.HasPrefix(a, ActionDelete) }) {
		t.Errorf("the log holds %v", acts)
	}
	for line, want := range map[string]string{
		"record clear Owen Pryce": "Owen Pryce's record is cleared here already.",
		"record clear Tilda Vale": "Tilda Vale's record is cleared here already.",
		"record clear Ada Byrne":  "City Police, Records keeps no record of Ada Byrne.",
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) || strings.Contains(out, "`cat") {
			t.Errorf("%s with the list destroyed:\n%s", line, out)
		}
	}

	// A day on, the list is back, and every record on it.
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, BackupAfter); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "police-records", "police-archive")
	out = say(t, env, p, ctx, "cat /records/criminal.db")
	for _, person := range []string{"Owen Pryce", "Tilda Vale"} {
		if row := rowOf(out, person); !strings.HasSuffix(row, "on file") {
			t.Errorf("%s's row a day on: %q", person, row)
		}
	}

	// The backup's file goes, then the list again: nothing puts them back.
	say(t, env, p, ctx, "cat /sys/backup.cfg")
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.7")
	if out := say(t, env, p, ctx, "rm /backup/criminal.db"); !strings.Contains(out, "/backup/criminal.db is gone, and the copy of every record it held with it.") ||
		!strings.Contains(out, "Nothing is left to put the records of City Police, Records back from: a record cleared there stays cleared.") {
		t.Errorf("destroying the backup:\n%s", out)
	}
	if out := say(t, env, p, ctx, "record clear Ada Byrne"); !strings.Contains(out, "City Police, Archive keeps no record of Ada Byrne.") || strings.Contains(out, "`cat") {
		t.Errorf("clearing on a destroyed backup:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.1")
	if out := say(t, env, p, ctx, "rm /records/criminal.db"); !strings.Contains(out, "Nothing is left on its backup to put them back from: they stay cleared.") {
		t.Errorf("destroying the list after its backup:\n%s", out)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, 3*BackupAfter); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "police-records")
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.1")
	out = say(t, env, p, ctx, "cat /records/criminal.db")
	for _, person := range []string{"Owen Pryce", "Tilda Vale"} {
		if row := rowOf(out, person); !strings.HasSuffix(row, "cleared") {
			t.Errorf("%s's row three days on: %q", person, row)
		}
	}
}

// TestDestroyedListsDoTheContract: destroying the backup's file and the list
// does a contract to clear a record on it.
func TestDestroyedListsDoTheContract(t *testing.T) {
	env, e, now, p := policeSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.LearnServer(ctx, run.ID, "police-archive"); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.AddMissions(ctx, []store.Mission{recordContract(run, env)}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	say(t, env, p, ctx, "rm /records/criminal.db")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Owen Pryce's record is cleared at City Police, Records, but not on its backup: it is back in 1d 00h 00m of play.") {
		t.Errorf("handing it in with the list destroyed:\n%s", out)
	}
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.7")
	say(t, env, p, ctx, "rm /backup/criminal.db")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered. $5,000 paid") {
		t.Errorf("handing it in with both destroyed:\n%s", out)
	}
}

// TestARecordBackFromABackupReachesThePanel: the play that has the backup put
// a cleared record back deals the board again and sends the run, once.
func TestARecordBackFromABackupReachesThePanel(t *testing.T) {
	env, _, accounts := engineEnvIn(t, policeWorldWith(t, func(s string) string { return s }), "agent")
	out := &recorder{}
	e := NewEngine(env, out, quietLogger())
	ctx := context.Background()
	account := accounts[0]
	run := mustRun(t, env, account)
	if err := env.Store.ClearRecords(ctx, run.ID, "police-records", []string{"Owen Pryce"}); err != nil {
		t.Fatal(err)
	}
	lapsedOffer(t, env, run)
	for _, step := range []struct {
		played int64
		want   int
	}{
		{BackupAfter - 1, 0}, // still cleared
		{2, 1},               // back with this count
		{100, 1},             // long back: nothing new to say
	} {
		play(t, env, account, step.played)
		e.refreshBackups(ctx, []int64{account})
		if got := runsSent(out, account); got != step.want {
			t.Errorf("after %d more seconds of play the run went out %d times, want %d", step.played, got, step.want)
		}
		if want := map[bool]string{false: store.MissionAvailable, true: store.MissionWithdrawn}[step.want > 0]; firstState(t, env, run) != want {
			t.Errorf("after %d more seconds of play the board's offer is %s, want %s", step.played, firstState(t, env, run), want)
		}
	}
}

// TestRootedRecordsShowInThePanel: with root on a server that keeps criminal
// records, or on their backup, the panel is given each person, what they
// were convicted of and where the record stands there; without root, on a
// server with none, and while the list is destroyed, nothing.
func TestRootedRecordsShowInThePanel(t *testing.T) {
	env, e, now, p := policeSetup(t)
	ctx := context.Background()
	records := func() *RecordsView {
		t.Helper()
		v, err := env.RunState(ctx, p)
		if err != nil || v.Target == nil {
			t.Fatalf("no target in the panel: %+v (%v)", v, err)
		}
		return v.Target.Records
	}
	say(t, env, p, ctx, "record clear Owen Pryce")
	want := RecordsView{File: "/records/criminal.db", Keeper: "City Police, Records", Org: "City Police", List: []RecordView{
		{Person: "Owen Pryce", Entries: []string{"2047-03 theft of a vehicle", "2048-11 assault"}, Cleared: true, Back: "1d 00h 00m"},
		{Person: "Tilda Vale", Entries: []string{"2046-08 fraud"}},
	}}
	if got := records(); got == nil || !reflect.DeepEqual(*got, want) {
		t.Errorf("on the records server the panel is given %+v,\nwant %+v", got, want)
	}

	say(t, env, p, ctx, "cat /sys/backup.cfg")
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.7")
	say(t, env, p, ctx, "record clear Tilda Vale")
	want = RecordsView{File: "/backup/criminal.db", Backup: true, Keeper: "City Police, Records", Org: "City Police", List: []RecordView{
		{Person: "Owen Pryce", Entries: []string{"2047-03 theft of a vehicle", "2048-11 assault"}},
		{Person: "Tilda Vale", Entries: []string{"2046-08 fraud"}, Cleared: true},
	}}
	if got := records(); got == nil || !reflect.DeepEqual(*got, want) {
		t.Errorf("on the backup the panel is given %+v,\nwant %+v", got, want)
	}
	say(t, env, p, ctx, "rm /backup/criminal.db")
	if got := records(); got != nil {
		t.Errorf("with the backup's list destroyed the panel is given %+v", got)
	}

	// Back where they are kept, Owen Pryce's record stays cleared now.
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "172.16.40.1")
	if got := records(); got == nil || !got.List[0].Cleared || got.List[0].Back != "" {
		t.Errorf("with the backup gone the panel is given %+v", got)
	}
	// Without root there is nothing to show.
	say(t, env, p, ctx, "disconnect")
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, RootLasts); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "172.16.40.1")
	if got := records(); got != nil {
		t.Errorf("without root the panel is given %+v", got)
	}
	// Nor on a server that keeps none.
	say(t, env, p, ctx, "disconnect")
	rootOn(t, env, p, "fort-main")
	connectTo(t, env, e, now, p, "172.16.0.9")
	if got := records(); got != nil {
		t.Errorf("on Fort Holdings the panel is given %+v", got)
	}
}

// TestNothingIsDealtOnAnArchive: the board deals no work on a server keeping
// the backup of criminal records, in any band and of any kind, nor sends a
// trace through it: it is visited for record work alone.
func TestNothingIsDealtOnAnArchive(t *testing.T) {
	env, _, accounts := engineEnvIn(t, policeWorldWith(t, func(s string) string { return s }), "agent")
	run := mustRun(t, env, accounts[0])
	board := boardState{taken: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}, records: map[string]bool{}}
	dealt, routed := 0, 0
	for seed := range uint64(200) {
		for _, band := range difficulties {
			m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 9)), board, band, "")
			if !ok {
				continue
			}
			dealt++
			if len(m.Route) > 0 {
				routed++
			}
			if m.Target == "police-archive" || slices.Contains(m.Route, "police-archive") {
				t.Fatalf("seed %d: %s deals %+v", seed, band.name, m)
			}
		}
	}
	if dealt == 0 || routed == 0 {
		t.Errorf("the draw dealt %d contracts, %d of them traces: nothing to judge by", dealt, routed)
	}
}
