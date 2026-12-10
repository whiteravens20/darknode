// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// college is the test world's university: its computing server, in the EASY
// band, keeps two students' transcripts and lists them in an index. Ivo
// Brandl's four marks average 2.00, Nora Feld's three 3.67.
const college = `
id: college
name: Ellis College
type: UNIVERSITY
faction: ACADEMIC
location: { x: 90, y: 80 }
servers:
  - id: college-cs
    name: Ellis College, Computing
    ip: 192.0.2.10
    security: 3
    transcript_index: /academic/records.db
    files:
      - { path: /pub/courses.txt, size_mb: 1, content: "CS-211, CS-340, CS-455, CS-480." }
      - { path: /academic/records.db, size_mb: 200000, sensitive: true, content: "Student records: enrolment, marks and awards." }
      - path: /academic/transcripts/2047-0193.rec
        size_mb: 1
        sensitive: true
        content: Ivo Brandl, computing, third year.
        transcript: Ivo Brandl
        fields:
          - { name: cs211, value: C }
          - { name: cs340, value: D }
          - { name: cs455, value: C }
          - { name: cs480, value: B }
      - path: /academic/transcripts/2047-0218.rec
        size_mb: 1
        sensitive: true
        content: Nora Feld, computing, second year.
        transcript: Nora Feld
        fields:
          - { name: cs211, value: A }
          - { name: cs340, value: B }
          - { name: cs455, value: A }
`

// collegeWorldWith is the test world with the college, its file changed by
// edit.
func collegeWorldWith(t *testing.T, edit func(string) string) *world.World {
	t.Helper()
	files := testCatalogue()
	files["orgs/college.yaml"] = &fstest.MapFile{Data: []byte(edit(college))}
	w, err := world.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

const (
	ivosTranscript  = "/academic/transcripts/2047-0193.rec"
	norasTranscript = "/academic/transcripts/2047-0218.rec"
)

// collegeSetup is an agent in the college's world, with root on its
// computing server and connected to it.
func collegeSetup(t *testing.T) (*Env, *Engine, *time.Time, Player) {
	t.Helper()
	env, now, accounts := engineEnvIn(t, collegeWorldWith(t, func(s string) string { return s }), "agent")
	e := NewEngine(env, &recorder{}, quietLogger())
	p := Player{AccountID: accounts[0], Username: "agent"}
	e.Join(p.AccountID)
	if err := env.Store.LearnServer(context.Background(), mustRun(t, env, p.AccountID).ID, "college-cs"); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "college-cs")
	connectTo(t, env, e, now, p, "192.0.2.10")
	return env, e, now, p
}

// TestATranscriptAveragesItsMarks: a transcript shows its marks and their
// average under them; `edit` takes a mark from A to F in any case, and the
// average follows; nothing else goes into a mark, and the average is not
// written.
func TestATranscriptAveragesItsMarks(t *testing.T) {
	env, _, _, p := collegeSetup(t)
	ctx := context.Background()
	out := say(t, env, p, ctx, "cat "+ivosTranscript)
	for _, want := range []string{"Ivo Brandl, computing, third year.", "cs211: C", "cs340: D", "cs455: C", "cs480: B", "average of the marks: 2.00"} {
		if !strings.Contains(out, want) {
			t.Errorf("the transcript lacks %q:\n%s", want, out)
		}
	}
	if out := say(t, env, p, ctx, "edit "+ivosTranscript+" cs340=b"); !strings.Contains(out, `cs340 in `+ivosTranscript+` now reads "B".`) ||
		!strings.Contains(out, "average of the marks: 2.50") {
		t.Errorf("a mark changed:\n%s", out)
	}
	if out := say(t, env, p, ctx, "cat "+norasTranscript); !strings.Contains(out, "average of the marks: 3.67") {
		t.Errorf("an average of three marks:\n%s", out)
	}
	// An F counts for nothing.
	if out := say(t, env, p, ctx, "edit "+norasTranscript+" cs340=f"); !strings.Contains(out, "average of the marks: 2.67") {
		t.Errorf("an F in the average:\n%s", out)
	}
	for line, want := range map[string]string{
		"edit " + ivosTranscript + " cs340=E":      "A mark is A, B, C, D or F.",
		"edit " + ivosTranscript + " cs340=A+":     "A mark is A, B, C, D or F.",
		"edit " + ivosTranscript + " average=4.00": "The average is worked out from the marks: change a mark, and it follows.",
		"edit " + ivosTranscript + " cs999=A":      `has no field "cs999"`,
	} {
		if out := say(t, env, p, ctx, line); !strings.Contains(out, want) {
			t.Errorf("%s:\n%s\nwant %q", line, out, want)
		}
	}
	if out := say(t, env, p, ctx, "cat "+ivosTranscript); !strings.Contains(out, "cs340: B") || !strings.Contains(out, "average of the marks: 2.50") {
		t.Errorf("refused edits changed the transcript:\n%s", out)
	}
	// The two marks written are in the log; the edits refused are not.
	lines, err := env.Store.LogsOn(ctx, mustRun(t, env, p.AccountID).ID, "college-cs")
	edits := 0
	for _, l := range lines {
		if l.Action == ActionEdit {
			edits++
		}
	}
	if err != nil || edits != 2 {
		t.Errorf("the log holds %d EDIT lines (%v), want 2", edits, err)
	}
}

