package pdf

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// middle is a mark in the middle of the page, upright.
var middle = Placement{Size: 0.5, Opacity: 0.3}

func textStamp(t *testing.T, text string) Stamp {
	t.Helper()
	s, err := TextStamp(text)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// halfStamp is a 200x100 opaque picture.
func halfStamp(t *testing.T) Stamp {
	t.Helper()
	s, err := ImageStamp(encodePNG(t, image.NewGray(image.Rect(0, 0, 200, 100))))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func watermarked(t *testing.T, data []byte, s Stamp, p Placement) []byte {
	t.Helper()
	out, err := mustOpen(t, data).Watermark(context.Background(), s, p, 50<<20)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// onePage is a PDF of one page with the entries and the content given.
func onePage(entries, content string) []byte {
	return buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Contents 4 0 R "+entries+" >>",
		streamObj("", content),
	)
}

// pageContent is what the i-th page draws itself.
func pageContent(t *testing.T, d *Doc, i int) string {
	t.Helper()
	return string(d.content(d.pages()[i]))
}

// wrapped is the form that holds what the i-th page drew before.
func wrapped(t *testing.T, d *Doc, i int) (Ref, *Stream) {
	t.Helper()
	pg := d.pages()[i]
	ref, ok := d.dict(pg.resources["XObject"])["TinyWmPage"].(Ref)
	s, isStream := d.Resolve(ref).(*Stream)
	if !ok || !isStream || d.name(s.Dict["Subtype"]) != "Form" {
		t.Fatalf("page %d has no form of its old content: %v", i, pg.resources)
	}
	return ref, s
}

// imageCorners are where the corners of the picture of a mark land on the page
// as it is shown (y down): bottom left, bottom right, top left, top right.
func imageCorners(t *testing.T, d *Doc, i int) [4][2]float64 {
	t.Helper()
	pg := d.pages()[i]
	base, _, _ := pg.view()
	var m matrix
	for _, o := range parseContent(d.content(pg)) {
		if o.name == "cm" {
			m = matrix(nums(o.args))
		}
	}
	var out [4][2]float64
	for j, c := range [][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		x, y := m.apply(c[0], c[1])
		out[j][0], out[j][1] = base.apply(x, y)
	}
	return out
}

func bounds(c [4][2]float64) (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = c[0][0], c[0][1], c[0][0], c[0][1]
	for _, p := range c[1:] {
		x0, y0, x1, y1 = min(x0, p[0]), min(y0, p[1]), max(x1, p[0]), max(y1, p[1])
	}
	return
}

func TestWatermarkWritesTextOnEveryPage(t *testing.T) {
	const text = "Confidencial — Óscar ñ (draft) \\ €"
	src := pagesPDF(3)
	out := watermarked(t, src, textStamp(t, text), middle)
	got := mustOpen(t, out)
	pages, _ := got.Pages(nil)
	if len(pages) != 3 {
		t.Fatalf("pages = %d", len(pages))
	}
	for i, p := range pages {
		if !strings.Contains(p.SVG, fmt.Sprintf(">Page %d<", i+1)) {
			t.Errorf("page %d lost its text: %s", i+1, p.SVG)
		}
		if !strings.Contains(p.SVG, ">Confidencial — Óscar ñ (draft) \\ €<") {
			t.Errorf("page %d has no watermark: %s", i+1, p.SVG)
		}
		if !strings.Contains(p.SVG, `fill="#808080" fill-opacity="0.3"`) {
			t.Errorf("page %d: not gray and see-through: %s", i+1, p.SVG)
		}
	}
	if !bytes.Equal(src, pagesPDF(3)) {
		t.Fatal("the document was changed")
	}
}

func TestTextStampRefusesWhatHelveticaCannotWrite(t *testing.T) {
	for _, tt := range []struct {
		text string
		bad  rune
	}{
		{"Ω", 'Ω'}, {"Zażółć", 'ż'}, {"Łódź", 'Ł'}, {"draft 草稿", '草'}, {"a😀", '😀'}, {"Привет", 'П'}, {"e\u0301", '\u0301'}, {"a\nb", '\n'},
	} {
		_, err := TextStamp(tt.text)
		var unwritable *UnwritableError
		if !errors.As(err, &unwritable) || unwritable.Rune != tt.bad {
			t.Errorf("TextStamp(%q) = %v, want it to name %q", tt.text, err, tt.bad)
		}
	}
}

func TestHelveticaWidths(t *testing.T) {
	for text, want := range map[string]float64{
		"A": 667, "i": 222, " ": 278, "Ó": 778, "€": 556, "—": 1000, "’": 222, "ß": 611, "ÿ": 500, "©": 737,
		"ñandú": 556 + 556 + 556 + 556 + 556,
	} {
		if got := helveticaWidth(toWinAnsi(text)); !within(got*1000, want) {
			t.Errorf("width of %q = %v, want %v", text, got*1000, want)
		}
	}
}

// The text is centered by its real width.
func TestWatermarkCentersTheText(t *testing.T) {
	src := onePage("/MediaBox [0 0 600 800]", "")
	out := watermarked(t, src, textStamp(t, "Wii"), Placement{Size: 0.5, Opacity: 1})
	var m matrix
	var size, x float64
	for _, o := range parseContent(mustOpen(t, out).content(mustOpen(t, out).pages()[0])) {
		switch o.name {
		case "cm":
			m = matrix(nums(o.args))
		case "Tf":
			size = nums(o.args[1:])[0]
		case "Td":
			x = nums(o.args)[0]
		}
	}
	width := (944 + 222 + 222) / 1000.0 * size
	left, _ := m.apply(x, 0)
	right, _ := m.apply(x+width, 0)
	if !within(width, 300) || !within(left, 150) || !within(right, 450) {
		t.Errorf("from %v to %v, %v wide", left, right, width)
	}
}

func TestWatermarkAnchorsOnThePageAsShown(t *testing.T) {
	anchors := map[string][2]int{"top left": {-1, -1}, "top": {0, -1}, "top right": {1, -1}, "left": {-1, 0}, "center": {0, 0},
		"right": {1, 0}, "bottom left": {-1, 1}, "bottom": {0, 1}, "bottom right": {1, 1}}
	stamp := halfStamp(t)
	for _, turn := range []int{0, 90, 180, 270, -90, -270, 450} {
		// A box that doesn't start at the origin, its corners in the odd order.
		src := onePage(fmt.Sprintf("/MediaBox [350 500 50 100] /Rotate %d", turn), "")
		w, h := 300.0, 400.0
		if ((turn%360)+360)%180 == 90 {
			w, h = h, w
		}
		margin := 0.04 * min(w, h)
		for name, a := range anchors {
			got := mustOpen(t, watermarked(t, src, stamp, Placement{Across: a[0], Down: a[1], Size: 0.4, Opacity: 1}))
			c := imageCorners(t, got, 0)
			x0, y0, x1, y1 := bounds(c)
			bw, bh := 0.4*w, 0.2*w
			wantX := map[int]float64{-1: margin, 0: (w - bw) / 2, 1: w - margin - bw}[a[0]]
			wantY := map[int]float64{-1: margin, 0: (h - bh) / 2, 1: h - margin - bh}[a[1]]
			if !within(x0, wantX) || !within(y0, wantY) || !within(x1-x0, bw) || !within(y1-y0, bh) {
				t.Errorf("rotate %d, %s: at %.2f,%.2f %.2fx%.2f, want %.2f,%.2f %.2fx%.2f", turn, name, x0, y0, x1-x0, y1-y0, wantX, wantY, bw, bh)
			}
			// Upright as shown: its top is up and its left is left.
			if !(within(c[2][0], x0) && within(c[2][1], y0) && within(c[1][0], x1) && within(c[1][1], y1)) {
				t.Errorf("rotate %d, %s: not upright: %v", turn, name, c)
			}
		}
	}
}

func TestWatermarkTurnsCounterclockwise(t *testing.T) {
	src := onePage("/MediaBox [0 0 600 800] /Rotate 90", "")
	got := mustOpen(t, watermarked(t, src, halfStamp(t), Placement{Across: -1, Down: -1, Size: 0.25, Opacity: 1, Rotation: 90}))
	c := imageCorners(t, got, 0) // shown 800x600: the mark is 200x100, standing up
	x0, y0, x1, y1 := bounds(c)
	if !within(x0, 24) || !within(y0, 24) || !within(x1-x0, 100) || !within(y1-y0, 200) {
		t.Errorf("at %v,%v %vx%v", x0, y0, x1-x0, y1-y0)
	}
	// Its top left goes to the bottom left, its bottom left to the bottom right.
	if !within(c[2][0], x0) || !within(c[2][1], y1) || !within(c[0][0], x1) || !within(c[0][1], y1) {
		t.Errorf("corners = %v", c)
	}
}

func TestWatermarkIsScaledDownToFitThePage(t *testing.T) {
	src := onePage("/MediaBox [0 0 1000 100]", "")
	got := mustOpen(t, watermarked(t, src, halfStamp(t), Placement{Size: 1, Opacity: 1, Rotation: 45}))
	x0, y0, x1, y1 := bounds(imageCorners(t, got, 0))
	if !within(y0, 4) || !within(y1, 96) || !within((x0+x1)/2, 500) || x0 < 0 || x1 > 1000 {
		t.Errorf("at %v,%v to %v,%v", x0, y0, x1, y1)
	}
}

func TestWatermarkReadsOddPageBoxes(t *testing.T) {
	tests := []struct {
		name    string
		entries string
		box     [4]float64 // what is seen, in page space
	}{
		{"no box", "", [4]float64{0, 0, 612, 792}},
		{"crop inside media", "/MediaBox [0 0 600 800] /CropBox [100 100 300 500]", [4]float64{100, 100, 300, 500}},
		{"crop past media", "/MediaBox [0 0 600 800] /CropBox [500 700 900 900]", [4]float64{500, 700, 600, 800}},
		{"crop beside media", "/MediaBox [0 0 600 800] /CropBox [700 900 900 950]", [4]float64{0, 0, 600, 800}},
		{"empty crop", "/MediaBox [0 0 600 800] /CropBox [5 5 5 500]", [4]float64{0, 0, 600, 800}},
		{"empty media", "/MediaBox [0 0 0 0]", [4]float64{0, 0, 612, 792}},
		{"short media", "/MediaBox [0 0 100]", [4]float64{0, 0, 612, 792}},
		{"reversed", "/MediaBox [600 800 0 0] /CropBox [300 500 100 100]", [4]float64{100, 100, 300, 500}},
		{"negative origin", "/MediaBox [-300 -400 300 400]", [4]float64{-300, -400, 300, 400}},
		{"far away", "/MediaBox [50000 50000 50600 50800]", [4]float64{50000, 50000, 50600, 50800}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := watermarked(t, onePage(tt.entries, ""), halfStamp(t), Placement{Across: -1, Down: 1, Size: 0.5, Opacity: 1})
			d := mustOpen(t, out)
			var m matrix
			for _, o := range parseContent(d.content(d.pages()[0])) {
				if o.name == "cm" {
					m = matrix(nums(o.args))
				}
			}
			w, h := tt.box[2]-tt.box[0], tt.box[3]-tt.box[1]
			margin := 0.04 * min(w, h)
			x, y := m.apply(0, 0)
			x1, _ := m.apply(1, 0)
			if !within(x, tt.box[0]+margin) || !within(y, tt.box[1]+margin) || !within(x1-x, w/2) {
				t.Errorf("at %v,%v %v wide, want %v,%v %v wide", x, y, x1-x, tt.box[0]+margin, tt.box[1]+margin, w/2)
			}
		})
	}
}

func TestWatermarkReadsInheritedBoxesAndTurns(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 /MediaBox 4 0 R /Rotate -90 >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"[0 0 5 0 R 400]",
		"300",
	)
	got := mustOpen(t, watermarked(t, src, halfStamp(t), Placement{Across: -1, Down: -1, Size: 0.5, Opacity: 1}))
	x0, y0, x1, y1 := bounds(imageCorners(t, got, 0))
	if !within(x0, 12) || !within(y0, 12) || !within(x1-x0, 200) || !within(y1-y0, 100) {
		t.Errorf("at %v,%v %vx%v", x0, y0, x1-x0, y1-y0)
	}
}

