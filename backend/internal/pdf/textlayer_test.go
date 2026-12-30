package pdf

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// word is a word as Tesseract places one: where its baseline starts on a page
// whose y grows upward, its font size and how wide it is.
type word struct {
	x, y, size, width float64
	text              string
}

// recognized is a PDF as Tesseract writes one with textonly_pdf=1: a page of w
// by h points with each word drawn invisibly (3 Tr) in a font without glyphs,
// stretched to its width (Tz), with a ToUnicode that maps every code to itself.
func recognized(w, h float64, words ...word) []byte {
	content := fmt.Sprintf("q %g 0 0 %g 0 0 cm Q\n", w, h)
	if len(words) > 0 {
		content += "BT\n3 Tr"
		for _, wd := range words {
			hex, n := "", 0
			for _, r := range wd.text {
				hex += fmt.Sprintf("%04X", r)
				n++
			}
			content += fmt.Sprintf(" 1 0 0 1 %g %g Tm /f-0-0 %g Tf %g Tz [ <%s> ] TJ \n", wd.x, wd.y, wd.size, 100*wd.width/(wd.size*0.5*float64(n)), hex)
		}
		content += "ET\n"
	}
	cmap := "/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n/CMapType 2 def\n" +
		"1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n1 beginbfrange\n<0000> <FFFF> <0000>\nendbfrange\n" +
		"endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n"
	return buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %g %g] /Contents 4 0 R /Resources << /ProcSet [/PDF /Text] /Font << /f-0-0 5 0 R >> >> >>", w, h),
		streamObj("", content),
		"<< /Type /Font /Subtype /Type0 /BaseFont /GlyphLessFont /Encoding /Identity-H /DescendantFonts [6 0 R] /ToUnicode 7 0 R >>",
		"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /GlyphLessFont /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 8 0 R /DW 500 >>",
		streamObj("", cmap),
		"<< /Type /FontDescriptor /FontName /GlyphLessFont /Flags 5 /FontBBox [0 0 500 1000] /Ascent 1000 /Descent -1 /CapHeight 1000 /ItalicAngle 0 /StemV 80 >>",
	)
}

// pictureOnly is a one page PDF that only holds a picture, drawn over what the page
// shows. entries are its boxes and rotation.
func pictureOnly(entries, content string) []byte {
	return buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Contents 4 0 R /Resources << /XObject << /Im0 5 0 R >> >> "+entries+" >>",
		streamObj("", content),
		streamObj("/Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8", "abcdefghijkl"),
	)
}

const wholePage = "q 600 0 0 800 0 0 cm /Im0 Do Q"

