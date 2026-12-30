package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"tinypdf/internal/native"
	"tinypdf/internal/native/nativetest"
	"tinypdf/internal/pdf"
)

// solidPNG is a picture of one color.
func solidPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:], []byte{c.R, c.G, c.B, c.A})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// marks are the see-through gray texts drawn on each page of a PDF.
func marks(t *testing.T, data []byte) []string {
	t.Helper()
	d, err := pdf.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	pages, _ := d.Pages(nil)
	var out []string
	for _, p := range pages {
		for _, m := range regexp.MustCompile(`<text [^>]*fill="#808080"[^>]*>([^<]*)</text>`).FindAllStringSubmatch(p.SVG, -1) {
			out = append(out, m[1])
		}
	}
	return out
}

func TestWatermarkMakesANewPDF(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "ana-watermark")
	var src File
	json.Unmarshal(c.call("POST", "/api/pdfs?name=report.pdf", pagesFixture(3), http.StatusCreated), &src)
	before := c.call("GET", "/api/pdfs/"+src.ID, nil, http.StatusOK)

	out := c.tool(src.ID, "watermark", map[string]any{"text": "  Confidencial — Óscar ñ  "}, http.StatusCreated)
	if len(out.Files) != 1 || out.Files[0].Name != "report-watermarked.pdf" {
		t.Fatalf("files = %+v", out.Files)
	}
	made := c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK)
	if got := strings.Join(marks(t, made), "|"); got != strings.Repeat("Confidencial — Óscar ñ|", 2)+"Confidencial — Óscar ñ" {
		t.Errorf("marks = %q", got)
	}
	// What is left out is the middle of the page, see-through.
	d, _ := pdf.Open(made)
	pages, _ := d.Pages(nil)
	if !strings.Contains(pages[0].SVG, `fill-opacity="0.3"`) {
		t.Errorf("opacity: %s", pages[0].SVG)
	}
	if pdf.Updates(made) != 1 {
		t.Errorf("the result keeps %d revisions", pdf.Updates(made))
	}
	if got := kinds(c.history(out.Files[0].ID)); got != "upload" {
		t.Errorf("history = %s", got)
	}
	if after := c.call("GET", "/api/pdfs/"+src.ID, nil, http.StatusOK); !bytes.Equal(before, after) || kinds(c.history(src.ID)) != "upload" {
		t.Error("the original changed")
	}

	// A picture, placed and turned as asked.
	out = c.tool(src.ID, "watermark", map[string]any{
		"image": solidPNG(t, 40, 20, color.NRGBA{255, 0, 0, 128}), "position": "bottom-right", "size": 25, "opacity": 100, "rotation": 0,
	}, http.StatusCreated)
	made = c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK)
	if n := bytes.Count(made, []byte("/SMask")); n < 1 || bytes.Count(made, []byte("/Subtype /Image")) != 2 {
		t.Errorf("the picture and its transparency: %d masks", n)
	}
}

// manyScans is a JPEG that holds its picture a thousand times over.
func manyScans(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	whole := b.Bytes()
	at, end := bytes.Index(whole, []byte{0xff, 0xda}), len(whole)-2
	return slices.Concat(whole[:at], bytes.Repeat(whole[at:end], 1000), whole[end:])
}

