package pdf

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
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
			got := mustOpen(t, rangedPDF(t, tt.ranges)).Signatures()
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
	if got := mustOpen(t, data).Signatures()[0].Ranges; got != want {
		t.Errorf("ranges = %v, want %v", got, want)
	}
	// What is in the gap has to be what the signature says it holds.
	other := bytes.Replace(data, []byte("/Contents <48656c6c6f>"), []byte("/Contents (Hellu)     "), 1)
	if got := mustOpen(t, other).Signatures(); got[0].Sane {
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
	for _, s := range mustOpen(t, data).Signatures() {
		signed = append(signed, s.Signed)
		if s.Sane || s.Whole {
			t.Errorf("a signature without ranges is trusted: %+v", s)
		}
	}
	// the form first: a, b, empty; then what only the page has
	if want := []bool{true, false, false, true, true}; !reflect.DeepEqual(signed, want) {
		t.Errorf("signed = %v, want %v", signed, want)
	}
	if got := mustOpen(t, Sample(false)).Signatures(); len(got) != 0 {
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
	mustOpen(t, data).Signatures()
}

func TestLineBreaksInNames(t *testing.T) {
	for name, tt := range map[string]struct {
		t    string
		want bool
	}{
		"a plain name":            {"(signature)", false},
		"a line feed":             {`(a\nb)`, true},
		"a carriage return":       {`(a\rb)`, true},
		"UTF-16 holding the byte": {"<FEFF0A00>", true},
		"an indirect one":         {"5 0 R", true},
	} {
		data := numbered(
			"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R] >> >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R >>",
			"<< /FT /Sig /T "+tt.t+" >>",
			`(x\ny)`,
		)
		if got := mustOpen(t, data).LineBreakInNames(); got != tt.want {
			t.Errorf("%s = %t", name, got)
		}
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
