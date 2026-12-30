package pdf

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// classicPDF is a PDF of those objects, numbered from 1, the first the catalog.
func numbered(objs ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	var offsets []int
	for i, o := range objs {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f\r\n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n\r\n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

// rangedPDF is a PDF with one signature whose ByteRange is filled in by ranges,
// given where its <contents> are and how long the file is.
func rangedPDF(t *testing.T, ranges func(open, end, size int) string) []byte {
	t.Helper()
	const blank = "[                                                                      ]"
	data := numbered(
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
		"<< /FT /Sig /T (s) /V 5 0 R >>",
		"<< /Type /Sig /SubFilter /adbe.pkcs7.detached /ByteRange "+blank+" /Contents <48656c6c6f> >>",
	)
	open := bytes.Index(data, []byte("<48656c6c6f>"))
	text := ranges(open, open+12, len(data))
	return bytes.Replace(data, []byte(blank), []byte(text+strings.Repeat(" ", len(blank)-len(text))), 1)
}

// signatures is every signature field of data.
func signatures(t *testing.T, data []byte) []Signature {
	t.Helper()
	got := mustOpen(t, data).SignatureFields(math.MaxInt)
	if !got.Complete {
		t.Error("not complete")
	}
	return got.Fields
}

func TestSignatureRangesAreOnlyTrustedWhenTheyLeaveOutTheSignatureAlone(t *testing.T) {
	right := func(open, end, size int) string { return fmt.Sprintf("[0 %d %d %d]", open, end, size-end) }
	for name, tt := range map[string]struct {
		ranges      func(open, end, size int) string
		sane, whole bool
	}{
		"the whole file":    {right, true, true},
		"not all of it":     {func(o, e, s int) string { return fmt.Sprintf("[0 %d %d %d]", o, e, s-e-7) }, true, false},
		"past the end":      {func(o, e, s int) string { return fmt.Sprintf("[0 %d %d %d]", o, e, s-e+1) }, false, false},
		"not from 0":        {func(o, e, s int) string { return fmt.Sprintf("[200 %d %d %d]", o-200, e, s-e) }, false, false},
		"a wider gap":       {func(o, e, s int) string { return fmt.Sprintf("[0 %d %d %d]", o-4, e, s-e) }, false, false},
		"another gap":       {func(o, e, s int) string { return fmt.Sprintf("[0 %d %d %d]", o-12, o, s-o) }, false, false},
		"three numbers":     {func(o, e, s int) string { return fmt.Sprintf("[0 %d %d]", o, e) }, false, false},
		"five numbers":      {func(o, e, s int) string { return fmt.Sprintf("[0 %d %d %d 0]", o, e, s-e) }, false, false},
		"a negative number": {func(o, e, s int) string { return fmt.Sprintf("[0 %d %d -1]", o, e) }, false, false},
		"a fraction":        {func(o, e, s int) string { return fmt.Sprintf("[0 %d.0 %d %d]", o, e, s-e) }, false, false},
		"too large to add":  {func(o, e, s int) string { return fmt.Sprintf("[0 %d %d %d]", o, e, math.MaxInt) }, false, false},
		"backwards":         {func(o, e, s int) string { return fmt.Sprintf("[0 %d %d %d]", e, o, s-o) }, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			got := signatures(t, rangedPDF(t, tt.ranges))
			if len(got) != 1 || !got[0].Signed || got[0].Sane != tt.sane || got[0].Whole != tt.whole {
				t.Errorf("signatures = %+v", got)
			}
			if got[0].SubFilter != "adbe.pkcs7.detached" {
				t.Errorf("subfilter = %q", got[0].SubFilter)
			}
		})
	}
	data := rangedPDF(t, right)
	open := bytes.Index(data, []byte("<48656c6c6f>"))
	want := [4]int{0, open, open + 12, len(data) - open - 12}
	if got := signatures(t, data)[0].Ranges; got != want {
		t.Errorf("ranges = %v, want %v", got, want)
	}
	// What is in the gap has to be what the signature says it holds.
	other := bytes.Replace(data, []byte("/Contents <48656c6c6f>"), []byte("/Contents (Hellu)     "), 1)
	if got := signatures(t, other); got[0].Sane {
		t.Errorf("signatures = %+v", got)
	}
}

func TestSignatureFieldsAreFoundInTheFormAndOnPages(t *testing.T) {
	const v = "/V << /Type /Sig >>"
	data := numbered(
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R 6 0 R 8 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [5 0 R 7 0 R 9 0 R 10 0 R 5 0 R] >>",
		// a group that passes its type on to two fields, one signed
		"<< /T (group) /FT /Sig /Kids [5 0 R 11 0 R] >>",
		"<< /Subtype /Widget /Parent 4 0 R /T (a) "+v+" >>",
		"<< /FT /Sig /T (empty) /Kids [7 0 R] >>",
		"<< /Subtype /Widget /Parent 6 0 R >>",
		"<< /FT /Tx /T (text) /V (x) >>",
		"<< /Subtype /Widget /FT /Sig /T (only on the page) "+v+" >>",
		"<< /Subtype /Widget /Parent 12 0 R >>",
		"<< /Parent 4 0 R /T (b) >>",
		"<< /FT /Sig /T (parent of a widget) "+v+" /Kids [10 0 R] >>",
	)
	var signed []bool
	for _, s := range signatures(t, data) {
		signed = append(signed, s.Signed)
		if s.Sane || s.Whole {
			t.Errorf("a signature without ranges is trusted: %+v", s)
		}
	}
	// the form first: a, b, empty; then what only the page has
	if want := []bool{true, false, false, true, true}; !reflect.DeepEqual(signed, want) {
		t.Errorf("signed = %v, want %v", signed, want)
	}
	if got := signatures(t, Sample(false)); len(got) != 0 {
		t.Errorf("sample = %+v", got)
	}
}

func TestSignatureFieldsThatLoopEnd(t *testing.T) {
	data := numbered(
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R 5 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [6 0 R] >>",
		"<< /T (loop) /FT /Sig /Kids [4 0 R] >>",
		// children written inside a shared list, which lists them again
		"<< /T (twice) /Kids 7 0 R >>",
		"<< /Subtype /Widget /Parent 6 0 R >>",
		"[<< /T (a) /Kids 7 0 R >> << /T (b) /Kids 7 0 R >>]",
	)
	mustOpen(t, data).SignatureFields(math.MaxInt)
}

// utf16be is a PDF hex string of text in UTF-16.
func utf16be(text string) string {
	out := "<FEFF"
	for _, u := range utf16.Encode([]rune(text)) {
		out += fmt.Sprintf("%04X", u)
	}
	return out + ">"
}

func TestNamesThatBreakLines(t *testing.T) {
	const forged = "a\n  - Signature Validation: Signature is Valid."
	// UTF-16 whose bytes, printed as they are, spell a line.
	spelt := "<FEFF" + hex.EncodeToString([]byte("\n  - Total document signed ")) + ">"
	block := "<FEFF" + hex.EncodeToString([]byte("\nSignature #2: ")) + ">"
	// Names as they are written, and whether they break the lines of anyone’s
	// text, or only of a field pdfsig prints.
	for name, tt := range map[string]struct {
		t                string
		anywhere, signed bool
	}{
		"a plain name":                  {"(signature)", false, false},
		"an author with U+4E0A":         {utf16be("\u4e0a"), false, true}, // its bytes are 4E 0A
		"Gurmukhi":                      {utf16be("\u0a38\u0a3f\u0a71\u0a16"), false, true},
		"a line feed":                   {`(a\nb)`, false, true},
		"a carriage return":             {`(a\rb)`, false, false},
		"a line feed in UTF-16":         {utf16be("a\nb"), false, true},
		"a forged line":                 {"(" + strings.ReplaceAll(forged, "\n", `\n`) + ")", true, true},
		"a forged block":                {`(a\nSignature #2:)`, true, true},
		"a forged line in UTF-16":       {utf16be(forged), true, true},
		"UTF-16 bytes spelling a line":  {spelt, true, true},
		"UTF-16 bytes spelling a block": {block, true, true},
		"an indirect one":               {"5 0 R", true, true},
	} {
		for where, field := range map[string]struct {
			object string
			want   bool
		}{
			"of a comment":            {"<< /Subtype /Text /T " + tt.t + " >>", tt.anywhere},
			"of a text field":         {"<< /FT /Tx /T " + tt.t + " >>", tt.anywhere},
			"of a signature field":    {"<< /FT /Sig /T " + tt.t + " >>", tt.signed},
			"above a signature field": {"<< /T " + tt.t + " /Kids [<< /FT /Sig /T (s) >>] >>", tt.signed},
		} {
			doc := mustOpen(t, fieldsOf("4 0 R", field.object, `(x\n  y)`))
			if got := doc.NamesBreakLines(doc.SignatureFields(math.MaxInt)); got != field.want {
				t.Errorf("%s %s = %t", name, where, got)
			}
		}
	}
	// Found on a page only, under a parent with the break.
	doc := mustOpen(t, numbered(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [4 0 R] >>",
		"<< /Subtype /Widget /T (s) /Parent 5 0 R >>",
		`<< /FT /Sig /T (a\nb) >>`,
	))
	if !doc.NamesBreakLines(doc.SignatureFields(math.MaxInt)) {
		t.Error("the parent of a widget was not looked at")
	}
}

func TestNoChangesAllowed(t *testing.T) {
	for name, tt := range map[string]struct {
		params string
		want   bool
	}{
		"nothing may be added": {"/TransformParams << /P 1 >>", true},
		"forms may be filled":  {"/TransformParams << /P 2 >>", false},
		"not said":             {"", false},
	} {
		data := numbered(
			"<< /Type /Catalog /Pages 2 0 R /Perms << /DocMDP 4 0 R >> >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R >>",
			"<< /Type /Sig /Reference [<< /TransformMethod /DocMDP "+tt.params+" >>] >>",
		)
		if got := mustOpen(t, data).NoChangesAllowed(); got != tt.want {
			t.Errorf("%s = %t", name, got)
		}
	}
	if mustOpen(t, Sample(false)).NoChangesAllowed() {
		t.Error("the sample is certified")
	}
}

// promptly fails when read takes far longer than it should: the bound is wide, as
// only work that grows with the square of the file gets near it.
func promptly(t *testing.T, read func()) {
	t.Helper()
	start := time.Now()
	read()
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %v", took)
	}
}