// Whatever a page draws is kept apart, so the mark is drawn the same after it.
func TestWatermarkIsNotTouchedByThePage(t *testing.T) {
	const font = "/Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >>"
	stamp := textStamp(t, "MARK")
	draw := func(content string) (string, string, []byte) {
		t.Helper()
		out := watermarked(t, onePage(font, content), stamp, middle)
		d := mustOpen(t, out)
		pages, _ := d.Pages(nil)
		mark := regexp.MustCompile(`<text[^>]*>MARK</text>`).FindString(pages[0].SVG)
		return pageContent(t, d, 0), mark, out
	}
	clean, mark, _ := draw("0 0 1 rg")
	if mark == "" || !strings.HasPrefix(clean, "q /TinyWmPage Do Q\n") {
		t.Fatalf("clean = %q, mark = %q", clean, mark)
	}
	for name, content := range map[string]string{
		"restores it never saved": "Q Q Q 3 0 0 3 0 0 cm",
		"saves it never restores": "q q q 0 0 0 0 0 0 cm 1 1 1 rg",
		"open text":               "BT /F1 12 Tf 3 Tr 500 Tz 9 Tc",
		"open string":             "BT /F1 12 Tf (never closed",
		"open hex string":         "<0041",
		"open dictionary":         "/P << /MCID 1",
		"open array":              "BT [(a)",
		"open inline image":       "BI /W 1 /H 1 /CS /G /BPC 8 ID x",
		"open clip":               "0 0 1 1 re W n",
		"the names of the mark":   "/TinyWmPage Do /TinyWmGS gs /TinyWmFont 12 Tf",
	} {
		t.Run(name, func(t *testing.T) {
			own, got, out := draw(content)
			if own != clean || got != mark {
				t.Errorf("page draws %q, want %q\nmark %s\nwant %s", own, clean, got, mark)
			}
			d := mustOpen(t, out)
			_, form := wrapped(t, d, 0)
			if data, err := d.decode(form); err != nil || string(data) != content {
				t.Errorf("the form holds %q, %v", data, err)
			}
		})
	}
}

