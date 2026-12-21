package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"tinypdf/internal/document"
)

// flowPDF is a one-page PDF: Helvetica as /F1, Helvetica-Bold as /F2 and a
// 2x2 RGB picture as /Im1 (object 7), with the given page content.
func flowPDF(content string) []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R /F2 6 0 R >> /XObject << /Im1 7 0 R >> >> >>",
		streamObj("", content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>",
		streamObj("/Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8", "abcdefghijkl"),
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

func extract(t *testing.T, data []byte) (*document.Document, map[string][]byte) {
	t.Helper()
	d, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	doc, images, err := d.Extract()
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("the extracted document is not valid: %v", err)
	}
	return doc, images
}

func plain(b document.Block) string {
	var s strings.Builder
	for _, r := range b.Runs {
		s.WriteString(r.Text)
	}
	return s.String()
}

func TestExtractFlowsTheText(t *testing.T) {
	doc, images := extract(t, flowPDF(strings.Join([]string{
		"BT /F2 24 Tf 72 720 Td (Annual report) Tj ET",
		"BT /F2 24 Tf 72 720 Td (Annual report) Tj ET", // drawn twice: a faked bold
		"BT /F1 11 Tf 72 680 Td (This is the first line of a paragraph that fills the width of the page nicely) Tj 0 -13 Td (and goes on here.) Tj ET",
		"BT /F1 11 Tf 72 640 Td (Second ) Tj /F2 11 Tf (bold) Tj /F1 11 Tf ( word, then the line is long enough to count as a body line.) Tj ET",
		"BT /F1 11 Tf 72 600 Td (- one) Tj ET",
		"BT /F1 11 Tf 72 587 Td (- two) Tj ET",
		"BT /F1 11 Tf 72 540 Td (Name) Tj 200 0 Td (Value) Tj ET",
		"q 100 0 0 50 72 300 cm /Im1 Do Q",
		"q 4 0 0 4 10 10 cm /Im1 Do Q", // a speck
	}, "\n")))

	type want struct{ kind, text string }
	wants := []want{
		{document.Heading1, "Annual report"},
		{document.Paragraph, "This is the first line of a paragraph that fills the width of the page nicely and goes on here."},
		{document.Paragraph, "Second bold word, then the line is long enough to count as a body line."},
		{document.Paragraph, "- one"},
		{document.Paragraph, "- two"},
		{document.Paragraph, "Name\tValue"},
		{document.Image, ""},
	}
	var got []string
	for _, b := range doc.Blocks {
		got = append(got, b.Kind+":"+plain(b))
	}
	if len(doc.Blocks) != len(wants) {
		t.Fatalf("blocks = %q", got)
	}
	for i, w := range wants {
		if b := doc.Blocks[i]; b.Kind != w.kind || plain(b) != w.text {
			t.Errorf("block %d = %s, want %s:%s", i, got[i], w.kind, w.text)
		}
	}

	// The heading is bold by being a heading; the bold word keeps its style.
	if h := doc.Blocks[0]; len(h.Runs) != 1 || h.Runs[0].Bold {
		t.Errorf("heading runs = %+v", h.Runs)
	}
	runs := doc.Blocks[2].Runs
	if len(runs) != 3 || runs[0].Bold || !runs[1].Bold || runs[1].Text != "bold" || runs[2].Bold {
		t.Errorf("styled runs = %+v", runs)
	}

	img := doc.Blocks[6]
	if img.Image != "7.png" || img.Width != 100 || img.Height != 50 {
		t.Errorf("image block = %+v", img)
	}
	if len(images) != 1 || !bytes.HasPrefix(images["7.png"], []byte("\x89PNG")) {
		t.Errorf("images = %v", len(images))
	}
}

func TestExtractWithoutAnythingToConvert(t *testing.T) {
	d, err := Open(flowPDF("0.5 g 10 10 100 100 re f"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Extract(); !errors.Is(err, document.ErrEmpty) {
		t.Fatalf("err = %v, want ErrEmpty", err)
	}
}

func TestExtractKeepsAScanButNotItsBackdrop(t *testing.T) {
	page := "q 612 0 0 792 0 0 cm /Im1 Do Q"
	// A page that is only a picture (a scan) keeps the picture.
	doc, _ := extract(t, flowPDF(page))
	if len(doc.Blocks) != 1 || doc.Blocks[0].Kind != document.Image {
		t.Fatalf("scan blocks = %+v", doc.Blocks)
	}
	// With a text layer over it, the picture would only repeat the text.
	doc, images := extract(t, flowPDF(page+"\nBT /F1 11 Tf 72 700 Td (Recognized text) Tj ET"))
	if len(doc.Blocks) != 1 || plain(doc.Blocks[0]) != "Recognized text" || len(images) != 0 {
		t.Fatalf("blocks = %+v, images = %d", doc.Blocks, len(images))
	}
}

func TestExtractSkipsSidewaysText(t *testing.T) {
	doc, _ := extract(t, flowPDF("BT /F1 40 Tf 0.7 0.7 -0.7 0.7 100 100 Tm (DRAFT) Tj ET\nBT /F1 11 Tf 72 700 Td (Real text) Tj ET"))
	if len(doc.Blocks) != 1 || plain(doc.Blocks[0]) != "Real text" {
		t.Fatalf("blocks = %+v", doc.Blocks)
	}
}

func TestExtractJoinsAHyphenatedWord(t *testing.T) {
	long := "A long line of body text that runs to the right edge of the text block, inter-"
	doc, _ := extract(t, flowPDF("BT /F1 11 Tf 72 700 Td ("+long+") Tj 0 -13 Td (national words follow and the sentence ends here.) Tj ET"))
	if len(doc.Blocks) != 1 || !strings.Contains(plain(doc.Blocks[0]), "inter-national words") {
		t.Fatalf("blocks = %+v", doc.Blocks)
	}
}
