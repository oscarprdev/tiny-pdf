package pdf

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

var textRe = regexp.MustCompile(`<text data-r="(\d+)"[^>]*>([^<]*)</text>`)

type textRun struct {
	op   int
	text string
}

// pageRuns renders page 0 and returns its editable text runs.
func pageRuns(t *testing.T, data []byte) ([]textRun, []TextEdit) {
	t.Helper()
	d, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	pages, edits := d.Pages(func(n int) string { return "/img/" + strconv.Itoa(n) })
	dec := xml.NewDecoder(strings.NewReader(pages[0].SVG))
	for {
		if _, err := dec.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("SVG is not well-formed: %v", err)
		}
	}
	var runs []textRun
	for _, m := range textRe.FindAllStringSubmatch(pages[0].SVG, -1) {
		op, _ := strconv.Atoi(m[1])
		runs = append(runs, textRun{op, m[2]})
	}
	return runs, edits
}

func mustRuns(t *testing.T, data []byte) []textRun {
	t.Helper()
	runs, _ := pageRuns(t, data)
	return runs
}

func findRun(t *testing.T, runs []textRun, text string) int {
	t.Helper()
	for _, r := range runs {
		if r.text == text {
			return r.op
		}
	}
	t.Fatalf("no run %q in %+v", text, runs)
	return 0
}

func texts(runs []textRun) string {
	var s []string
	for _, r := range runs {
		s = append(s, r.text)
	}
	return strings.Join(s, "|")
}

func edit(t *testing.T, data []byte, req TextRequest) ([]byte, TextEdit) {
	t.Helper()
	d, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	out, e, err := d.EditText(req)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, data) {
		t.Fatal("edit must append an incremental update")
	}
	return out, e
}

func TestEditTextInOneRun(t *testing.T) {
	src := Sample(false)
	runs, _ := pageRuns(t, src)
	title := findRun(t, runs, "Tiny PDF sample form")

	out, e := edit(t, src, TextRequest{Start: &TextPos{title, 9}, End: &TextPos{title, 15}, Selected: "sample"})
	if e.ID != 1 || e.Original != "sample" || e.Text != "sample" {
		t.Fatalf("new edit = %+v", e)
	}
	runs, _ = pageRuns(t, out)
	if !strings.Contains(texts(runs), "Tiny PDF |sample| form|") {
		t.Fatalf("creating an edit must not change the text: %s", texts(runs))
	}

	out, _ = edit(t, out, TextRequest{Edit: 1, Text: "demo (v2)"})
	runs, edits := pageRuns(t, out)
	if !strings.Contains(texts(runs), "Tiny PDF |demo (v2)| form|") {
		t.Fatalf("after edit: %s", texts(runs))
	}
	if want := []TextEdit{{Page: 0, ID: 1, Original: "sample", Text: "demo (v2)"}}; !reflect.DeepEqual(edits, want) {
		t.Fatalf("edits = %+v", edits)
	}

	// Characters Helvetica/WinAnsi lacks become "?"; Latin-1 ones survive.
	out, _ = edit(t, out, TextRequest{Edit: 1, Text: "Café 日本"})
	runs, _ = pageRuns(t, out)
	if !strings.Contains(texts(runs), "|Café ??|") {
		t.Fatalf("fallback font: %s", texts(runs))
	}

	// Stale selections are detected.
	d, _ := Open(out)
	runs, _ = pageRuns(t, out)
	first := runs[0].op
	if _, _, err := d.EditText(TextRequest{Start: &TextPos{first, 0}, End: &TextPos{first, 3}, Selected: "nope"}); !errors.Is(err, ErrStale) {
		t.Errorf("want ErrStale, got %v", err)
	}

	// Selecting exactly an edit returns it and changes nothing.
	mid := findRun(t, runs, "Café ??")
	same, e, err := d.EditText(TextRequest{Start: &TextPos{mid, 0}, End: &TextPos{mid, 7}, Selected: "Café ??"})
	if err != nil || e.ID != 1 || e.Text != "Café ??" || !bytes.Equal(same, out) {
		t.Fatalf("exact selection: %+v %v", e, err)
	}

	// Selecting across the edit replaces it with a new one.
	prefix, last := findRun(t, runs, "Tiny PDF "), findRun(t, runs, " form")
	over, e := edit(t, out, TextRequest{Start: &TextPos{prefix, 5}, End: &TextPos{last, 3}, Selected: "PDF Café ?? fo"})
	if e.ID != 2 || e.Original != "PDF Café ?? fo" {
		t.Fatalf("overlapping edit = %+v", e)
	}
	if _, edits := pageRuns(t, over); len(edits) != 1 || edits[0].ID != 2 {
		t.Fatalf("the earlier edit should be gone: %+v", edits)
	}
	over, _ = edit(t, over, TextRequest{Edit: 2, Text: "X"})
	if got := texts(mustRuns(t, over)); !strings.Contains(got, "Tiny |X|rm") {
		t.Fatalf("after replacing: %s", got)
	}
	// A third edit over the second gets a fresh id, never a replaced one.
	r2 := mustRuns(t, over)
	x := findRun(t, r2, "X")
	if _, e = edit(t, over, TextRequest{Start: &TextPos{x, 0}, End: &TextPos{findRun(t, r2, "rm"), 1}, Selected: "Xr"}); e.ID != 3 {
		t.Fatalf("id reused: %+v", e)
	}

	// Rewrite drops the history but keeps the result.
	small := d.Rewrite()
	if len(small) >= len(out) {
		t.Errorf("rewrite %d bytes, incremental %d", len(small), len(out))
	}
	runs2, edits2 := pageRuns(t, small)
	if texts(runs2) != texts(runs) || len(edits2) != 1 {
		t.Errorf("rewrite changed the page: %s", texts(runs2))
	}
	if f := fieldMap(t, small); f["name"].Value != "Ada Lovelace" {
		t.Errorf("rewrite lost form fields: %+v", f)
	}
}