// Marked content left open could hide what comes after it, so it is closed.
func TestWatermarkClosesMarkedContent(t *testing.T) {
	for content, want := range map[string]int{
		"/OC /hidden BDC":                              1,
		"/A BMC /B << /MCID 0 >> BDC":                  2,
		"/A BMC EMC EMC EMC /B BMC":                    1,
		"/A BMC EMC":                                   0,
		"(BDC) Tj % BDC\n/BDC <BD> BI ID BDC BMC EI n": 0,
		"/P <</T (a\\) BDC)>> BDC":                     1,
	} {
		d := mustOpen(t, watermarked(t, onePage("", content), textStamp(t, "x"), middle))
		got := pageContent(t, d, 0)
		if n := strings.Count(got, "EMC\n"); n != want || want > 0 && strings.Index(got, "EMC") < strings.Index(got, "Do Q") {
			t.Errorf("%q: %d closed, want %d: %q", content, n, want, got)
		}
	}
}

func TestWatermarkGivesThePageNoneOfItsOldNames(t *testing.T) {
	// The resources are shared by the pages and already use the mark's names.
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /Resources 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>",
		"<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>",
		"<< /Font << /TinyWmFont 7 0 R >> /ExtGState << /TinyWmGS << /ca 0 >> >> >>",
		streamObj("", "BT /TinyWmFont 12 Tf 20 30 Td (body) Tj ET"),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>",
	)
	out := watermarked(t, src, textStamp(t, "MARK"), middle)
	d := mustOpen(t, out)
	first, form := wrapped(t, d, 0)
	second, _ := wrapped(t, d, 1)
	if first != second {
		t.Error("pages that share their content should share one copy of it")
	}
	if form.Dict["Resources"] != (Ref{5, 0}) {
		t.Errorf("the form's resources = %v", form.Dict["Resources"])
	}
	for _, pg := range d.pages() {
		if got := d.name(d.dict(d.dict(pg.resources["Font"])["TinyWmFont"])["BaseFont"]); got != "Helvetica" {
			t.Errorf("the mark's font = %s", got)
		}
	}
	if n := bytes.Count(out, []byte("/Subtype /Form")); n != 1 {
		t.Errorf("%d forms", n)
	}
}

func TestWatermarkJoinsSplitContent(t *testing.T) {
	page := func(filter string) []byte {
		return buildPDF("",
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
			"[5 0 R 6 0 R]",
			streamObj("", "q 1 0 0 1 5 5"),
			streamObj(filter, "cm Q"),
		)
	}
	d := mustOpen(t, watermarked(t, page(""), textStamp(t, "x"), middle))
	_, form := wrapped(t, d, 0)
	if data, err := d.decode(form); err != nil || string(data) != "q 1 0 0 1 5 5\ncm Q" {
		t.Errorf("the form holds %q, %v", data, err)
	}
	_, err := mustOpen(t, page("/Filter /LZWDecode")).Watermark(context.Background(), textStamp(t, "x"), middle, 50<<20)
	if !errors.Is(err, ErrUnmarkable) {
		t.Errorf("content that can't be joined: %v", err)
	}
}

