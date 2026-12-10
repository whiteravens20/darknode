// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/whiteravens20/darknode/internal/store"
	"github.com/whiteravens20/darknode/internal/world"
)

// Changing a student's marks. A university's server keeps its students'
// transcripts, each a record whose fields are the marks of their courses,
// from A to F, and lists them in an index. `edit` changes a mark, and the
// average of the marks follows it. A contract names the student and the
// average a client wants: at least so much, for one of their own, or at
// most so much, for a rival.

// MissionGrades asks that a student's marks average at least, or at most,
// what the client wants — the contract's value, in the direction its field
// says — on their transcript on the target, which the contract does not name.
const MissionGrades = "CHANGE_ACADEMIC_RECORD"

// The ways a client may want an average to go, as a contract keeps them.
const (
	gradesUp   = "up"
	gradesDown = "down"
)

// marked are the points a transcript's marks add up to, as the run has
// them, and how many marks there are: their average is the one over the
// other.
func marked(values map[string]string, f world.File) (points, count int) {
	for _, field := range f.Fields {
		p, _ := world.MarkPoints(values[field.Name])
		points += p
	}
	return points, len(f.Fields)
}

// average is an average of marks to two places, as a transcript shows it.
func average(points, count int) string {
	return strconv.FormatFloat(float64(points)/float64(count), 'f', 2, 64)
}

// hundredths reads an average to two places, as a contract keeps it.
func hundredths(s string) (int, bool) {
	whole, part, ok := strings.Cut(s, ".")
	w, err1 := strconv.Atoi(whole)
	p, err2 := strconv.Atoi(part)
	if !ok || len(part) != 2 || err1 != nil || err2 != nil || w < 0 {
		return 0, false
	}
	return w*100 + p, true
}

// meets reports whether marks adding up to points over count meet the
// average a contract asks for, in hundredths: at least it, or at most it.
func meets(points, count, target int, up bool) bool {
	if up {
		return points*100 >= target*count
	}
	return points*100 <= target*count
}

// gradeTargets are the averages, in hundredths, a client may ask of marks
// adding up to points over count: a quarter at a time, half a point to a
// point and a half away from where they average now, and no further than a
// transcript of nothing but As, or nothing but Fs, can go.
func gradeTargets(points, count int) (ups, downs []int) {
	for t := 0; t <= 400; t += 25 {
		// t against the average, in hundredths times count: whole numbers.
		switch d := t*count - points*100; {
		case d >= 50*count && d <= 150*count:
			ups = append(ups, t)
		case -d >= 50*count && -d <= 150*count:
			downs = append(downs, t)
		}
	}
	return ups, downs
}

// gradesWork is what a contract on a student's marks asks, as the board
// says it.
func gradesWork(m store.Mission) string {
	if m.Field == gradesDown {
		return fmt.Sprintf("bring %s's average down to at most %s", m.Person, m.Value)
	}
	return fmt.Sprintf("raise %s's average to at least %s", m.Person, m.Value)
}

// indexLines are the students a server keeps transcripts of, as its index
// lists them after the file's own text: the number each is filed under,
// their name, and where their transcript is. A transcript the run has
// destroyed is not there to list until its owner puts it back.
func (e *Env) indexLines(ctx context.Context, run *store.Run, s *world.Server) ([]Line, error) {
	files, err := e.filesOnServer(ctx, run, s)
	if err != nil {
		return nil, err
	}
	var rows [][]string
	for _, f := range files {
		if f.Transcript == "" {
			continue
		}
		number := strings.TrimSuffix(path.Base(f.Path), path.Ext(f.Path))
		rows = append(rows, []string{number, f.Transcript, f.Path})
	}
	lines := []Line{{Text: ""}}
	lines = append(lines, tableLines([]string{"NUMBER", "STUDENT", "TRANSCRIPT"}, KindHead, rows)...)
	return append(lines, Line{Text: "  `cat` a transcript for the marks; `edit <transcript> <course>=<mark>` changes one, with root.", Kind: KindDim}), nil
}

// gradesDone is whether a contract on a student's marks is done: their
// transcript averages what the client wants, and a mark on it was written
// after the contract was taken on. Why not, otherwise.
func (e *Env) gradesDone(ctx context.Context, run *store.Run, m store.Mission) (bool, string, error) {
	s, ok := e.World.ServerByID(m.Target)
	if !ok {
		return false, "Nobody knows what that contract wanted.", nil
	}
	f, ok := s.TranscriptOf(m.Person)
	target, valid := hundredths(m.Value)
	if !ok || !valid {
		return false, "Nobody knows what that contract wanted.", nil
	}
	gone, err := e.Store.DeletedFiles(ctx, run.ID, s.ID, BackupAfter)
	if err != nil {
		return false, "", err
	}
	if d, deleted := gone[f.Path]; deleted && !d.Back {
		return false, fmt.Sprintf("%s's transcript was destroyed: a record that is gone reads nothing.", m.Person), nil
	}
	values, err := e.fieldValues(ctx, run, s, f)
	if err != nil {
		return false, "", err
	}
	points, count := marked(values, f)
	up := m.Field != gradesDown
	if !meets(points, count, target, up) {
		want := "at least"
		if !up {
			want = "at most"
		}
		return false, fmt.Sprintf("%s's marks average %s; the client wants %s %s. `edit` a mark on their transcript, with root.",
			m.Person, average(points, count), want, m.Value), nil
	}
	edits, err := e.Store.FieldEdits(ctx, run.ID)
	if err != nil {
		return false, "", err
	}
	if !slices.ContainsFunc(edits, func(ed store.FieldEdit) bool {
		return ed.Server == s.ID && ed.Path == f.Path && (m.AcceptedAt == nil || !ed.EditedAt.Before(*m.AcceptedAt))
	}) {
		return false, "Those marks were written before you took the contract. Write a mark again.", nil
	}
	return true, "", nil
}