func TestEditTextAcrossRuns(t *testing.T) {
	src := Sample(true)
	runs, _ := pageRuns(t, src)
	a, b := findRun(t, runs, "Full name"), findRun(t, runs, "Email")

	out, e := edit(t, src, TextRequest{Start: &TextPos{a, 5}, End: &TextPos{b, 2}, Selected: "nameEm"})
	if e.Original != "name Em" {
		t.Fatalf("runs on different lines should be joined with a space: %+v", e)
	}
	out, _ = edit(t, out, TextRequest{Edit: e.ID, Text: "X"})
	runs, _ = pageRuns(t, out)
	if got := texts(runs); !strings.Contains(got, "|Full |X|ail|") {
		t.Fatalf("after edit: %s", got)
	}
}

// runSpan returns where the run showing text starts and ends on the page (x).
func runSpan(t *testing.T, data []byte, text string) (float64, float64) {
	t.Helper()
	d, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := d.renderPage(d.pages()[0], 0, nil)
	for _, rn := range r.runs {
		if rn.text == text {
			x0, _ := rn.trm.apply(glyphX(rn, 0), 0) // the first glyph, after any shift
			x1, _ := rn.trm.apply(rn.adv, 0)
			return x0, x1
		}
	}
	t.Fatalf("no run %q", text)
	return 0, 0
}

func TestLongerTextIsSqueezedBeforeNextWord(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		src := Sample(compressed)
		runs, _ := pageRuns(t, src)
		basic := findRun(t, runs, "Basic")
		out, e := edit(t, src, TextRequest{Start: &TextPos{basic, 0}, End: &TextPos{basic, 5}, Selected: "Basic"})

		long := "Something much much longer"
		out, _ = edit(t, out, TextRequest{Edit: e.ID, Text: long})
		start, end := runSpan(t, out, long)
		pro, _ := runSpan(t, out, "Pro")
		if start != 172 || end >= pro {
			t.Fatalf("compressed=%v: %q spans %.1f-%.1f, next word starts at %.1f", compressed, long, start, end, pro)
		}

		// Short text keeps its natural width, and later text is unaffected.
		out, _ = edit(t, out, TextRequest{Edit: e.ID, Text: "Free"})
		if _, end := runSpan(t, out, "Free"); end-172 > 4*11*0.6 {
			t.Fatalf("short text was stretched: ends at %.1f", end)
		}
		if a, b := runSpan(t, out, "Pro"); b-a < 15 {
			t.Fatalf("scaling leaked into later text: Pro spans %.1f-%.1f", a, b)
		}
	}
}

