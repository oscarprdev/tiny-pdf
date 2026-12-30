package document

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestOnlyWhatIsSurelyANumberBecomesOne(t *testing.T) {
	for text, want := range map[string]string{
		"0": "0", "42": "42", "-7": "-7", "−7": "-7", "2026": "2026", "123456789012345": "123456789012345",
		"3.5": "3.5", "3,5": "3.5", "12.50": "12.50", "1234.567": "1234.567", "0.125": "0.125", "0,125": "0.125",
		"1,234.56": "1234.56", "1.234,56": "1234.56", "1,234,567": "1234567", "1.234.567": "1234567", "-1,234.5": "-1234.5",
		// Two readings, or something would be lost.
		"1.234": "", "1,234": "", "-12,345": "", "007": "", "00.5": "", "1234567890123456": "", "3.123456789": "",
		"12%": "", "€5": "", "5 €": "", "1 234": "", "1,23,456": "", "1.2.3": "", "12/05/2026": "", "--1": "", "-−1": "", "+34": "",
		".5": "", "5.": "", "1e5": "", "=1+1": "", "": "", "abc": "",
	} {
		got, _, ok := number(text)
		if ok != (want != "") || got != want {
			t.Errorf("number(%q) = %q, %t; want %q", text, got, ok, want)
		}
	}
	_, two, _ := number("12.50")
	_, grouped, _ := number("1,234.50")
	if two == grouped || two == 0 || grouped == 0 {
		t.Errorf("styles = %d, %d", two, grouped)
	}
}

func TestColumnNames(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 701: "ZZ", 702: "AAA", maxColumns - 1: "XFD"} {
		if got := columnName(i); got != want {
			t.Errorf("columnName(%d) = %s, want %s", i, got, want)
		}
	}
}

func TestXlsxKeepsTextAsText(t *testing.T) {
	wide := make([]Cell, maxColumns+2)
	for i := range wide {
		wide[i] = Cell{i, "x"}
	}
	data, err := Xlsx([]Sheet{
		{Name: "Page 1", Rows: [][]Cell{{{0, "Año <b>"}, {2, "12.50"}}, {{0, `=HYPERLINK("http://x")`}, {1, "a\x00b"}, {2, "a_x0041_x000d_ _x00_"}}}},
		{Name: "Page & 2", Rows: [][]Cell{wide}},
	})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, f := range zr.File {
		r, _ := f.Open()
		body, _ := io.ReadAll(r)
		parts[f.Name] = string(body)
		for dec := xml.NewDecoder(bytes.NewReader(body)); ; {
			if _, err := dec.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
		}
	}
	first := parts["xl/worksheets/sheet1.xml"]
	for _, want := range []string{
		`<c r="A1" t="inlineStr"><is><t xml:space="preserve">Año &lt;b&gt;</t></is></c><c r="C1" s="3"><v>12.50</v></c>`,
		`<c r="C2" t="inlineStr"><is><t xml:space="preserve">a_x005F_x0041_x005F_x000d_ _x00_</t></is></c>`,
		`<c r="A2" t="inlineStr"><is><t xml:space="preserve">=HYPERLINK(&#34;http://x&#34;)</t></is></c>`,
	} {
		if !strings.Contains(first, want) {
			t.Errorf("no %s in %s", want, first)
		}
	}
	if strings.Contains(first, "<f") {
		t.Error("a formula was written")
	}
	if second := parts["xl/worksheets/sheet2.xml"]; !strings.Contains(second, `<c r="XFD1" t="inlineStr"><is><t xml:space="preserve">x x x</t>`) || strings.Contains(second, `"XFE1"`) {
		t.Error("the columns that don't fit are not in the last one")
	}
	if book := parts["xl/workbook.xml"]; !strings.Contains(book, `name="Page &amp; 2"`) {
		t.Errorf("workbook = %s", book)
	}
}

func TestXlsxRefusesMoreRowsThanExcelTakes(t *testing.T) {
	if _, err := Xlsx([]Sheet{{Name: "Page 1", Rows: make([][]Cell, maxRows+1)}}); err != ErrTooLarge {
		t.Errorf("err = %v", err)
	}
}