func TestWatermarkJoinsEncodedContent(t *testing.T) {
	for _, e := range encodings {
		t.Run(e.name, func(t *testing.T) {
			src := buildPDF("",
				"<< /Type /Catalog /Pages 2 0 R >>",
				"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
				"<< /Type /Page /Parent 2 0 R /Contents [4 0 R 5 0 R] >>",
				streamObj(e.filter, e.encode("q 1 0 0 1 5 5")),
				streamObj(e.filter, e.encode("cm Q")),
			)
			d := mustOpen(t, watermarked(t, src, textStamp(t, "x"), middle))
			_, form := wrapped(t, d, 0)
			if data, err := d.decode(form); err != nil || string(data) != "q 1 0 0 1 5 5\ncm Q" {
				t.Errorf("the form holds %q, %v", data, err)
			}
		})
	}
}

func TestWatermarkKeepsOneStreamAsItIsPacked(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		streamObj("/Filter /LZWDecode", "packed some other way"),
	)
	d := mustOpen(t, watermarked(t, src, textStamp(t, "x"), middle))
	_, form := wrapped(t, d, 0)
	if form.Dict["Filter"] != Name("LZWDecode") || string(form.Data) != "packed some other way" {
		t.Errorf("form = %v %q", form.Dict, form.Data)
	}
}

func TestWatermarkIsAFreshFile(t *testing.T) {
	const font = "/Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >>"
	base := onePage(font+" /Thumb 4 0 R /PieceInfo << /Private 4 0 R >>", "BT /F1 12 Tf (first) Tj ET")
	d := mustOpen(t, base)
	u := d.newUpdate()
	u.objs[4] = &Stream{Dict: Dict{}, Data: []byte("BT /F1 12 Tf (second) Tj ET")}
	src, err := u.bytes()
	if err != nil {
		t.Fatal(err)
	}

	out := watermarked(t, src, textStamp(t, "MARK"), middle)
	if Updates(out) != 1 || bytes.Contains(out, []byte("/Prev")) || bytes.HasPrefix(out, base) {
		t.Errorf("an update was appended: %d sections", Updates(out))
	}
	if bytes.Contains(out, []byte("(first)")) {
		t.Error("an old version of the page is still in the file")
	}
	page := mustOpen(t, out).pages()[0].dict
	if page["Thumb"] != nil || page["PieceInfo"] != nil {
		t.Errorf("the page keeps a picture of what it was: %v", page)
	}
	// And it can be marked again.
	again := watermarked(t, out, textStamp(t, "TWICE"), Placement{Down: 1, Size: 0.5, Opacity: 1})
	pages, _ := mustOpen(t, again).Pages(nil)
	for _, want := range []string{">second<", ">MARK<", ">TWICE<"} {
		if !strings.Contains(pages[0].SVG, want) {
			t.Errorf("%s is gone: %s", want, pages[0].SVG)
		}
	}
}

// The other tools go on working on a watermarked PDF.
func TestWatermarkedPagesCanBeOrganized(t *testing.T) {
	out := organize(t, watermarked(t, pagesPDF(3), textStamp(t, "MARK"), middle), pick(1)...)
	pages, _ := mustOpen(t, out).Pages(nil)
	if len(pages) != 1 || !strings.Contains(pages[0].SVG, ">Page 2<") || !strings.Contains(pages[0].SVG, ">MARK<") {
		t.Errorf("pages = %+v", pages)
	}
	if bytes.Contains(out, []byte("(Page 1)")) {
		t.Error("a page left out is still there")
	}
}

// A page that leaves more open than any document would is refused.
func TestWatermarkRefusesEndlessMarkedContent(t *testing.T) {
	src := onePage("", strings.Repeat("/A BMC ", maxOpenMarks+1))
	if _, err := mustOpen(t, src).Watermark(context.Background(), textStamp(t, "x"), middle, 1<<20); !errors.Is(err, ErrUnmarkable) {
		t.Errorf("err = %v", err)
	}
}

func TestWatermarkKeepsFieldsLinksAndParts(t *testing.T) {
	src := merge(t, Sample(false), pagesPDF(2))
	before := mustOpen(t, src)
	got := mustOpen(t, watermarked(t, src, textStamp(t, "x"), middle))
	if fieldNames(got) != fieldNames(before) || got.PageCount() != before.PageCount() {
		t.Errorf("fields %q, %d pages", fieldNames(got), got.PageCount())
	}
	if len(got.Parts()) != len(before.Parts()) {
		t.Errorf("parts = %+v", got.Parts())
	}
	if fmt.Sprint(annots(got)) != fmt.Sprint(annots(before)) {
		t.Errorf("annotations = %v, want %v", annots(got), annots(before))
	}
}

func TestWatermarkDropsWhatWouldBeShownInstead(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R /NeedsRendering true /AcroForm << /Fields [] /XFA (form) >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R >>",
	)
	out := watermarked(t, src, textStamp(t, "x"), middle)
	if bytes.Contains(out, []byte("XFA")) || bytes.Contains(out, []byte("NeedsRendering")) {
		t.Error("XFA viewers would not show the pages")
	}
}