func opened(t *testing.T, data []byte) *Doc {
	t.Helper()
	d, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func layered(t *testing.T, data []byte, layers map[int][]byte) []byte {
	t.Helper()
	docs := map[int]*Doc{}
	for i, l := range layers {
		docs[i] = opened(t, l)
	}
	out, err := opened(t, data).AddTextLayers(t.Context(), docs, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// drawnText is a <text> of a rendered page, placed as the browser would.
type drawnText struct {
	text, fillOpacity string
	editable          bool       // it has data-r
	overPicture       bool       // it comes after a picture, so a drag over it selects it
	start, end, up    [2]float64 // of the baseline, and one font size above its start, as shown (y down)
}

func drawnTexts(t *testing.T, p Page) []drawnText {
	t.Helper()
	numbers := func(s string) []float64 {
		var out []float64
		for _, f := range strings.Fields(strings.Trim(strings.TrimPrefix(s, "matrix("), ")")) {
			v, err := strconv.ParseFloat(f, 64)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		return out
	}
	var out []drawnText
	var page matrix
	pictures := 0
	dec := xml.NewDecoder(strings.NewReader(p.SVG))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		attr := map[string]string{}
		for _, a := range el.Attr {
			attr[a.Name.Local] = a.Value
		}
		switch el.Name.Local {
		case "g":
			if attr["transform"] != "" {
				page = matrix(numbers(attr["transform"]))
			}
		case "image":
			pictures++
		case "text":
			m := matrix(numbers(attr["transform"])).mul(page)
			xs := numbers(attr["x"])
			var content string
			if err := dec.DecodeElement(&content, &el); err != nil {
				t.Fatal(err)
			}
			d := drawnText{text: content, fillOpacity: attr["fill-opacity"], editable: attr["data-r"] != "", overPicture: pictures > 0}
			d.start[0], d.start[1] = m.apply(0, 0)
			d.end[0], d.end[1] = m.apply(xs[len(xs)-1]+textScale/2, 0)
			d.up[0], d.up[1] = m.apply(0, -textScale)
			out = append(out, d)
		}
	}
}

func samePoint(got, want [2]float64) bool {
	return math.Abs(got[0]-want[0]) < 0.1 && math.Abs(got[1]-want[1]) < 0.1
}

func TestTheTextOfAScanCanBeSelectedWhereThePictureShowsIt(t *testing.T) {
	const crop = "/MediaBox [0 0 600 800] /CropBox [50 100 550 700]"
	tests := []struct {
		name, entries string
		w, h          float64 // of the page as a picture of it shows it
		off           float64 // where that starts in the view of the app, both ways
	}{
		{"upright", "/MediaBox [0 0 600 800]", 600, 800, 0},
		{"cropped", crop, 500, 600, 0},
		{"turned a quarter", crop + " /Rotate 90", 600, 500, 0},
		{"upside down", crop + " /Rotate 180", 500, 600, 0},
		{"turned the other way", crop + " /Rotate -90", 600, 500, 0},
		{"crop box past the media box", "/MediaBox [0 0 600 800] /CropBox [-100 -100 900 900]", 600, 800, 100},
		{"media box off the origin", "/MediaBox [100 200 700 1000]", 600, 800, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Tesseract's page is the size of the picture it was given, which need
			// not be that of the page: only where things are in it counts.
			w, h := 2*tt.w, 2*tt.h
			layer := recognized(w, h, word{0.1 * w, 0.75 * h, 0.04 * h, 0.2 * w, "Hello "}, word{0.5 * w, 0.1 * h, 0.02 * h, 0.1 * w, "niño"})
			data := pictureOnly(tt.entries, wholePage)
			out := layered(t, data, map[int][]byte{0: layer})

			pages, edits := opened(t, out).Pages(func(int) string { return "p.png" })
			if len(pages) != 1 || len(edits) != 0 {
				t.Fatalf("%d pages, %d edits", len(pages), len(edits))
			}
			got := drawnTexts(t, pages[0])
			if len(got) != 2 || got[0].text != "Hello " || got[1].text != "niño" {
				t.Fatalf("texts = %+v\n%s", got, pages[0].SVG)
			}
			// The app draws a crop box that reaches past the media box as it is, so
			// there the picture and its text start further in.
			at := func(x, y float64) [2]float64 { return [2]float64{tt.off + x*tt.w, tt.off + y*tt.h} }
			for _, d := range got {
				if d.fillOpacity != "0" || d.editable || !d.overPicture {
					t.Errorf("%q: opacity %q, editable %t, over the picture %t", d.text, d.fillOpacity, d.editable, d.overPicture)
				}
			}
			if want := at(0.1, 0.25); !samePoint(got[0].start, want) {
				t.Errorf("starts at %v, want %v", got[0].start, want)
			}
			if want := at(0.3, 0.25); !samePoint(got[0].end, want) {
				t.Errorf("ends at %v, want %v", got[0].end, want)
			}
			if want := at(0.1, 0.21); !samePoint(got[0].up, want) {
				t.Errorf("reaches %v, want %v", got[0].up, want)
			}
			if want := at(0.5, 0.9); !samePoint(got[1].start, want) {
				t.Errorf("starts at %v, want %v", got[1].start, want)
			}
			doc, _ := extract(t, out)
			var all string
			for _, b := range doc.Blocks {
				all += plain(b) + "\n"
			}
			if !strings.Contains(all, "Hello") || !strings.Contains(all, "niño") {
				t.Errorf("extracted %q", all)
			}
		})
	}
}

func TestATextLayerIsNotMovedByWhatThePageLeftOpen(t *testing.T) {
	data := pictureOnly("/MediaBox [0 0 600 800]", "2 0 0 2 30 40 cm q 300 0 0 400 0 0 cm /Im0 Do Q /Tag BMC q 5 0 0 5 0 0 cm BT 9 Tc 500 Tz")
	out := layered(t, data, map[int][]byte{0: recognized(600, 800, word{60, 600, 30, 120, "Hello"})})
	pages, _ := opened(t, out).Pages(func(int) string { return "p.png" })
	got := drawnTexts(t, pages[0])
	if len(got) != 1 || !samePoint(got[0].start, [2]float64{60, 200}) || !samePoint(got[0].end, [2]float64{180, 200}) {
		t.Errorf("texts = %+v", got)
	}
}

func TestAddingTextLayersLeavesTheRestAsItWas(t *testing.T) {
	mixed, err := opened(t, Sample(false)).Merge(opened(t, pictureOnly("/MediaBox [0 0 600 800]", wholePage)), "form", "scan")
	if err != nil {
		t.Fatal(err)
	}
	before := bytes.Clone(mixed)
	out := layered(t, mixed, map[int][]byte{1: recognized(600, 800, word{60, 600, 30, 120, "Hello"})})
	if !bytes.Equal(mixed, before) {
		t.Error("the original changed")
	}
	if Updates(out) != 1 {
		t.Errorf("%d sections, want a new file without the history of the old one", Updates(out))
	}
	was, is := opened(t, mixed), opened(t, out)
	pagesWas, _ := was.Pages(func(int) string { return "p.png" })
	pagesIs, _ := is.Pages(func(int) string { return "p.png" })
	if len(pagesIs) != 2 || pagesIs[0].SVG != pagesWas[0].SVG {
		t.Errorf("the page with text of its own changed")
	}
	if got := drawnTexts(t, pagesIs[0]); len(got) == 0 || !got[0].editable {
		t.Errorf("its text can no longer be edited: %+v", got)
	}
	if fmt.Sprint(is.Fields()) != fmt.Sprint(was.Fields()) || fmt.Sprint(is.Parts()) != fmt.Sprint(was.Parts()) {
		t.Errorf("fields or parts changed")
	}
}

func TestPagesThatDrawTheSameGetTheirOwnText(t *testing.T) {
	data := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /MediaBox [0 0 600 800] /Resources << /XObject << /Im0 6 0 R >> >> >>",
		"<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>",
		streamObj("", wholePage),
		streamObj("/Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8", "abcdefghijkl"),
	)
	out := layered(t, data, map[int][]byte{0: recognized(600, 800, word{60, 600, 30, 120, "first"}), 1: recognized(600, 800, word{60, 600, 30, 120, "second"})})
	pages, _ := opened(t, out).Pages(func(int) string { return "p.png" })
	for i, want := range []string{"first", "second"} {
		if got := drawnTexts(t, pages[i]); len(got) != 1 || got[0].text != want || !got[0].overPicture {
			t.Errorf("page %d: %+v", i, got)
		}
	}
}

func TestPagesWithoutText(t *testing.T) {
	annotated := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 800] /Annots [4 0 R] >>",
		"<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 5 0 R >> >>",
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << /Font << /F 6 0 R >> >>", "BT /F 12 Tf (Stamped) Tj ET"),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	)
	inAForm := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Contents 4 0 R /Resources << /XObject << /Fm 5 0 R >> >> >>",
		streamObj("", "/Fm Do"),
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << /Font << /F 6 0 R >> >>", "BT /F 12 Tf (Inside) Tj ET"),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	)
	tests := []struct {
		name string
		data []byte
		want []int
	}{
		{"a scan", pictureOnly("/MediaBox [0 0 600 800]", wholePage), []int{0}},
		{"text", Sample(false), nil},
		{"text in a form", inAForm, nil},
		{"invisible text", recognized(600, 800, word{60, 600, 30, 120, "Hello"}), nil},
		{"spaces only", flowPDF("BT /F1 12 Tf (   ) Tj ET"), []int{0}},
		{"text only in an annotation", annotated, []int{0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, _ := opened(t, tt.data).PagesWithoutText(); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// The watermark of this app is text, and not that of the page under it.
func TestAWatermarkedScanIsStillWithoutText(t *testing.T) {
	scan := pictureOnly("/MediaBox [0 0 600 800]", wholePage)
	once := watermarked(t, scan, textStamp(t, "Draft"), Placement{Size: 0.5, Opacity: 0.3})
	twice := watermarked(t, once, textStamp(t, "Copy"), Placement{Size: 0.5, Opacity: 0.3})
	for name, data := range map[string][]byte{"once": once, "twice": twice} {
		if got, _ := opened(t, data).PagesWithoutText(); !slices.Equal(got, []int{0}) {
			t.Errorf("%s: got %v, want the page", name, got)
		}
	}
}

func TestShownSize(t *testing.T) {
	d := opened(t, pictureOnly("/MediaBox [0 0 600 800] /CropBox [50 100 550 900] /Rotate 90", wholePage))
	if w, h := d.ShownSize(0); w != 700 || h != 500 {
		t.Errorf("shown = %g x %g", w, h)
	}
	if w, h := d.ShownSize(1); w != 0 || h != 0 {
		t.Errorf("a page that isn't there = %g x %g", w, h)
	}
}

func TestAddTextLayersStaysWithinItsLimits(t *testing.T) {
	d := opened(t, pictureOnly("/MediaBox [0 0 600 800]", wholePage))
	layers := map[int]*Doc{0: opened(t, recognized(600, 800, word{60, 600, 30, 120, "Hello"}))}
	if _, err := d.AddTextLayers(t.Context(), layers, 200); !errors.Is(err, ErrMarkedTooLarge) {
		t.Errorf("err = %v, want too large", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.AddTextLayers(ctx, layers, 1<<20); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want canceled", err)
	}
}