// linePDF is a one-page PDF with Helvetica as /F1 and the given content.
func linePDF(content string) []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		streamObj("", content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f\r\n", len(objs)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n\r\n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

// helvWidth is the width of s in Helvetica 12.
func helvWidth(t *testing.T, s string) float64 {
	t.Helper()
	x0, x1 := runSpan(t, linePDF("BT /F1 12 Tf 0 0 Td ("+s+") Tj ET"), s)
	return x1 - x0
}

// gap is the space between the end of the run showing left and the start of
// the run showing right.
func gap(t *testing.T, data []byte, left, right string) float64 {
	t.Helper()
	_, end := runSpan(t, data, left)
	start, _ := runSpan(t, data, right)
	return start - end
}

func near(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.05 {
		t.Errorf("%s = %.3f, want %.3f", what, got, want)
	}
}

// The text after an edit follows it: a shorter edit closes the gap, a longer
// one pushes the rest along, and columns and other lines stay put.
func TestEditReflowsTheLine(t *testing.T) {
	space := 12 * 0.278
	end := 72 + helvWidth(t, "one two three") + space
	src := linePDF(fmt.Sprintf("BT /F1 12 Tf 72 700 Td (one two three) Tj ET BT /F1 12 Tf %.3f 700 Td (end) Tj ET "+
		"BT /F1 12 Tf 400 700 Td (col) Tj ET BT /F1 12 Tf 72 650 Td (below) Tj ET", end))
	runs := mustRuns(t, src)
	a := findRun(t, runs, "one two three")

	out, e := edit(t, src, TextRequest{Start: &TextPos{a, 4}, End: &TextPos{a, 13}, Selected: "two three"})
	near(t, "creating an edit moves the next word", gap(t, out, "two three", "end"), space)

	fixed := func(data []byte) {
		t.Helper()
		if x, _ := runSpan(t, data, "col"); x != 400 {
			t.Errorf("the column moved to %.2f", x)
		}
		if x, _ := runSpan(t, data, "below"); x != 72 {
			t.Errorf("the next line moved to %.2f", x)
		}
	}
	for name, text := range map[string]string{
		"shorter": "X",
		"longer":  "two three four five six",
		"overrun": strings.Repeat("w", 60),
	} {
		mod, _ := edit(t, out, TextRequest{Edit: e.ID, Text: text})
		near(t, name+": gap before the next word", gap(t, mod, text, "end"), space)
		fixed(mod)
		if _, x1 := runSpan(t, mod, "end"); x1 > 400-0.25*12+0.05 { // a quarter em is kept before a column
			t.Errorf("%s: the line runs into the column, ends at %.1f", name, x1)
		}
	}

	// Going back to the first text puts everything where it was.
	mod, _ := edit(t, out, TextRequest{Edit: e.ID, Text: "X"})
	mod, _ = edit(t, mod, TextRequest{Edit: e.ID, Text: "two three"})
	if x, _ := runSpan(t, mod, "end"); math.Abs(x-end) > 0.05 {
		t.Errorf("next word at %.3f, was %.3f", x, end)
	}
}

// Text that continues where the previous one ended follows by itself and
// must not be shifted twice.
func TestEditReflowKeepsContinuedText(t *testing.T) {
	src := linePDF("BT /F1 12 Tf 72 700 Td (one two three) Tj ( end) Tj ET")
	a := findRun(t, mustRuns(t, src), "one two three")
	out, e := edit(t, src, TextRequest{Start: &TextPos{a, 4}, End: &TextPos{a, 13}, Selected: "two three"})
	for _, text := range []string{"X", "a much longer replacement"} {
		out, _ = edit(t, out, TextRequest{Edit: e.ID, Text: text})
		near(t, "gap after "+text, gap(t, out, text, " end"), 0)
	}
}

// Selecting several words that are placed one by one closes the gap too.
func TestEditReflowAcrossRuns(t *testing.T) {
	space := 12 * 0.278
	beta := 72 + helvWidth(t, "alpha") + space
	gamma := beta + helvWidth(t, "beta") + space
	src := linePDF(fmt.Sprintf("BT /F1 12 Tf 72 700 Td (alpha) Tj ET BT /F1 12 Tf %.3f 700 Td (beta) Tj ET BT /F1 12 Tf %.3f 700 Td (gamma) Tj ET", beta, gamma))
	runs := mustRuns(t, src)
	a, b := findRun(t, runs, "alpha"), findRun(t, runs, "beta")
	out, e := edit(t, src, TextRequest{Start: &TextPos{a, 0}, End: &TextPos{b, 4}, Selected: "alphabeta"})
	if e.Original != "alpha beta" {
		t.Fatalf("original = %q", e.Original)
	}
	out, _ = edit(t, out, TextRequest{Edit: e.ID, Text: "x"})
	near(t, "gap before gamma", gap(t, out, "x", "gamma"), space)

	// Selecting only the first word leaves the rest of that run alone.
	out, _ = edit(t, src, TextRequest{Start: &TextPos{a, 0}, End: &TextPos{a, 5}, Selected: "alpha"})
	out, _ = edit(t, out, TextRequest{Edit: 1, Text: "a"})
	near(t, "gap before beta", gap(t, out, "a", "beta"), space)
	near(t, "gap before gamma", gap(t, out, "beta", "gamma"), space)
}

// Text pushed along by an earlier edit keeps its place when it is edited
// itself, whichever of the two was edited first.
func TestEditReflowSurvivesEditingShiftedText(t *testing.T) {
	space := 12 * 0.278
	first := 72 + helvWidth(t, "aaa bbb") + space
	src := linePDF(fmt.Sprintf("BT /F1 12 Tf 72 700 Td (aaa bbb) Tj ET BT /F1 12 Tf %.3f 700 Td (ccc ddd) Tj ET", first))
	runs := mustRuns(t, src)
	out, c := edit(t, src, TextRequest{Start: &TextPos{findRun(t, runs, "ccc ddd"), 0}, End: &TextPos{findRun(t, runs, "ccc ddd"), 3}, Selected: "ccc"})
	out, b := edit(t, out, TextRequest{Start: &TextPos{findRun(t, mustRuns(t, out), "aaa bbb"), 4}, End: &TextPos{findRun(t, mustRuns(t, out), "aaa bbb"), 7}, Selected: "bbb"})

	out, _ = edit(t, out, TextRequest{Edit: b.ID, Text: "b"})
	near(t, "gap before ccc", gap(t, out, "b", "ccc"), space)
	near(t, "gap before ddd", gap(t, out, "ccc", " ddd"), 0)

	out, _ = edit(t, out, TextRequest{Edit: c.ID, Text: "c"})
	near(t, "gap before c", gap(t, out, "b", "c"), space)
	near(t, "gap before ddd", gap(t, out, "c", " ddd"), 0)
}

func TestTJKerningIsPreserved(t *testing.T) {
	r := &run{trail: 30}
	for i, c := range "abcd" {
		r.glyphs = append(r.glyphs, runGlyph{glyph: glyph{bytes: []byte{byte(c)}}, kern: float64(i * 10)})
	}
	// [(a) -10 (b) -20 (c) -30 (d) -30] split at b|c|d keeps every number once.
	got := []Array{tjArray(r, 0, 1, true, true), tjArray(r, 1, 3, false, false), tjArray(r, 3, 4, true, true)}
	want := []Array{{String("a"), 10}, {String("b"), 20, String("c")}, {30, String("d"), 30}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestEncodings(t *testing.T) {
	if n := utf8.RuneCountInString(macRomanHigh); n != 128 {
		t.Fatalf("macRomanHigh has %d runes", n)
	}
	if len(asciiNames) != 95 || len(highNames) != 32 || len(latinNames) != 96 {
		t.Fatalf("glyph name tables: %d %d %d", len(asciiNames), len(highNames), len(latinNames))
	}
	for name, want := range map[string]string{"eacute": "é", "quoteright": "’", "uni20AC": "€", "a.sc": "a", "fi": "fi"} {
		if got := glyphText(name); got != want {
			t.Errorf("glyphText(%s) = %q", name, got)
		}
	}
	m, n := parseCMap([]byte("1 begincodespacerange <0000> <FFFF> endcodespacerange 2 beginbfchar <0003> <0020> <0024> <00410042> endbfchar 1 beginbfrange <0010> <0012> <0061> endbfrange"))
	if n != 2 || m[3] != " " || m[0x24] != "AB" || m[0x11] != "b" {
		t.Fatalf("cmap = %v %d", m, n)
	}
}

// Runs inside an edit say which one (data-e), so a click on them can change it.
func TestEditedRunsCarryTheEditID(t *testing.T) {
	src := Sample(false)
	runs, _ := pageRuns(t, src)
	title := findRun(t, runs, "Tiny PDF sample form")
	d, _ := Open(src)
	if pages, _ := d.Pages(nil); strings.Contains(pages[0].SVG, "data-e=") {
		t.Fatal("a page without edits has no data-e")
	}

	out, e := edit(t, src, TextRequest{Start: &TextPos{title, 9}, End: &TextPos{title, 15}, Selected: "sample"})
	out, _ = edit(t, out, TextRequest{Edit: e.ID, Text: "demo"})
	d, _ = Open(out)
	pages, _ := d.Pages(nil)
	m := regexp.MustCompile(`<text data-r="\d+" data-e="(\d+)"[^>]*>([^<]*)</text>`).FindAllStringSubmatch(pages[0].SVG, -1)
	if len(m) != 1 || m[0][1] != strconv.Itoa(e.ID) || m[0][2] != "demo" {
		t.Fatalf("edited runs = %q", m)
	}
}
