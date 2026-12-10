// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package game

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// columnGap is the space between two columns of a table.
const columnGap = "   "

// columns lays rows of cells out in columns, each as wide as its widest cell,
// two spaces in from the edge, so that a long name never pushes the columns
// after it out of line. The last column is not padded, unless it is one of
// the columns named in right: those are aligned to the right, as amounts are.
// Widths are counted in characters, not bytes.
func columns(rows [][]string, right ...int) []string {
	var widths []int
	for _, row := range rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		var b strings.Builder
		b.WriteString("  ")
		for i, cell := range row {
			pad := strings.Repeat(" ", widths[i]-utf8.RuneCountInString(cell))
			switch last := i == len(row)-1; {
			case slices.Contains(right, i):
				b.WriteString(pad + cell)
			case last:
				b.WriteString(cell)
			default:
				b.WriteString(cell + pad)
			}
			if i < len(row)-1 {
				b.WriteString(columnGap)
			}
		}
		out = append(out, b.String())
	}
	return out
}

// tableLines is a table with a heading row of the kind given and rows under
// it, each of KindRow, laid out by columns.
func tableLines(heading []string, headingKind string, rows [][]string, right ...int) []Line {
	text := columns(append([][]string{heading}, rows...), right...)
	lines := make([]Line, 0, len(text))
	for i, t := range text {
		if i == 0 {
			lines = append(lines, Line{Text: t, Kind: headingKind})
			continue
		}
		lines = append(lines, Line{Text: t, Kind: KindRow})
	}
	return lines
}
