package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"
)

// mark is a picture twice as wide as tall: half clear, one see-through pixel.
func mark() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 20 {
			img.SetNRGBA(x, y, color.NRGBA{10, 20, 200, 255})
		}
	}
	img.SetNRGBA(30, 5, color.NRGBA{200, 100, 50, 128})
	return img
}

// corners is where the top left, top right and bottom left of the one picture
// drawn on the first page end up, on the page as it is shown.
func corners(t *testing.T, data []byte) [3][2]float64 {
	t.Helper()
	doc := mustOpen(t, data)
	pg := doc.pages()[0]
	r, _ := doc.renderPage(pg, 0, func(int) string { return "x" })
	if len(r.placed) != 1 {
		t.Fatalf("%d pictures drawn", len(r.placed))
	}
	base, _, _ := pg.view()
	m := r.placed[0].ctm.mul(base)
	var out [3][2]float64
	for i, c := range [][2]float64{{0, 1}, {1, 1}, {0, 0}} {
		out[i][0], out[i][1] = m.apply(c[0], c[1])
	}
	return out
}

// sheet is a one page PDF with that page dictionary, then the other objects.
func sheet(page string, more ...string) []byte {
	return numbered(append([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R " + page + " >>",
	}, more...)...)
}

func checkPlaced(t *testing.T, data []byte, w, h float64) {
	t.Helper()
	// x 0.1, y 0.2 and a quarter of the width, half as tall
	left, top, width := 0.1*w, 0.2*h, 0.25*w
	want := [3][2]float64{{left, top}, {left + width, top}, {left, top + width/2}}
	got := corners(t, data)
	for i := range want {
		if math.Abs(got[i][0]-want[i][0]) > 0.05 || math.Abs(got[i][1]-want[i][1]) > 0.05 {
			t.Fatalf("corners = %v, want %v", got, want)
		}
	}
}

func stamp(t *testing.T, src []byte) []byte {
	t.Helper()
	out, err := mustOpen(t, src).Stamp(0, mark(), 0.1, 0.2, 0.25)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, src) {
		t.Fatal("the stamp must be appended to the original bytes")
	}
	return out
}

func TestStampIsUprightWhereItWasPutOnEveryPage(t *testing.T) {
	for _, rotate := range []int{0, 90, 180, 270} {
		for _, box := range []string{"/MediaBox [0 0 600 800]", "/MediaBox [0 0 900 900] /CropBox [50 70 650 870]"} {
			t.Run(fmt.Sprintf("%d %s", rotate, box), func(t *testing.T) {
				w, h := 600.0, 800.0
				if rotate%180 != 0 {
					w, h = h, w
				}
				checkPlaced(t, stamp(t, sheet(fmt.Sprintf("%s /Rotate %d", box, rotate))), w, h)
			})
		}
	}
}

func TestStampDoesNotDependOnWhatThePageLeftBehind(t *testing.T) {
	for name, content := range map[string]string{
		"open groups":        "q 2 0 0 2 10 10 cm q",
		"a matrix left set":  "0.5 0 0 0.5 30 30 cm",
		"more Q than q":      "Q Q 0.5 0 0 0.5 0 0 cm",
		"an open text block": "BT 0.5 0 0 0.5 0 0 cm",
	} {
		t.Run(name, func(t *testing.T) {
			obj := fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
			checkPlaced(t, stamp(t, sheet("/MediaBox [0 0 600 800] /Contents 4 0 R", obj)), 600, 800)
		})
	}
}

func TestStampKeepsThePage(t *testing.T) {
	const text = "BT /Helv 22 Tf 72 730 Td (Still here) Tj ET"
	font := "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
	stream := fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text)
	res := "/MediaBox [0 0 600 800] /Resources << /Font << /Helv 5 0 R >> >>"
	for name, src := range map[string][]byte{
		"one stream":        sheet(res+" /Contents 4 0 R", stream, font),
		"an array":          sheet(res+" /Contents [4 0 R]", stream, font),
		"an indirect array": sheet(res+" /Contents 6 0 R", stream, font, "[4 0 R]"),
		"sample":            Sample(true),
	} {
		t.Run(name, func(t *testing.T) {
			out := stamp(t, src)
			pages, _ := mustOpen(t, out).Pages(func(int) string { return "x" })
			svg := pages[0].SVG
			want := "Still here"
			if name == "sample" {
				want = "Tiny PDF sample form"
			}
			if !strings.Contains(svg, ">"+want+"<") || !strings.Contains(svg, "<image ") {
				t.Fatalf("svg = %s", svg)
			}
			// The text can still be edited through the numbers the page now has.
			var run int
			for _, m := range textRe.FindAllStringSubmatch(svg, -1) {
				if m[2] == want {
					fmt.Sscan(m[1], &run)
				}
			}
			edited, _, err := mustOpen(t, out).EditText(TextRequest{Start: &TextPos{Run: run}, End: &TextPos{Run: run, Offset: 4}, Selected: want[:4]})
			if err != nil {
				t.Fatal(err)
			}
			if after, _ := mustOpen(t, edited).Pages(func(int) string { return "x" }); !strings.Contains(after[0].SVG, "<image ") {
				t.Error("the stamp is gone after an edit")
			}
		})
	}
}

