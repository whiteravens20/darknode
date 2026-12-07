// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// at is where a cell begins in a line, counted in characters.
func at(line, cell string) int {
	i := strings.Index(line, cell)
	if i < 0 {
		return -1
	}
	return utf8.RuneCountInString(line[:i])
}

// TestALongCellDoesNotPushTheNextColumn is the column that used to slip: a
// name longer than the width set aside for it.
func TestALongCellDoesNotPushTheNextColumn(t *testing.T) {
	out := columns([][]string{
		{"ADDRESS", "NAME", "WHAT YOU KNOW OF IT"},
		{"10.0.0.1", "Practice Machine", "not probed"},
		{"172.16.10.9", "Meridian Savings, Branch Terminal, a name longer than any before", "not probed"},
	})
	want := at(out[0], "WHAT YOU KNOW OF IT")
	for _, line := range out[1:] {
		if got := at(line, "not probed"); got != want {
			t.Errorf("the last column begins at %d, want %d:\n%s", got, want, strings.Join(out, "\n"))
		}
	}
	for _, line := range out {
		if !strings.HasPrefix(line, "  ") || strings.HasSuffix(line, " ") {
			t.Errorf("a line is not two spaces in, or ends in spaces: %q", line)
		}
	}
}

// TestAmountsLineUpOnTheRight keeps the money in a column you can read down.
func TestAmountsLineUpOnTheRight(t *testing.T) {
	out := columns([][]string{
		{"BANK", "CLEAN", "DIRTY"},
		{"Home Bank (yours)", "$100", "$0"},
		{"Another", "$12,345", "$1,000"},
	}, 1, 2)
	end := func(line, cell string) int { return at(line, cell) + utf8.RuneCountInString(cell) }
	if a, b, c := end(out[0], "CLEAN"), end(out[1], "$100"), end(out[2], "$12,345"); a != b || b != c {
		t.Errorf("the amounts end at %d, %d and %d:\n%s", a, b, c, strings.Join(out, "\n"))
	}
	if a, b, c := end(out[0], "DIRTY"), end(out[1], "$0"), end(out[2], "$1,000"); a != b || b != c {
		t.Errorf("the last column of amounts ends at %d, %d and %d:\n%s", a, b, c, strings.Join(out, "\n"))
	}
}

// TestWidthsAreCountedInCharacters: the shop's "·" is one character on the
// screen and three bytes in the string.
func TestWidthsAreCountedInCharacters(t *testing.T) {
	out := columns([][]string{
		{"v1 · v2", "after"},
		{"abcdefg", "after"},
	})
	if at(out[0], "after") != at(out[1], "after") {
		t.Errorf("a character of several bytes pushed the column:\n%s", strings.Join(out, "\n"))
	}
}