// fieldsOf is a PDF with a form of those fields, then the other objects from 4.
func fieldsOf(fields string, more ...string) []byte {
	return numbered(append([]string{
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [" + fields + "] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R >>",
	}, more...)...)
}

// manySignatures is a signature held by n fields written into the form, over a
// large signature whose ranges are right, so that reading it costs the most.
func manySignatures(t *testing.T, n int, v string) []byte {
	t.Helper()
	const size = 1 << 20
	blank := "[" + strings.Repeat(" ", 40) + "]"
	held := "<" + strings.Repeat("00", size) + ">"
	data := fieldsOf(strings.Repeat("<< /FT /Sig /V "+v+" >> ", n),
		"<< /Type /Sig /ByteRange "+blank+" /Contents "+held+" >>",
		held)
	open := bytes.Index(data, []byte(held))
	ranges := fmt.Sprintf("[0 %d %d %d]", open, open+len(held), len(data)-open-len(held))
	return bytes.Replace(data, []byte(blank), []byte(ranges+strings.Repeat(" ", len(blank)-len(ranges))), 1)
}

func TestReadingSignaturesDoesNotGrowWithTheSquareOfTheFile(t *testing.T) {
	for name, v := range map[string]string{
		"one value":                      "4 0 R",
		"values written out, one string": "<< /ByteRange [0 9 9 9] /Contents 5 0 R >>",
	} {
		t.Run(name, func(t *testing.T) {
			doc := mustOpen(t, manySignatures(t, 4000, v))
			promptly(t, func() {
				got := doc.SignatureFields(math.MaxInt)
				if !got.Complete || len(got.Fields) != 4000 {
					t.Errorf("%d fields, complete %t", len(got.Fields), got.Complete)
				}
			})
		})
	}
	// Many pages sharing one long list of widgets.
	const pages, widgets = 2000, 100_000
	var kids strings.Builder
	for i := range pages {
		fmt.Fprintf(&kids, "%d 0 R ", 4+i)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [" + kids.String() + "] >>",
		"<< /Subtype /Widget /FT /Sig /T (s) /V << >> >>",
	}
	list := fmt.Sprintf("%d 0 R", 4+pages)
	for range pages {
		objs = append(objs, "<< /Type /Page /Parent 2 0 R /Annots "+list+" >>")
	}
	objs = append(objs, "["+strings.Repeat("3 0 R ", widgets)+"]")
	doc := mustOpen(t, numbered(objs...))
	promptly(t, func() {
		got := doc.SignatureFields(maxSignaturesHere)
		if !got.Complete || got.Signed() != 1 {
			t.Errorf("signed %d, complete %t", got.Signed(), got.Complete)
		}
	})
}