func TestStampOnAPageWithNothingOrWithContentItCannotRead(t *testing.T) {
	for name, src := range map[string][]byte{
		"no contents":    sheet("/MediaBox [0 0 600 800]"),
		"empty contents": sheet("/MediaBox [0 0 600 800] /Contents []"),
	} {
		t.Run(name, func(t *testing.T) { checkPlaced(t, stamp(t, src), 600, 800) })
	}
	odd := sheet("/MediaBox [0 0 600 800] /Contents 4 0 R", "<< /Length 3 /Filter /LZWDecode >>\nstream\nabc\nendstream")
	doc := mustOpen(t, stamp(t, odd))
	contents := doc.array(doc.pages()[0].dict["Contents"])
	if len(contents) != 3 || contents[1] != (Ref{4, 0}) {
		t.Errorf("contents = %v", contents)
	}
}

func TestStampAgainAndOnInheritedResources(t *testing.T) {
	src := numbered(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 /MediaBox [0 0 600 800] /Resources << /XObject << /TinySign1 4 0 R >> >> >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"<< /Type /XObject /Subtype /Form /BBox [0 0 1 1] /Length 0 >>\nstream\n\nendstream",
	)
	out := stamp(t, stamp(t, src))
	doc := mustOpen(t, out)
	xobjects := doc.dict(doc.pages()[0].resources["XObject"])
	for _, name := range []Name{"TinySign1", "TinySign2", "TinySign3"} {
		if xobjects[name] == nil {
			t.Errorf("no %s in %v", name, xobjects)
		}
	}
}

func TestStampKeepsColorsAndTransparency(t *testing.T) {
	// Premultiplied pixels, as a PNG with 16 bits decodes into, too.
	premultiplied := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			premultiplied.Set(x, y, mark().At(x, y))
		}
	}
	for name, img := range map[string]image.Image{"straight": mark(), "premultiplied": premultiplied} {
		out, err := mustOpen(t, sheet("/MediaBox [0 0 600 800]")).Stamp(0, img, 0, 0, 0.5)
		if err != nil {
			t.Fatal(err)
		}
		doc := mustOpen(t, out)
		r, _ := doc.renderPage(doc.pages()[0], 0, func(int) string { return "x" })
		data, mime, err := doc.Image(r.placed[0].num)
		if err != nil || mime != "image/png" {
			t.Fatal(mime, err)
		}
		back, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []image.Point{{0, 0}, {30, 5}, {39, 19}} {
			got := color.NRGBAModel.Convert(back.At(p.X, p.Y)).(color.NRGBA)
			want := mark().NRGBAAt(p.X, p.Y)
			near := func(a, b uint8) bool { return math.Abs(float64(a)-float64(b)) <= 2 }
			if got.A != want.A || want.A > 0 && !(near(got.R, want.R) && near(got.G, want.G) && near(got.B, want.B)) {
				t.Errorf("%s %v = %v, want %v", name, p, got, want)
			}
		}
	}
}

func TestStampStaysOnThePage(t *testing.T) {
	doc := mustOpen(t, sheet("/MediaBox [0 0 600 800]"))
	nan := math.NaN()
	for name, p := range map[string][3]float64{
		"left of it": {-0.01, 0, 0.5}, "above": {0, -0.01, 0.5}, "right": {0.6, 0, 0.5}, "below": {0, 0.9, 0.5},
		"no width": {0, 0, 0}, "negative width": {0.5, 0.5, -0.2}, "not a number": {nan, 0, 0.5},
		"width not a number": {0, 0, nan}, "infinite": {0, 0, math.Inf(1)},
	} {
		if _, err := doc.Stamp(0, mark(), p[0], p[1], p[2]); !errors.Is(err, ErrOffPage) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, page := range []int{-1, 1} {
		if _, err := doc.Stamp(page, mark(), 0, 0, 0.5); !errors.Is(err, ErrNoPage) {
			t.Errorf("page %d: %v", page, err)
		}
	}
	// The whole width, edge to edge, is on it.
	if _, err := doc.Stamp(0, mark(), 0, 0, 1); err != nil {
		t.Error(err)
	}
}
