package document

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Sheet is a page of cells. A row only has those that are filled, from left to
// right.
type Sheet struct {
	Name string
	Rows [][]Cell
}

// Cell is the text in a column, the first being 0.
type Cell struct {
	Column int
	Text   string
}

// What Excel takes.
const (
	maxRows     = 1048576
	maxColumns  = 16384
	maxCellText = 32767
)

// How many decimals a number keeps; one with more stays text.
const maxDecimals = 8

// Xlsx writes sheets as an Excel file, made like the Word one. Text is always
// written as text, never as a formula.
func Xlsx(sheets []Sheet) ([]byte, error) {
	const nsS = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	var types, list, rels strings.Builder
	parts := []struct{ name, content string }{}
	for i, sheet := range sheets {
		if len(sheet.Rows) > maxRows {
			return nil, ErrTooLarge
		}
		n := i + 1
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, n)
		fmt.Fprintf(&list, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, escapeXML(sheet.Name), n, n)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="%s/worksheet" Target="worksheets/sheet%d.xml"/>`, n, nsR, n)
		parts = append(parts, struct{ name, content string }{fmt.Sprintf("xl/worksheets/sheet%d.xml", n), sheetXML(nsS, sheet)})
	}
	fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="%s/styles" Target="styles.xml"/>`, len(sheets)+1, nsR)
	parts = append(parts, []struct{ name, content string }{
		{"xl/workbook.xml", xmlHeader + `<workbook xmlns="` + nsS + `" xmlns:r="` + nsR + `"><sheets>` + list.String() + `</sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", xmlHeader + `<Relationships xmlns="` + nsRel + `">` + rels.String() + `</Relationships>`},
		{"xl/styles.xml", numberStyles(nsS)},
		{"_rels/.rels", xmlHeader + `<Relationships xmlns="` + nsRel + `"><Relationship Id="rId1" Type="` + nsR + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"[Content_Types].xml", xmlHeader + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
			`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
			types.String() + `</Types>`},
	}...)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, p := range parts {
		w, err := zw.Create(p.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(p.content)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sheetXML(ns string, sheet Sheet) string {
	var rows, cols strings.Builder
	var widths []int
	for i, row := range sheet.Rows {
		if n := slices.IndexFunc(row, func(c Cell) bool { return c.Column >= maxColumns-1 }); n >= 0 {
			// More than fits: the last column takes the rest.
			var rest []string
			for _, c := range row[n:] {
				rest = append(rest, c.Text)
			}
			row = append(row[:n:n], Cell{maxColumns - 1, strings.Join(rest, " ")})
		}
		fmt.Fprintf(&rows, `<row r="%d">`, i+1)
		for _, c := range row {
			col, text := c.Column, c.Text
			for len(widths) <= col {
				widths = append(widths, 8)
			}
			widths[col] = min(max(widths[col], utf8.RuneCountInString(text)+2), 60)
			ref := fmt.Sprintf("%s%d", columnName(col), i+1)
			if value, style, ok := number(text); ok {
				fmt.Fprintf(&rows, `<c r="%s" s="%d"><v>%s</v></c>`, ref, style, value)
				continue
			}
			if r := []rune(text); len(r) > maxCellText {
				text = string(r[:maxCellText])
			}
			fmt.Fprintf(&rows, `<c r="%s" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, escapeXML(escapeCodes(text)))
		}
		rows.WriteString(`</row>`)
	}
	for i, w := range widths {
		fmt.Fprintf(&cols, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, w)
	}
	out := xmlHeader + `<worksheet xmlns="` + ns + `">`
	if len(widths) > 0 {
		out += `<cols>` + cols.String() + `</cols>`
	}
	return out + `<sheetData>` + rows.String() + `</sheetData></worksheet>`
}

// escapeCodes keeps text like _x0041_, which Excel reads as the letter with that
// number, the way it is.
func escapeCodes(s string) string {
	var b strings.Builder
	for i := range len(s) {
		if s[i] == '_' && letterCode.MatchString(s[i:min(i+7, len(s))]) {
			b.WriteString("_x005F")
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

var letterCode = regexp.MustCompile(`^_x[0-9A-Fa-f]{4}_`)

func escapeXML(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s)) // also replaces characters XML cannot hold
	return b.String()
}

// columnName is A for 0, Z for 25, AA for 26.
func columnName(i int) string {
	name := ""
	for i++; i > 0; i = (i - 1) / 26 {
		name = string(rune('A'+(i-1)%26)) + name
	}
	return name
}

var (
	plainNumber  = regexp.MustCompile(`^(0|[1-9][0-9]*)(?:[.,]([0-9]+))?$`)
	commaGrouped = regexp.MustCompile(`^([1-9][0-9]{0,2}(?:,[0-9]{3})+)(?:\.([0-9]+))?$`)
	pointGrouped = regexp.MustCompile(`^([1-9][0-9]{0,2}(?:\.[0-9]{3})+)(?:,([0-9]+))?$`)
)

// number reads text as a number: its value, and the style (see numberStyles)
// that shows it the way it was written. What could be read in two ways, like
// 1.234, is not one, and neither is what would lose something, like 007.
func number(text string) (value string, style int, ok bool) {
	rest, negative := text, false
	for _, minus := range []string{"-", "−"} {
		if after, ok := strings.CutPrefix(rest, minus); ok && !negative {
			rest, negative = after, true
		}
	}
	var whole, decimals string
	grouped := 0
	if m := plainNumber.FindStringSubmatch(rest); m != nil {
		whole, decimals = m[1], m[2]
		if len(decimals) == 3 && whole != "0" && len(whole) <= 3 {
			return "", 0, false // a thousand and something, or one and a bit
		}
	} else {
		m := commaGrouped.FindStringSubmatch(rest)
		if m == nil {
			m = pointGrouped.FindStringSubmatch(rest)
		}
		if m == nil || m[2] == "" && len(m[1]) <= 7 {
			return "", 0, false
		}
		whole, decimals, grouped = strings.NewReplacer(",", "", ".", "").Replace(m[1]), m[2], 1
	}
	if len(whole)+len(decimals) > 15 || len(decimals) > maxDecimals { // Excel keeps 15 digits
		return "", 0, false
	}
	value = whole
	if decimals != "" {
		value += "." + decimals
	}
	if negative {
		value = "-" + value
	}
	return value, 1 + grouped*(maxDecimals+1) + len(decimals), true
}

// numberStyles has a style for text, 0, and then one for each number of
// decimals, without and with thousands apart.
func numberStyles(ns string) string {
	var formats, styles strings.Builder
	id := 164 // the first that isn't Excel's own
	for _, whole := range []string{"0", "#,##0"} {
		for decimals := range maxDecimals + 1 {
			code := whole
			if decimals > 0 {
				code += "." + strings.Repeat("0", decimals)
			}
			fmt.Fprintf(&formats, `<numFmt numFmtId="%d" formatCode="%s"/>`, id, code)
			fmt.Fprintf(&styles, `<xf numFmtId="%d" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>`, id)
			id++
		}
	}
	n := 2 * (maxDecimals + 1)
	return xmlHeader + `<styleSheet xmlns="` + ns + `">` +
		fmt.Sprintf(`<numFmts count="%d">%s</numFmts>`, n, formats.String()) +
		`<fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts>` +
		`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
		`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		fmt.Sprintf(`<cellXfs count="%d"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>%s</cellXfs>`, n+1, styles.String()) +
		`</styleSheet>`
}
