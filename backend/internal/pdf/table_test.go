package pdf

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"tinypdf/internal/document"
)

// at writes text on a flowPDF page, x and y from its bottom left corner.
func at(x, y float64, text string) string {
	return fmt.Sprintf("BT /F1 10 Tf %g %g Td (%s) Tj ET\n", x, y, text)
}

func TestSheetsFindTheCells(t *testing.T) {
	for _, tt := range []struct {
		name    string
		content string
		want    [][]string
	}{
		{"a table between text", at(72, 740, "Sales of the whole year, all shops") +
			at(72, 700, "Item") + at(200, 700, "Units") + at(300, 700, "Price") +
			at(72, 685, "Paper clips") + at(215, 685, "12") + at(310, 685, "3.50") +
			at(72, 670, "Ink") + at(310, 670, "20.00") +
			at(72, 600, "Prices without tax."),
			[][]string{{"Sales of the whole year, all shops"}, {"Item", "Units", "Price"}, {"Paper clips", "12", "3.50"}, {"Ink", "", "20.00"}, {"Prices without tax."}}},
		{"numbers to the right of their title", at(72, 700, "Item") + at(200, 700, "Units") + at(400, 700, "Note") +
			at(72, 685, "Ink") + at(240, 685, "12") + at(400, 685, "new"),
			[][]string{{"Item", "Units", "Note"}, {"Ink", "12", "new"}}},
		{"a cell that wrapped", at(72, 700, "Item") + at(200, 700, "Note") +
			at(72, 685, "Ink") + at(200, 685, "Black, and very") + at(200, 673, "dark"),
			[][]string{{"Item", "Note"}, {"Ink", "Black, and very"}, {"", "dark"}}},
		{"a title over two columns", at(72, 712, "Both of these columns together here") + at(400, 712, "Total") +
			at(72, 700, "One") + at(180, 700, "Two") + at(400, 700, "3") +
			at(72, 685, "Four") + at(180, 685, "Five") + at(400, 685, "9"),
			[][]string{{"Both of these columns together here", "", "Total"}, {"One", "Two", "3"}, {"Four", "Five", "9"}}},
		{"one value in a row with room around", at(72, 700, "Item") + at(200, 700, "Units") + at(300, 700, "Price") +
			at(72, 680, "Ink") + at(200, 680, "12") + at(300, 680, "3.50") + at(300, 660, "42.00") +
			at(72, 640, "Pens") + at(300, 640, "1.00") + at(72, 620, "Text after it, that is not in the table"),
			[][]string{{"Item", "Units", "Price"}, {"Ink", "12", "3.50"}, {"", "", "42.00"}, {"Pens", "", "1.00"}, {"Text after it, that is not in the table"}}},
		{"two columns that are never both filled", at(72, 700, "01/02") + at(150, 700, "Rent") + at(300, 700, "500.00") + at(480, 700, "900.00") +
			at(72, 685, "02/02") + at(150, 685, "Pay") + at(390, 685, "700.00") + at(480, 685, "1600.00"),
			[][]string{{"01/02", "Rent", "500.00", "", "900.00"}, {"02/02", "Pay", "", "700.00", "1600.00"}}},
		{"words of a sentence", at(72, 700, "These") + at(101, 700, "words") + at(133, 700, "belong together"),
			[][]string{{"These words belong together"}}},
		{"nothing", "", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, err := Open(flowPDF(tt.content))
			if err != nil {
				t.Fatal(err)
			}
			sheets := d.Sheets()
			if tt.want == nil {
				if len(sheets) != 0 {
					t.Errorf("sheets = %v", sheets)
				}
				return
			}
			if len(sheets) != 1 || sheets[0].Name != "Page 1" || !reflect.DeepEqual(filled(sheets[0].Rows), tt.want) {
				t.Errorf("sheets = %v\nwant %q", sheets, tt.want)
			}
		})
	}
}

// filled is rows with "" for each empty cell before one that isn't.
func filled(rows [][]document.Cell) [][]string {
	out := make([][]string, len(rows))
	for i, row := range rows {
		for _, c := range row {
			out[i] = append(append(out[i], make([]string, c.Column-len(out[i]))...), c.Text)
		}
	}
	return out
}

// However the cells lie, none is lost and those of a row stay apart and in order.
func TestSheetsLoseNoCell(t *testing.T) {
	var content strings.Builder
	for row := range 40 {
		for col := range 5 {
			content.WriteString(at(40+float64(col*100+(row*37)%90), 780-float64(row*15), fmt.Sprintf("r%dc%d", row, col)))
		}
	}
	d, err := Open(flowPDF(content.String()))
	if err != nil {
		t.Fatal(err)
	}
	rows := d.Sheets()[0].Rows
	if len(rows) != 40 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, row := range rows {
		var texts []string
		for j, c := range row {
			texts = append(texts, c.Text)
			if j > 0 && c.Column <= row[j-1].Column {
				t.Errorf("row %d = %v", i, row)
			}
		}
		if want := fmt.Sprintf("r%dc0 r%dc1 r%dc2 r%dc3 r%dc4", i, i, i, i, i); strings.Join(texts, " ") != want {
			t.Errorf("row = %v", row)
		}
	}
}

// A row takes the room of its cells, not that of the columns before them.
func TestWideSheetsStaySmall(t *testing.T) {
	const n = 4000
	rows := []tableRow{{y: 0, size: 10}}
	for i := range n {
		rows[0].cells = append(rows[0].cells, cell{float64(i * 40), float64(i*40 + 10), "x"})
	}
	for i := range n {
		rows = append(rows, tableRow{float64(12 * (i + 1)), 10, []cell{{(n - 1) * 40, (n-1)*40 + 10, "y"}}})
	}
	cells := 0
	out := layRows(rows)
	for _, row := range out {
		cells += len(row)
	}
	if cells != 2*n || out[n][0] != (document.Cell{Column: n - 1, Text: "y"}) {
		t.Errorf("%d cells, the last %v", cells, out[n])
	}
}