// TestTheIndexListsTheStudents: the index lists the number, the name and
// the transcript of each student the server keeps one of, as long as the
// transcript is there.
func TestTheIndexListsTheStudents(t *testing.T) {
	env, _, _, p := collegeSetup(t)
	ctx := context.Background()
	out := say(t, env, p, ctx, "cat /academic/records.db")
	for _, want := range []string{"Student records: enrolment, marks and awards.", "NUMBER", "STUDENT", "TRANSCRIPT",
		"`cat` a transcript for the marks; `edit <transcript> <course>=<mark>` changes one, with root."} {
		if !strings.Contains(out, want) {
			t.Errorf("the index lacks %q:\n%s", want, out)
		}
	}
	for _, row := range [][]string{{"2047-0193", "Ivo Brandl", ivosTranscript}, {"2047-0218", "Nora Feld", norasTranscript}} {
		if cols := strings.Fields(rowOf(out, row[1])); len(cols) != 4 || cols[0] != row[0] || cols[3] != row[2] {
			t.Errorf("%s's row: %q", row[1], cols)
		}
	}
	if out := say(t, env, p, ctx, "cat /pub/courses.txt"); strings.Contains(out, "STUDENT") {
		t.Errorf("another file lists the students:\n%s", out)
	}
	say(t, env, p, ctx, "rm "+norasTranscript)
	if out := say(t, env, p, ctx, "cat /academic/records.db"); strings.Contains(out, "Nora Feld") || !strings.Contains(out, "Ivo Brandl") {
		t.Errorf("the index with Nora Feld's transcript destroyed:\n%s", out)
	}
}

// TestGradeTargets: a client asks for an average a quarter at a time, half
// a point to a point and a half from where it is, as far as As or Fs go;
// an average is read and met exactly.
func TestGradeTargets(t *testing.T) {
	for _, c := range []struct {
		points, count int
		ups, downs    []int
	}{
		{8, 4, []int{250, 275, 300, 325, 350}, []int{50, 75, 100, 125, 150}},
		{11, 3, nil, []int{225, 250, 275, 300}},
		{0, 4, []int{50, 75, 100, 125, 150}, nil},
		{12, 4, []int{350, 375, 400}, []int{150, 175, 200, 225, 250}},
		{16, 4, nil, []int{250, 275, 300, 325, 350}},
		// 2.33: 4.00 is more than a point and a half above.
		{7, 3, []int{300, 325, 350, 375}, []int{100, 125, 150, 175}},
	} {
		ups, downs := gradeTargets(c.points, c.count)
		if !slices.Equal(ups, c.ups) || !slices.Equal(downs, c.downs) {
			t.Errorf("%d over %d: up %v, down %v; want %v, %v", c.points, c.count, ups, downs, c.ups, c.downs)
		}
	}
	for s, want := range map[string]int{"3.00": 300, "0.25": 25, "4.00": 400, "1.75": 175} {
		if got, ok := hundredths(s); !ok || got != want {
			t.Errorf("%q reads %d (%v), want %d", s, got, ok, want)
		}
	}
	for _, s := range []string{"3.0", "3", "x.00", "3.x", "-1.00", "3.000", ""} {
		if got, ok := hundredths(s); ok {
			t.Errorf("%q reads %d", s, got)
		}
	}
	for _, c := range []struct {
		points, count, target int
		up, want              bool
	}{
		{10, 4, 250, true, true}, {10, 4, 275, true, false}, {10, 4, 250, false, true}, {10, 4, 225, false, false},
		{11, 3, 366, true, true}, {11, 3, 367, true, false}, {11, 3, 367, false, true}, {11, 3, 366, false, false},
	} {
		if got := meets(c.points, c.count, c.target, c.up); got != c.want {
			t.Errorf("%d over %d against %d (up %v): %v", c.points, c.count, c.target, c.up, got)
		}
	}
	if got := average(11, 3); got != "3.67" {
		t.Errorf("11 over 3 averages %q", got)
	}
}