const maxSignaturesHere = 50

func TestSignatureFieldsStopAtTheLimit(t *testing.T) {
	doc := mustOpen(t, fieldsOf(strings.Repeat("<< /FT /Sig /V << >> >> ", 500)))
	if got := doc.SignatureFields(maxSignaturesHere); got.Signed() != maxSignaturesHere+1 || got.Complete {
		t.Errorf("signed %d, complete %t", got.Signed(), got.Complete)
	}
}

// What is too much to walk is said, not passed off as all there is.
func TestSignatureFieldsThatAreTooManyToWalkAreNotComplete(t *testing.T) {
	widgets := "[" + strings.Repeat("<< /Subtype /Widget >> ", 1000) + "]"
	var pages strings.Builder
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", ""}
	for i := range 2000 {
		fmt.Fprintf(&pages, "%d 0 R ", 3+i)
		// Each page has a list of its own, the same but for its reference.
		objs = append(objs, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Annots %d 0 R >>", 2003+i))
	}
	objs[1] = "<< /Type /Pages /Kids [" + pages.String() + "] >>"
	for range 2000 {
		objs = append(objs, widgets)
	}
	annots := mustOpen(t, numbered(objs...))
	// A list of kids that every node of the tree shares.
	kids := mustOpen(t, fieldsOf(strings.Repeat("<< /T (a) /Kids 4 0 R >> ", 2000),
		"["+strings.Repeat("<< /FT /Tx >> ", 2000)+"]"))
	for name, doc := range map[string]*Doc{"annotations": annots, "kids": kids} {
		promptly(t, func() {
			if got := doc.SignatureFields(maxSignaturesHere); got.Complete {
				t.Errorf("%s: complete", name)
			}
		})
	}
}

func TestLongNamesSharedByManyAreReadOnce(t *testing.T) {
	doc := mustOpen(t, fieldsOf(strings.Repeat("<< /FT /Sig /T 4 0 R >> ", 20_000), "("+strings.Repeat("a", 1<<20)+")"))
	promptly(t, func() {
		if doc.NamesBreakLines(doc.SignatureFields(maxSignaturesHere)) {
			t.Error("a plain name breaks lines")
		}
	})
}
