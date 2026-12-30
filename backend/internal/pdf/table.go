package pdf

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"

	"tinypdf/internal/document"
)

// A PDF has no tables, only text at positions. Sheets guesses the cells: text
// with a wide gap before it is a cell of its own, and cells above each other
// are a column.

// cell is a piece of text of a row, with the room it takes.
type cell struct {
	x0, x1 float64
	text   string
}

type tableRow struct {
	y, size float64
	cells   []cell
}

// Sheets reads the text of the PDF as cells, a sheet for each page that has
// some. Pictures and drawn lines are left out.
func (d *Doc) Sheets() []document.Sheet {
	var sheets []document.Sheet
	for i, pg := range d.pages() {
		r, _ := d.renderPage(pg, i, func(int) string { return "" })
		base, _, _ := pg.view()
		var rows []tableRow
		for _, g := range groupItems(textItems(r.shown, base)) {
			if row := splitCells(g); len(row.cells) > 0 {
				rows = append(rows, row)
			}
		}
		if len(rows) > 0 {
			sheets = append(sheets, document.Sheet{Name: fmt.Sprintf("Page %d", i+1), Rows: layRows(rows)})
		}
	}
	return sheets
}

// splitCells cuts the items of a line where the gap is wider than a letter is
// tall, which the space between two words never is.
func splitCells(g []item) tableRow {
	sort.SliceStable(g, func(i, j int) bool { return g[i].x0 < g[j].x0 })
	var row tableRow
	start, end := 0, g[0].x1
	add := func(piece []item) {
		if ln := joinLine(piece); ln.text != "" {
			row.cells = append(row.cells, cell{ln.x0, ln.x1, ln.text})
			row.y, row.size = ln.y, math.Max(row.size, ln.size)
		}
	}
	for i, it := range g[1:] {
		if it.x0-end > it.size {
			add(g[start : i+1])
			start = i + 1
		}
		end = math.Max(end, it.x1)
	}
	add(g[start:])
	return row
}

// layRows gives each cell its column. Rows of several cells that follow each
// other are a table, with columns of its own; other text goes in the first one.
func layRows(rows []tableRow) [][]document.Cell {
	out := make([][]document.Cell, 0, len(rows))
	for i := 0; i < len(rows); {
		end := i + 1
		if len(rows[i].cells) > 1 {
			for ; end < len(rows); end++ {
				if len(rows[end].cells) == 1 && !inTable(rows[i:end], rows[end]) {
					break
				}
			}
		}
		out = append(out, layTable(rows[i:end])...)
		i = end
	}
	return out
}

// How many rows back inTable looks for a cell above.
const rowsAbove = 20

// inTable tells whether a row with one cell belongs to the table above it: close
// below it may be a line that wrapped in its column, and as far below as the rows
// are from each other, a row with nothing else in it. What starts on the left is
// then taken for text after the table.
func inTable(table []tableRow, row tableRow) bool {
	last := len(table) - 1
	gap := row.y - table[last].y
	if gap <= 1.6*row.size {
		return true
	}
	usual := 3 * row.size
	if last > 0 {
		usual = 1.2 * (table[last].y - table[last-1].y)
	}
	if gap > usual {
		return false
	}
	for i := last; i >= max(0, len(table)-rowsAbove); i-- {
		if len(table[i].cells) > 1 {
			if first, n := under(table[i].cells, row.cells[0]); n > 0 {
				return first > 0
			}
		}
	}
	return false
}

func layTable(rows []tableRow) [][]document.Cell {
	columns := findColumns(rows)
	out := make([][]document.Cell, len(rows))
	for i, row := range rows {
		if len(row.cells) == 1 {
			// Under a column it belongs to it. Across several it is plain text.
			at := 0
			if first, n := under(columns, row.cells[0]); n == 1 {
				at = first
			}
			out[i] = []document.Cell{{Column: at, Text: row.cells[0].text}}
			continue
		}
		for j, c := range row.cells {
			at, _ := under(columns, c)
			if j > 0 { // never the column of the one before, whatever the guess says
				at = max(at, out[i][j-1].Column+1)
			}
			out[i] = append(out[i], document.Cell{Column: at, Text: c.text})
		}
	}
	return out
}

// under is the first column a cell is over, and how many it is over.
func under(columns []cell, c cell) (first, n int) {
	first = sort.Search(len(columns), func(i int) bool { return columns[i].x1 >= c.x0 })
	for i := first; i < len(columns) && columns[i].x0 <= c.x1; i++ {
		n++
	}
	return min(first, max(len(columns)-1, 0)), n
}

// How many times findColumns may leave out cells that are too wide.
const maxColumnTries = 50

// findColumns joins the cells that are above each other. A cell so wide that it
// joins two cells of one row is not a sign of a column, so it is left out.
func findColumns(rows []tableRow) []cell {
	var all []cell
	for _, row := range rows {
		if len(row.cells) > 1 {
			all = append(all, row.cells...)
		}
	}
	slices.SortFunc(all, func(a, b cell) int { return cmp.Compare(a.x0, b.x0) })
	var columns []cell
	for try := 0; ; try++ {
		columns = columns[:0]
		for _, c := range all {
			if n := len(columns); n > 0 && c.x0 <= columns[n-1].x1 {
				columns[n-1].x1 = math.Max(columns[n-1].x1, c.x1)
			} else {
				columns = append(columns, cell{x0: c.x0, x1: c.x1})
			}
		}
		crowded := map[int]bool{}
		for _, row := range rows {
			for i := 1; i < len(row.cells); i++ {
				a, _ := under(columns, row.cells[i-1])
				if b, _ := under(columns, row.cells[i]); a == b {
					crowded[a] = true
				}
			}
		}
		if len(crowded) == 0 || try == maxColumnTries {
			break
		}
		widest := map[int]float64{}
		for _, c := range all {
			at, _ := under(columns, c)
			widest[at] = math.Max(widest[at], c.x1-c.x0)
		}
		all = slices.DeleteFunc(all, func(c cell) bool {
			at, _ := under(columns, c)
			return crowded[at] && c.x1-c.x0 >= widest[at]
		})
	}
	return joinColumns(rows, columns)
}

// joinColumns makes one of two close neighbours that no row has text in both of:
// a name on the left and the numbers under it on the right. Those far apart are
// two columns, like what goes out and what comes in.
func joinColumns(rows []tableRow, columns []cell) []cell {
	both := map[int]bool{} // column i and the next are both filled in some row
	size := 0.0
	for _, row := range rows {
		size = math.Max(size, row.size)
		for i := 1; i < len(row.cells); i++ {
			a, _ := under(columns, row.cells[i-1])
			if b, _ := under(columns, row.cells[i]); b == a+1 {
				both[a] = true
			}
		}
	}
	var out []cell
	for i, c := range columns {
		if i > 0 && !both[i-1] && c.x0-columns[i-1].x1 < 3*size {
			out[len(out)-1].x1 = c.x1
		} else {
			out = append(out, c)
		}
	}
	return out
}