// gradesContract is a contract on a student's average, written by hand.
func gradesContract(run *store.Run, env *Env, person, way, target string) store.Mission {
	f := ivosTranscript
	if person == "Nora Feld" {
		f = norasTranscript
	}
	return store.Mission{
		RunID: run.ID, Kind: MissionGrades, Target: "college-cs", File: f, Person: person, Field: way, Value: target,
		Client: "Somebody", Difficulty: "EASY", Reward: 2000, ReputationGain: 2,
		State: store.MissionAvailable, CreatedAt: env.Now(),
	}
}

// TestAGradesContractIsDone: a contract on a student's average names the
// student and not the transcript; it is done once their marks average what
// the client wants, at least it or at most it, and says where they stand
// until then.
func TestAGradesContractIsDone(t *testing.T) {
	env, _, now, p := collegeSetup(t)
	ctx := context.Background()
	run := mustRun(t, env, p.AccountID)
	if err := env.Store.AddMissions(ctx, []store.Mission{
		gradesContract(run, env, "Ivo Brandl", gradesUp, "3.00"),
		gradesContract(run, env, "Nora Feld", gradesDown, "3.00"),
	}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Second)
	out := say(t, env, p, ctx, "mission accept 1")
	if !strings.Contains(out, "Taken on: raise Ivo Brandl's average to at least 3.00 on Ellis College, Computing") ||
		!strings.Contains(out, "The client names the student, not the file: /academic/records.db lists who is where. `edit` their marks, A to F, and the average follows.") ||
		strings.Contains(out, ivosTranscript) {
		t.Fatalf("taking it on:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission accept 2"); !strings.Contains(out, "Taken on: bring Nora Feld's average down to at most 3.00") {
		t.Fatalf("taking the other on:\n%s", out)
	}
	submit := func(n, want string) {
		t.Helper()
		if out := say(t, env, p, ctx, "mission submit "+n); !strings.Contains(out, want) {
			t.Errorf("handing in %s:\n%s\nwant %q", n, out, want)
		}
	}
	submit("1", "Ivo Brandl's marks average 2.00; the client wants at least 3.00. `edit` a mark on their transcript, with root.")
	say(t, env, p, ctx, "edit "+ivosTranscript+" cs340=B")
	submit("1", "Ivo Brandl's marks average 2.50; the client wants at least 3.00.")
	say(t, env, p, ctx, "edit "+ivosTranscript+" cs211=A")
	submit("1", "Delivered. $2,000 paid")

	submit("2", "Nora Feld's marks average 3.67; the client wants at most 3.00.")
	say(t, env, p, ctx, "edit "+norasTranscript+" cs211=C")
	submit("2", "Delivered. $2,000 paid")
}

// TestMarksWrittenBeforeTheContract: marks that met the target before the
// contract was taken on do not do it; a mark written again does.
func TestMarksWrittenBeforeTheContract(t *testing.T) {
	env, _, now, p := collegeSetup(t)
	ctx := context.Background()
	say(t, env, p, ctx, "edit "+ivosTranscript+" cs340=A")
	say(t, env, p, ctx, "edit "+ivosTranscript+" cs211=A")
	if err := env.Store.AddMissions(ctx, []store.Mission{gradesContract(mustRun(t, env, p.AccountID), env, "Ivo Brandl", gradesUp, "3.00")}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Second)
	say(t, env, p, ctx, "mission accept 1")
	// A mark written on somebody else's transcript is not one of theirs.
	say(t, env, p, ctx, "edit "+norasTranscript+" cs340=A")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Those marks were written before you took the contract. Write a mark again.") {
		t.Errorf("handing in marks written before:\n%s", out)
	}
	say(t, env, p, ctx, "edit "+ivosTranscript+" cs480=B")
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Delivered.") {
		t.Errorf("handing in with a mark written again:\n%s", out)
	}
}