func TestWatermarkRefusesWhatItCannotMark(t *testing.T) {
	ctx := context.Background()
	stamp := textStamp(t, "x")
	inline := buildPDF("", "<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [<< /Type /Page >>] /Count 1 >>")
	if _, err := mustOpen(t, inline).Watermark(ctx, stamp, middle, 1<<20); !errors.Is(err, ErrUnmarkable) {
		t.Errorf("a page written in the list: %v", err)
	}
	if _, err := mustOpen(t, pagesPDF(3)).Watermark(ctx, stamp, middle, 600); !errors.Is(err, ErrMarkedTooLarge) {
		t.Errorf("past the limit: %v", err)
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := mustOpen(t, pagesPDF(3)).Watermark(stopped, stamp, middle, 1<<20); !errors.Is(err, context.Canceled) {
		t.Errorf("after it was stopped: %v", err)
	}
}

// Pages that use one large content stream with resources of their own would each
// need a copy of it.
func TestWatermarkDoesNotCopyPastItsLimit(t *testing.T) {
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", "", streamObj("", strings.Repeat("n\n", 1<<19))}
	var kids []string
	for i := range 100 {
		kids = append(kids, fmt.Sprintf("%d 0 R", i+4))
		objs = append(objs, "<< /Type /Page /Parent 2 0 R /Contents 3 0 R /Resources << >> >>")
	}
	for i := range 100 { // an object for the resources of each, so they differ
		objs[i+3] = fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents 3 0 R /Resources %d 0 R >>", i+104)
	}
	for range 100 {
		objs = append(objs, "<< >>")
	}
	objs[1] = "<< /Type /Pages /Kids [" + strings.Join(kids, " ") + "] /Count 100 >>"
	_, err := mustOpen(t, buildPDF("", objs...)).Watermark(context.Background(), textStamp(t, "x"), middle, 10<<20)
	if !errors.Is(err, ErrMarkedTooLarge) {
		t.Errorf("err = %v", err)
	}
}

// pictureOf reads back the picture of the first page's mark.
func pictureOf(t *testing.T, out []byte) (image.Image, Dict) {
	t.Helper()
	d := mustOpen(t, out)
	ref := d.dict(d.pages()[0].resources["XObject"])["TinyWmImage"].(Ref)
	data, _, err := d.Image(ref.Num)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img, d.dict(ref)
}

func TestImageStampKeepsItsColorsAndTransparency(t *testing.T) {
	rgba := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	rgba.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 255})
	rgba.SetNRGBA(1, 0, color.NRGBA{0, 128, 0, 64})
	rgba.SetNRGBA(2, 0, color.NRGBA{0, 0, 255, 0})
	paletted := image.NewPaletted(image.Rect(0, 0, 3, 1), color.Palette{color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 128, 0, 64}, color.NRGBA{0, 0, 255, 0}})
	paletted.Pix = []uint8{0, 1, 2}
	deep := image.NewNRGBA64(image.Rect(0, 0, 3, 1))
	for x := range 3 {
		c := rgba.NRGBAAt(x, 0)
		deep.SetNRGBA64(x, 0, color.NRGBA64{uint16(c.R) * 257, uint16(c.G) * 257, uint16(c.B) * 257, uint16(c.A) * 257})
	}
	for name, img := range map[string]image.Image{"rgba": rgba, "paletted": paletted, "16 bits": deep} {
		t.Run(name, func(t *testing.T) {
			s, err := ImageStamp(encodePNG(t, img))
			if err != nil {
				t.Fatal(err)
			}
			got, dict := pictureOf(t, watermarked(t, pagesPDF(2), s, middle))
			if dict["SMask"] == nil || dict["ColorSpace"] != Name("DeviceRGB") {
				t.Fatalf("dict = %v", dict)
			}
			for x := range 3 {
				if c := color.NRGBAModel.Convert(got.At(x, 0)); c != rgba.NRGBAAt(x, 0) && rgba.NRGBAAt(x, 0).A != 0 {
					t.Errorf("pixel %d = %v, want %v", x, c, rgba.NRGBAAt(x, 0))
				}
			}
			if _, _, _, a := got.At(2, 0).RGBA(); a != 0 {
				t.Errorf("the clear pixel has alpha %d", a)
			}
		})
	}
}

func TestImageStampOfAGrayOrOpaquePicture(t *testing.T) {
	gray := image.NewGray(image.Rect(0, 0, 2, 2))
	gray.Pix = []uint8{0, 85, 170, 255}
	s, err := ImageStamp(encodePNG(t, gray))
	if err != nil {
		t.Fatal(err)
	}
	out := watermarked(t, pagesPDF(3), s, middle)
	got, dict := pictureOf(t, out)
	if dict["SMask"] != nil || dict["ColorSpace"] != Name("DeviceGray") {
		t.Errorf("dict = %v", dict)
	}
	if c := color.GrayModel.Convert(got.At(1, 1)); c != (color.Gray{255}) {
		t.Errorf("pixel = %v", c)
	}
	if n := bytes.Count(out, []byte("/Subtype /Image")); n != 1 {
		t.Errorf("the picture is stored %d times", n)
	}
}

func TestStampPixelsReadsCMYK(t *testing.T) {
	img := image.NewCMYK(image.Rect(0, 0, 2, 1))
	img.SetCMYK(0, 0, color.CMYK{0, 255, 255, 0})
	img.SetCMYK(1, 0, color.CMYK{0, 0, 0, 255})
	s := stampPixels(img, 1)
	if s.gray || !bytes.Equal(s.color, []byte{255, 0, 0, 0, 0, 0}) || s.alpha != nil {
		t.Errorf("got %+v", s)
	}
}

// exif is the APP1 segment of a JPEG that says how to turn it.
func exif(order binary.ByteOrder, orientation int) []byte {
	mark := "II"
	if order == binary.BigEndian {
		mark = "MM"
	}
	tiff := append([]byte(mark), make([]byte, 24)...)
	order.PutUint16(tiff[2:], 42)
	order.PutUint32(tiff[4:], 8)
	order.PutUint16(tiff[8:], 1)       // one entry
	order.PutUint16(tiff[10:], 0x0112) // orientation
	order.PutUint16(tiff[12:], 3)      // a short
	order.PutUint32(tiff[14:], 1)
	order.PutUint16(tiff[18:], uint16(orientation))
	body := append([]byte("Exif\x00\x00"), tiff...)
	return append([]byte{0xff, 0xe1, byte((len(body) + 2) >> 8), byte(len(body) + 2)}, body...)
}