func TestWatermarkSaysWhatItCannotDo(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "ben-watermark")
	id := uploaded(t, c)
	picture := solidPNG(t, 4, 4, color.NRGBA{A: 255})
	text := func(key string, value any) map[string]any { return map[string]any{"text": "Draft", key: value} }
	image := func(data []byte) map[string]any { return map[string]any{"image": data} }
	const unprocessable = http.StatusUnprocessableEntity
	tests := []struct {
		name   string
		body   any
		status int
		msg    string
	}{
		{"nothing said", nil, unprocessable, "Write a text or choose a picture."},
		{"only spaces", map[string]any{"text": " \u00a0 "}, unprocessable, "Write a text or choose a picture."},
		{"both", text("image", picture), unprocessable, "a text or a picture, not both"},
		{"too long", map[string]any{"text": strings.Repeat("ñ", maxWatermarkText+1)}, unprocessable, "up to 100 characters"},
		{"two lines", map[string]any{"text": "a\nb"}, unprocessable, "one line"},
		{"a tab", map[string]any{"text": "a\tb"}, unprocessable, "one line"},
		{"Greek", map[string]any{"text": "Draft Ω"}, unprocessable, "can’t write “Ω”"},
		{"Polish", map[string]any{"text": "Łódź"}, unprocessable, "can’t write “Ł”"},
		{"no such place", text("position", "middle"), unprocessable, "nine places"},
		{"too small", text("size", 4), unprocessable, "between 5% and 100%"},
		{"too big", text("size", 101), unprocessable, "between 5% and 100%"},
		{"invisible", text("opacity", 0), unprocessable, "between 5% and 100%"},
		{"past solid", text("opacity", 101), unprocessable, "between 5% and 100%"},
		{"past half a turn", text("rotation", 181), unprocessable, "between -180° and 180°"},
		{"not a picture", image([]byte("GIF89a")), unprocessable, "PNG or JPEG"},
		{"a heavy picture", image(append(bytes.Clone(picture), make([]byte, maxWatermarkImage)...)), unprocessable, "up to 2 MB"},
		{"a wide picture", image(solidPNG(t, pdf.MaxStampSide+1, 1, color.NRGBA{A: 255})), unprocessable, "4096 pixels"},
		{"a picture of endless scans", image(manyScans(t)), unprocessable, "too many passes"},
		{"a damaged picture", image(picture[:len(picture)-20]), unprocessable, "damaged"},
		{"an unknown option", text("tile", true), http.StatusBadRequest, "invalid options"},
		{"a size that is no number", text("size", "big"), http.StatusBadRequest, "invalid options"},
		{"a picture that is no base64", map[string]any{"image": "!!"}, http.StatusBadRequest, "invalid options"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := client{t, c.url}
			body := client.call("POST", "/api/pdfs/"+id+"/tools/watermark", tt.body, tt.status)
			if !strings.Contains(string(body), tt.msg) {
				t.Errorf("answer = %s, want %q", body, tt.msg)
			}
		})
	}
	var list []File
	json.Unmarshal(c.call("GET", "/api/pdfs", nil, http.StatusOK), &list)
	if len(list) != 1 {
		t.Errorf("files = %+v", list)
	}
}

func TestWatermarkLimits(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "eve-watermark")
	draft := map[string]any{"text": strings.Repeat("W", maxWatermarkText)}
	long := uploadPDF(t, c, pagesFixture(maxWatermarkPages))
	out := c.tool(long, "watermark", draft, http.StatusCreated)
	if got := marks(t, c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK)); len(got) != maxWatermarkPages {
		t.Errorf("%d pages marked", len(got))
	}
	over := uploadPDF(t, c, pagesFixture(maxWatermarkPages+1))
	if body := c.call("POST", "/api/pdfs/"+over+"/tools/watermark", draft, http.StatusUnprocessableEntity); !strings.Contains(string(body), "501 pages") {
		t.Errorf("answer = %s", body)
	}
	old := maxPDFSize
	maxPDFSize = 2000
	defer func() { maxPDFSize = old }()
	c.tool(long, "watermark", draft, http.StatusRequestEntityTooLarge)
}

func TestGuestsCanWatermark(t *testing.T) {
	srv := httptest.NewServer(New(testStore(t), "", signIn(t)))
	defer srv.Close()
	const id = "1-a.pdf"
	const path = "/api/pdfs/" + id + "/tools/watermark"
	files := map[string][]byte{id: pagesFixture(2)}

	body, _ := json.Marshal(map[string]any{"image": solidPNG(t, 30, 10, color.NRGBA{128, 128, 128, 90})})
	out := asGuest(t, srv.URL, "POST", path, body, files, http.StatusOK)
	made := out.files[only(t, out.files, "-a-watermarked.pdf")]
	if bytes.Count(made, []byte("/Subtype /Image")) != 2 {
		t.Error("no picture in the result")
	}
	if _, changed := out.files[id]; changed || len(out.deleted) > 0 {
		t.Error("the original changed")
	}

	var health struct {
		Tools map[string]struct{ Guests, Available bool }
	}
	c := client{t, srv.URL}
	json.Unmarshal(c.call("GET", "/api/health", nil, http.StatusOK), &health)
	if got := health.Tools["watermark"]; !got.Guests || !got.Available {
		t.Errorf("health = %+v", got)
	}
}