// TestADestroyedTranscriptReadsNothing: a destroyed transcript does no
// contract; put back from its owner's copy a day later, it has the marks it
// had before the run wrote into it.
func TestADestroyedTranscriptReadsNothing(t *testing.T) {
	env, e, now, p := collegeSetup(t)
	ctx := context.Background()
	if err := env.Store.AddMissions(ctx, []store.Mission{gradesContract(mustRun(t, env, p.AccountID), env, "Ivo Brandl", gradesUp, "3.00")}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Second)
	say(t, env, p, ctx, "mission accept 1")
	say(t, env, p, ctx, "edit "+ivosTranscript+" cs340=A")
	say(t, env, p, ctx, "edit "+ivosTranscript+" cs211=A")
	say(t, env, p, ctx, "rm "+ivosTranscript)
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Ivo Brandl's transcript was destroyed: a record that is gone reads nothing.") {
		t.Errorf("handing in a destroyed transcript:\n%s", out)
	}
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, BackupAfter); err != nil {
		t.Fatal(err)
	}
	rootOn(t, env, p, "college-cs")
	say(t, env, p, ctx, "disconnect")
	connectTo(t, env, e, now, p, "192.0.2.10")
	if out := say(t, env, p, ctx, "cat "+ivosTranscript); !strings.Contains(out, "average of the marks: 2.00") {
		t.Errorf("the transcript back from its owner's copy:\n%s", out)
	}
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out, "Ivo Brandl's marks average 2.00") {
		t.Errorf("handing in the transcript back:\n%s", out)
	}
}

// TestGradesAreDealtOnTranscripts: the board deals a contract on a
// student's average in the band of the server keeping the transcript,
// naming the student, with a target drawn from where the run has the
// marks: mostly up, sometimes down, never further than As or Fs go, and
// none on a transcript the run has destroyed.
func TestGradesAreDealtOnTranscripts(t *testing.T) {
	env, _, accounts := engineEnvIn(t, collegeWorldWith(t, func(s string) string { return s }), "agent")
	run := mustRun(t, env, accounts[0])
	board := func() boardState {
		return boardState{taken: map[string]bool{}, gone: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}, records: map[string]bool{}}
	}
	// marks are each student's points and count of marks as the run has
	// them in the board's state.
	sweep := func(st boardState, marks map[string][2]int) map[string]int {
		dealt := map[string]int{}
		for seed := range uint64(300) {
			for _, band := range difficulties {
				m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 11)), st, band, "")
				if !ok || m.Kind != MissionGrades {
					continue
				}
				if band.name != "EASY" || m.Target != "college-cs" {
					t.Errorf("seed %d: %s deals %+v", seed, band.name, m)
				}
				target, ok := hundredths(m.Value)
				ups, downs := gradeTargets(marks[m.Person][0], marks[m.Person][1])
				if !ok || !slices.Contains(map[string][]int{gradesUp: ups, gradesDown: downs}[m.Field], target) {
					t.Errorf("seed %d: %s's average asked %s %s", seed, m.Person, m.Field, m.Value)
				}
				dealt[m.Person+" "+m.Field]++
			}
		}
		return dealt
	}
	dealt := sweep(board(), map[string][2]int{"Ivo Brandl": {8, 4}, "Nora Feld": {11, 3}})
	if dealt["Ivo Brandl up"] == 0 || dealt["Ivo Brandl down"] == 0 || dealt["Nora Feld down"] == 0 || dealt["Nora Feld up"] != 0 ||
		dealt["Ivo Brandl up"] <= dealt["Ivo Brandl down"] {
		t.Errorf("dealt %v", dealt)
	}
	// Ivo Brandl's marks as the run has them: A, A, C, B, 3.25 — only 3.75
	// and 4.00 above.
	st := board()
	st.holds["college-cs\x00"+ivosTranscript+"\x00cs211"] = "A"
	st.holds["college-cs\x00"+ivosTranscript+"\x00cs340"] = "A"
	if dealt := sweep(st, map[string][2]int{"Ivo Brandl": {13, 4}, "Nora Feld": {11, 3}}); dealt["Ivo Brandl up"] == 0 {
		t.Errorf("with the run's marks dealt %v", dealt)
	}
	st = board()
	st.gone["college-cs\x00"+ivosTranscript] = true
	if dealt := sweep(st, map[string][2]int{"Nora Feld": {11, 3}}); dealt["Ivo Brandl up"]+dealt["Ivo Brandl down"] != 0 || dealt["Nora Feld down"] == 0 {
		t.Errorf("with Ivo Brandl's transcript destroyed dealt %v", dealt)
	}
}