// cornerJPEG is 32x16, black but for its top left 8x8 corner.
func cornerJPEG(t *testing.T, app []byte) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 32, 16))
	for y := range 8 {
		for x := range 8 {
			img.SetGray(x, y, color.Gray{255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	return append(append([]byte{0xff, 0xd8}, app...), b.Bytes()[2:]...)
}

func TestImageStampTurnsAJPEGAsItsEXIFSays(t *testing.T) {
	// Where the white corner is once the picture is the right way up.
	tests := map[int]struct {
		w, h        int
		right, down bool
	}{
		1: {32, 16, false, false}, 2: {32, 16, true, false}, 3: {32, 16, true, true}, 4: {32, 16, false, true},
		5: {16, 32, false, false}, 6: {16, 32, true, false}, 7: {16, 32, true, true}, 8: {16, 32, false, true},
		0: {32, 16, false, false}, 9: {32, 16, false, false},
	}
	for orientation, want := range tests {
		order := binary.ByteOrder(binary.LittleEndian)
		if orientation%2 == 0 {
			order = binary.BigEndian
		}
		s, err := ImageStamp(cornerJPEG(t, exif(order, orientation)))
		if err != nil {
			t.Fatal(err)
		}
		p := s.picture
		x, y := 2, 2
		if want.right {
			x = p.w - 3
		}
		if want.down {
			y = p.h - 3
		}
		if p.w != want.w || p.h != want.h || !p.gray || p.color[y*p.w+x] < 200 {
			t.Errorf("orientation %d: %dx%d, corner %d,%d = %d", orientation, p.w, p.h, x, y, p.color[y*p.w+x])
		}
	}
}

func TestExifOrientationOfBrokenData(t *testing.T) {
	whole := cornerJPEG(t, exif(binary.BigEndian, 6))
	if got := exifOrientation(whole); got != 6 {
		t.Fatalf("orientation = %d", got)
	}
	for n := range 64 {
		exifOrientation(whole[:n]) // never past the end
	}
	// Offsets and counts that point far away.
	for i := 2; i < 40; i++ {
		broken := bytes.Clone(whole[:40])
		copy(broken[i:], []byte{0xff, 0xff, 0xff, 0xff})
		if got := exifOrientation(broken); got < 1 || got > 8 {
			t.Errorf("at %d: orientation %d", i, got)
		}
	}
}

// claiming is a PNG whose header says it has another size.
func claiming(data []byte, w, h uint32) []byte {
	out := bytes.Clone(data)
	binary.BigEndian.PutUint32(out[16:], w)
	binary.BigEndian.PutUint32(out[20:], h)
	binary.BigEndian.PutUint32(out[29:], crc32.ChecksumIEEE(out[12:29]))
	return out
}

func TestImageStampRefusals(t *testing.T) {
	small := encodePNG(t, image.NewGray(image.Rect(0, 0, 64, 64)))
	photo := cornerJPEG(t, nil)
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{"nothing", nil, ErrPictureKind},
		{"text", []byte("hello"), ErrPictureKind},
		{"a GIF", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), ErrPictureKind},
		{"SVG", []byte("<svg/>"), ErrPictureKind},
		{"too wide", encodePNG(t, image.NewGray(image.Rect(0, 0, MaxStampSide+1, 1))), ErrPictureSize},
		{"too tall", claiming(small, 1, MaxStampSide+1), ErrPictureSize},
		{"too many pixels", claiming(small, MaxStampSide, MaxStampSide), ErrPictureSize},
		{"a huge claim", claiming(small, 1<<30, 1<<30), ErrPictureSize},
		{"a cut PNG", small[:len(small)-20], ErrPictureBroken},
		{"a PNG header alone", small[:33], ErrPictureBroken},
		{"a PNG signature alone", small[:8], ErrPictureBroken},
		{"a cut JPEG", photo[:len(photo)/2], ErrPictureBroken},
		{"a JPEG signature alone", photo[:3], ErrPictureBroken},
		{"less than it claims", claiming(small, 128, 128), ErrPictureBroken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ImageStamp(tt.data); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestWatermarkBoundsTheContentOfOnePage(t *testing.T) {
	quarter := flateStream(bytes.Repeat([]byte{'\n'}, maxContent/4+1))
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Contents [4 0 R 4 0 R 4 0 R 4 0 R] >>",
		streamObj("/Filter /FlateDecode", string(quarter.Data)),
	)
	_, err := mustOpen(t, src).Watermark(context.Background(), textStamp(t, "x"), middle, 50<<20)
	if !errors.Is(err, ErrTooMuchToMark) {
		t.Errorf("err = %v", err)
	}
}

func TestWatermarkBoundsTheStreamsOfOnePage(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Contents ["+strings.Repeat("4 0 R ", maxPageStreams+1)+"] >>",
		streamObj("", "n"),
	)
	_, err := mustOpen(t, src).Watermark(context.Background(), textStamp(t, "x"), middle, 50<<20)
	if !errors.Is(err, ErrTooMuchToMark) {
		t.Errorf("err = %v", err)
	}
}

// misplaced moves where the table of a file from buildPDF says an object is.
func misplaced(t *testing.T, data []byte, num int) []byte {
	t.Helper()
	out := bytes.Clone(data)
	table := bytes.LastIndex(out, []byte("\nxref\n")) + len("\nxref\n")
	at := table + bytes.IndexByte(out[table:], '\n') + 1 + 20*num
	off, err := strconv.Atoi(string(out[at : at+10]))
	if err != nil {
		t.Fatal(err)
	}
	copy(out[at:], fmt.Sprintf("%010d", off+3))
	return out
}

// What the file says it has and can't be read would be missing from the new one.
func TestWatermarkRefusesWhatItWouldLose(t *testing.T) {
	doc := func(page string, rest ...string) []byte {
		return buildPDF("", append([]string{
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R " + page + " >>",
		}, rest...)...)
	}
	body := streamObj("", "0 0 1 1 re f")
	tests := map[string][]byte{
		"a content stream":        misplaced(t, doc("/Contents 4 0 R", body), 4),
		"one of the streams":      misplaced(t, doc("/Contents [4 0 R 5 0 R]", body, body), 5),
		"the list of streams":     misplaced(t, doc("/Contents 4 0 R", "[5 0 R]", body), 4),
		"the resources":           misplaced(t, doc("/Contents 4 0 R /Resources 5 0 R", body, "<< >>"), 5),
		"a font":                  misplaced(t, doc("/Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >>", body, "<< /Type /Font >>"), 5),
		"a picture":               misplaced(t, doc("/Contents 4 0 R /Resources << /XObject << /I 5 0 R >> >>", body, body), 5),
		"an annotation":           misplaced(t, doc("/Annots [4 0 R]", "<< /Subtype /Square >>"), 4),
		"how a stream is packed":  misplaced(t, doc("/Contents [4 0 R 4 0 R]", streamObj("/Filter 5 0 R", "x"), "/FlateDecode"), 5),
		"a stream without a body": doc("/Contents 4 0 R", "<< /Length 3 >>"),
		"a number for a stream":   doc("/Contents [4 0 R]", "7"),
		"a number in the list":    doc("/Contents [7]"),
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := mustOpen(t, src).Watermark(context.Background(), textStamp(t, "x"), middle, 50<<20)
			if !errors.Is(err, ErrUnmarkable) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestWatermarkSkipsContentThatIsNotThere(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Contents [99 0 R null 5 0 R 4 0 R] >>",
		streamObj("", "0 0 1 1 re f"),
		"null",
	)
	d := mustOpen(t, watermarked(t, src, textStamp(t, "x"), middle))
	_, form := wrapped(t, d, 0)
	if data, err := d.decode(form); err != nil || string(data) != "0 0 1 1 re f" {
		t.Errorf("the form holds %q, %v", data, err)
	}
}

// New objects must not become what a reference to nothing points at.
func TestWatermarkLeavesUndefinedReferencesUndefined(t *testing.T) {
	src := buildPDF("/Info 8 0 R",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Contents 4 0 R /Annots 5 0 R /Resources << /XObject << /Gone 6 0 R /Far 4000000 0 R >> /Font 7 0 R >> >>",
		streamObj("", "/Gone Do"),
	)
	out := watermarked(t, src, textStamp(t, "x"), middle)
	d := mustOpen(t, out)
	_, form := wrapped(t, d, 0)
	xobjects := d.dict(d.dict(form.Dict["Resources"])["XObject"])
	for name, o := range map[string]Object{
		"the annotations": d.pages()[0].dict["Annots"],
		"a form":          xobjects["Gone"],
		"a far number":    xobjects["Far"],
		"the fonts":       d.dict(form.Dict["Resources"])["Font"],
		"the information": d.trailer["Info"],
	} {
		if got := d.Resolve(o); got != nil {
			t.Errorf("%s: now %v", name, got)
		}
	}
	if len(out) > 4<<10 {
		t.Errorf("%d bytes", len(out))
	}
}

// scanned is a JPEG that holds its picture n times over.
func scanned(t *testing.T, n int) []byte {
	t.Helper()
	whole := cornerJPEG(t, nil)
	at := bytes.Index(whole, []byte{0xff, 0xda})
	out := bytes.Clone(whole[:at])
	out = append(out, bytes.Repeat(whole[at:len(whole)-2], n)...)
	return append(out, 0xff, 0xd9)
}

func TestImageStampBoundsTheScansOfAJPEG(t *testing.T) {
	if _, err := ImageStamp(scanned(t, maxJPEGScans)); err != nil {
		t.Errorf("%d scans: %v", maxJPEGScans, err)
	}
	if _, err := ImageStamp(scanned(t, maxJPEGScans+1)); !errors.Is(err, ErrPictureScans) {
		t.Errorf("%d scans: %v", maxJPEGScans+1, err)
	}
}

const bodyFont = "/Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >>"

func forms(out []byte) int { return bytes.Count(out, []byte("/Subtype /Form")) }

// Watermarking again adds a mark; it doesn't put what was there one level deeper.
func TestWatermarkCanBeRepeated(t *testing.T) {
	for name, content := range map[string]string{
		"a page with text":         "BT /F1 12 Tf 20 30 Td (body) Tj ET",
		"marked content left open": "/A BMC BT /F1 12 Tf 20 30 Td (body) Tj ET",
		"a blank page":             "",
	} {
		t.Run(name, func(t *testing.T) {
			out := onePage(bodyFont, content)
			var texts []string
			for i := range 12 {
				stamp := textStamp(t, fmt.Sprintf("Óscar (%d) \\", i))
				if i%3 == 2 {
					stamp = halfStamp(t)
				} else {
					texts = append(texts, fmt.Sprintf(">Óscar (%d) \\<", i))
				}
				out = watermarked(t, out, stamp, Placement{Size: 0.5, Opacity: 0.3, Rotation: float64(i*7) - 40})
			}
			d := mustOpen(t, out)
			pages, _ := d.Pages(func(int) string { return "picture" })
			if content != "" {
				texts = append(texts, ">body<")
				doc, _, err := d.Extract()
				if err != nil || !strings.Contains(fmt.Sprintf("%+v", doc), "body") {
					t.Errorf("Convert lost the text: %v", err)
				}
				if n := forms(out); n != 1 {
					t.Errorf("%d forms", n)
				}
			}
			for _, want := range texts {
				if !strings.Contains(pages[0].SVG, want) {
					t.Errorf("%s is gone", want)
				}
			}
			if n := strings.Count(pages[0].SVG, "<image "); n != 4 {
				t.Errorf("%d pictures", n)
			}
		})
	}
}

func TestWatermarkCanBeRepeatedAfterOrganizing(t *testing.T) {
	once := watermarked(t, pagesPDF(3), textStamp(t, "ONE"), middle)
	out := watermarked(t, organize(t, once, pick(2, 0)...), textStamp(t, "TWO"), middle)
	pages, _ := mustOpen(t, out).Pages(nil)
	for i, body := range []string{">Page 3<", ">Page 1<"} {
		for _, want := range []string{body, ">ONE<", ">TWO<"} {
			if !strings.Contains(pages[i].SVG, want) {
				t.Errorf("page %d lost %s", i+1, want)
			}
		}
	}
	if n := forms(out); n != 2 {
		t.Errorf("%d forms", n)
	}
}

// Only what is exactly as this tool writes it is taken as a page it marked.
func TestWatermarkWrapsWhatOnlyLooksMarked(t *testing.T) {
	const (
		do    = "q /TinyWmPage Do Q\n"
		mark  = "q /TinyWmGS gs 1 0 0 1 5 5 cm 0.5 g BT /TinyWmFont 12 Tf 0 Tc 0 Tw 100 Tz 0 Ts 0 Tr 0 0 Td (old) Tj ET Q\n"
		form  = "<< /Type /XObject /Subtype /Form /BBox [0 0 9 9] /Resources << >> /Length 1 >>\nstream\nn\nendstream"
		open  = "<< /Type /XObject /Subtype /Form /BBox [0 0 9 9] /Resources << >> /Length 6 >>\nstream\n/A BMC\nendstream"
		bare  = "<< /Type /XObject /Subtype /Form /BBox [0 0 9 9] /Length 1 >>\nstream\nn\nendstream"
		image = "<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8 /Length 1 >>\nstream\n0\nendstream"
	)
	picture := "q /TinyWmGS gs 1 0 0 1 5 5 cm /TinyWmImage Do Q\n"
	marked := func(content, page, picture string) []byte {
		return buildPDF("",
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /Contents 4 0 R /Resources << /ExtGState << /TinyWmGS << /ca 0 >> >> /XObject << /TinyWmPage 5 0 R /TinyWmImage 6 0 R >> >> >>",
			streamObj("", content),
			page,
			picture,
		)
	}
	tests := map[string]struct {
		content, page, picture string
		taken                  bool
	}{
		"as written":                   {do + mark + picture, form, image, true},
		"marks alone":                  {mark, form, image, true},
		"the open sequences closed":    {do + "EMC\n" + mark, open, image, true},
		"an operator between":          {do + "0 0 0 0 0 0 cm\n" + mark, form, image, false},
		"an operator after":            {do + mark + "/OC /hidden BDC\n", form, image, false},
		"a mark never restored":        {do + strings.TrimSuffix(mark, "Q\n"), form, image, false},
		"an operator inside a mark":    {do + strings.Replace(mark, "0.5 g", "0.5 g /OC /h BDC", 1), form, image, false},
		"a string that ends early":     {do + strings.Replace(mark, "(old)", "(o) Tj ET /A BMC (ld)", 1), form, image, false},
		"nothing but the old content":  {do, form, image, false},
		"sequences left open":          {do + mark, open, image, false},
		"sequences closed too often":   {do + "EMC\n" + mark, form, image, false},
		"an image as the old content":  {do + mark, image, image, false},
		"old content with no names":    {do + mark, bare, image, false},
		"a form as the picture":        {do + picture, form, open, false},
		"more marks than are followed": {do + strings.Repeat(mark, maxMarkedTail/len(mark)+1), form, image, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			out := watermarked(t, marked(tt.content, tt.page, tt.picture), textStamp(t, "NEW"), middle)
			d := mustOpen(t, out)
			own := pageContent(t, d, 0)
			if tt.taken {
				added, ok := strings.CutPrefix(own, tt.content)
				if !ok || !strings.Contains(added, "(NEW)") {
					t.Fatalf("page draws %q", own)
				}
				// The new mark has names of its own, so nothing old changes it.
				pages, _ := d.Pages(nil)
				if !regexp.MustCompile(`fill-opacity="0.3"[^>]*>NEW<`).MatchString(pages[0].SVG) {
					t.Errorf("the new mark: %s", pages[0].SVG)
				}
				return
			}
			_, whole := wrapped(t, d, 0)
			if data, err := d.decode(whole); err != nil || string(data) != tt.content {
				t.Errorf("the form holds %q, %v", data, err)
			}
		})
	}
}

// Ordinary files have leftovers that hold nothing a page needs: an entry at
// offset zero for an object never written, an empty object, a broken thumbnail.
func TestWatermarkAcceptsHarmlessLeftovers(t *testing.T) {
	doc := func(page string, rest ...string) []byte {
		return buildPDF("", append([]string{
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R " + page + " >>",
			streamObj("", "0 0 1 1 re f"),
		}, rest...)...)
	}
	neverWritten := func(data []byte, num int) []byte {
		out := bytes.Clone(data)
		table := bytes.LastIndex(out, []byte("\nxref\n")) + len("\nxref\n")
		copy(out[table+bytes.IndexByte(out[table:], '\n')+1+20*num:], "0000000000")
		return out
	}
	tests := map[string][]byte{
		"an annotation never written": neverWritten(doc("/Contents 4 0 R /Annots [5 0 R]", "<< >>"), 5),
		"an empty content stream":     doc("/Contents [5 0 R 4 0 R]", ""),
		"a broken thumbnail":          misplaced(t, doc("/Contents 4 0 R /Thumb 5 0 R", "<< >>"), 5),
		"broken private data":         misplaced(t, doc("/Contents 4 0 R /PieceInfo 5 0 R", "<< >>"), 5),
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			d := mustOpen(t, watermarked(t, src, textStamp(t, "x"), middle))
			_, form := wrapped(t, d, 0)
			if data, err := d.decode(form); err != nil || string(data) != "0 0 1 1 re f" {
				t.Errorf("the form holds %q, %v", data, err)
			}
		})
	}
}