// pdfToText reads the text of a PDF as Poppler does.
type pdfToText struct{}

func (pdfToText) Name() string { return "pdftotext" }
func (pdfToText) Paths() []string {
	return []string{"/usr/bin/pdftotext", "/usr/local/bin/pdftotext", "/opt/homebrew/bin/pdftotext"}
}
func (pdfToText) Setup(string) native.Setup { return native.Setup{} }

// hostile is a page of 300 by 400, turned, that leaves everything it can open or
// changed: hidden marked content, the graphics state, a text object, a string.
func hostile() []byte {
	content := "1 1 1 rg 0 0 300 400 re f Q Q /OC /off BDC q 0 0 0 0 0 0 cm 0 0 1 1 re W n BT 3 Tr (never closed"
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R /OCProperties << /OCGs [5 0 R] /D << /OFF [5 0 R] >> >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Rotate 90 /Contents 4 0 R /Resources << /Properties << /off 5 0 R >> >> >>",
		"<< /Length " + strconv.Itoa(len(content)) + " >>\nstream\n" + content + "\nendstream",
		"<< /Type /OCG /Name (off) >>",
	}
	return unindexed(objs...)
}

// With the real Poppler and qpdf: run where they are installed, as in CI.
func TestWatermarkAsOtherProgramsSeeIt(t *testing.T) {
	mark := func(t *testing.T, data []byte, options map[string]any) []byte {
		c := as(t, New(testStore(t), "", signIn(t)), "ivy-watermark")
		out := c.tool(uploadPDF(t, c, data), "watermark", options, http.StatusCreated)
		return c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK)
	}
	run := func(t *testing.T, sandbox *native.Sandbox, tool native.Tool, data []byte, args ...string) native.Result {
		t.Helper()
		res, err := sandbox.Run(t.Context(), tool, native.Job{Args: args, Files: map[string][]byte{"a.pdf": data}})
		if err != nil {
			t.Fatalf("%s: %v\n%s", tool.Name(), err, res.Stderr)
		}
		return res
	}

	t.Run("the text is read", func(t *testing.T) {
		sandbox := nativetest.Sandbox(t, pdfToText{})
		made := mark(t, pagesFixture(2), map[string]any{"text": "Confidencial Óscar ñ €", "rotation": 0})
		got := run(t, sandbox, pdfToText{}, made, "-enc", "UTF-8", "in/a.pdf", "out/a.txt").Files["a.txt"]
		if n := bytes.Count(got, []byte("Confidencial Óscar ñ €")); n != 2 {
			t.Errorf("found %d times in %q", n, got)
		}
	})

	// Black, 200 by 100, at the top left of a page shown 400 by 300.
	t.Run("the mark is drawn where it was put, whatever the page does", func(t *testing.T) {
		sandbox := nativetest.Sandbox(t, native.PDFToPPM{})
		made := mark(t, hostile(), map[string]any{
			"image": solidPNG(t, 200, 100, color.NRGBA{A: 255}), "position": "top-left", "size": 50, "opacity": 100, "rotation": 0,
		})
		res := run(t, sandbox, native.PDFToPPM{}, made, "-png", "-r", "72", "-singlefile", "in/a.pdf", "out/page")
		img, err := png.Decode(bytes.NewReader(res.Files["page.png"]))
		if err != nil {
			t.Fatal(err)
		}
		if size := img.Bounds().Size(); size != (image.Point{400, 300}) {
			t.Fatalf("the page is shown %v", size)
		}
		for at, dark := range map[image.Point]bool{
			{16, 16}: true, {208, 16}: true, {16, 108}: true, {208, 108}: true,
			{6, 16}: false, {218, 16}: false, {16, 6}: false, {16, 118}: false, {300, 200}: false,
		} {
			if r, _, _, _ := img.At(at.X, at.Y).RGBA(); (r < 0x2000) != dark {
				t.Errorf("at %v: %#x, want dark %t", at, r, dark)
			}
		}
	})

	t.Run("the file is sound", func(t *testing.T) {
		sandbox := nativetest.Sandbox(t, native.QPDF{})
		made := mark(t, pdf.Sample(true), map[string]any{"image": solidPNG(t, 8, 8, color.NRGBA{A: 100})})
		run(t, sandbox, native.QPDF{}, made, "--check", "in/a.pdf")
	})
}