// TestGradesAloneAreDealtWithoutARoll: in a band where, besides taking a
// server down and tracing a visitor, there is work on transcripts alone,
// the draw comes to the transcripts without a roll of the dice: nothing
// after them is left to draw.
func TestGradesAloneAreDealtWithoutARoll(t *testing.T) {
	w := collegeWorldWith(t, func(s string) string {
		s = strings.Replace(s, "    security: 3\n", "    security: 7\n", 1)
		return strings.ReplaceAll(s, "sensitive: true", "sensitive: false")
	})
	env, _, accounts := engineEnvIn(t, w, "agent")
	run := mustRun(t, env, accounts[0])
	st := boardState{taken: map[string]bool{}, gone: map[string]bool{}, holds: map[string]string{}, framed: map[string]bool{}, cleared: map[string]bool{}, records: map[string]bool{}}
	kinds := map[string]int{}
	for seed := range uint64(200) {
		m, ok := env.drawIn(run, rand.New(rand.NewPCG(seed, 13)), st, difficulties[3], "")
		if !ok {
			t.Fatalf("seed %d: HARD dealt nothing", seed)
		}
		kinds[m.Kind]++
	}
	if kinds[MissionGrades] == 0 || kinds[MissionShutdown] == 0 || kinds[MissionGrades]+kinds[MissionShutdown]+kinds[MissionTraceHack] != 200 {
		t.Errorf("HARD dealt %v", kinds)
	}
}

// TestAGradesContractLapses: a contract on a student the server no longer
// keeps a transcript of is withdrawn by its client.
func TestAGradesContractLapses(t *testing.T) {
	env, _, _, p := collegeSetup(t)
	ctx := context.Background()
	if err := env.Store.AddMissions(ctx, []store.Mission{gradesContract(mustRun(t, env, p.AccountID), env, "Nora Feld", gradesDown, "3.00")}); err != nil {
		t.Fatal(err)
	}
	say(t, env, p, ctx, "mission accept 1")
	env.World = collegeWorldWith(t, func(s string) string {
		return strings.Replace(s, "        transcript: Nora Feld\n", "", 1)
	})
	if out := say(t, env, p, ctx, "mission submit 1"); !strings.Contains(out,
		"The client withdrew it: Ellis College, Computing keeps no transcript of Nora Feld any more.") {
		t.Errorf("handing in a transcript gone:\n%s", out)
	}
}

// TestATranscriptNamesItsStudentWithRoot: the panel is told whose transcript
// a file is once the player holds root there, as the index would tell them;
// not before, and of no other file.
func TestATranscriptNamesItsStudentWithRoot(t *testing.T) {
	env, e, now, p := collegeSetup(t)
	ctx := context.Background()
	students := func() map[string]string {
		t.Helper()
		v, err := env.RunState(ctx, p)
		if err != nil || v.Target == nil {
			t.Fatalf("no target in the panel: %+v (%v)", v, err)
		}
		out := map[string]string{}
		for _, f := range v.Target.Files {
			out[f.Path] = f.Student
		}
		return out
	}
	got := students()
	if got[ivosTranscript] != "Ivo Brandl" || got[norasTranscript] != "Nora Feld" || got["/academic/records.db"] != "" || got["/pub/courses.txt"] != "" {
		t.Errorf("with root the panel is given %v", got)
	}
	say(t, env, p, ctx, "disconnect")
	if err := env.Store.AddExposure(ctx, []int64{p.AccountID}, RootLasts); err != nil {
		t.Fatal(err)
	}
	connectTo(t, env, e, now, p, "192.0.2.10")
	for path, student := range students() {
		if student != "" {
			t.Errorf("without root %s is given as %s's", path, student)
		}
	}
}
