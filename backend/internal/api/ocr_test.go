package api

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// fakeOCR answers the runs of pdftoppm with a picture, and those of Tesseract
// with layer, and keeps the jobs it was given.
type fakeOCR struct {
	layer     []byte
	err       error // from Tesseract
	drawErr   error // from pdftoppm
	noPicture bool  // pdftoppm ends well and writes nothing
	jobs      []native.Job
	tools     []string
}

func (f *fakeOCR) Available(native.Tool) error { return nil }

func (f *fakeOCR) Run(_ context.Context, tool native.Tool, job native.Job) (native.Result, error) {
	f.jobs, f.tools = append(f.jobs, job), append(f.tools, tool.Name())
	switch tool.(type) {
	case native.PDFToPPM:
		if f.drawErr != nil || f.noPicture {
			return native.Result{}, f.drawErr
		}
		return native.Result{Files: map[string][]byte{"page.png": []byte("a picture")}}, nil
	case native.Tesseract:
		if f.err != nil {
			return native.Result{}, f.err
		}
		return native.Result{Files: map[string][]byte{"page.pdf": f.layer}}, nil
	}
	return native.Result{}, native.ErrNotAvailable
}

// textLayer is a page of text, as Tesseract would give one.
func textLayer(content string) []byte {
	return classic(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	)
}

var recognizedHello = textLayer("BT 3 Tr /F 24 Tf 72 692 Td (Hello scan) Tj ET")

// packedPage is a page whose content is packed in a way that isn't read.
var packedPage = classic(
	"<< /Type /Catalog /Pages 2 0 R >>",
	"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
	"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R >>",
	"<< /Filter /LZWDecode /Length 2 >>\nstream\nxx\nendstream",
)

// scanPDF is a PDF of n pages that only hold a picture.
func scanPDF(n int, box string) []byte {
	content := "q 612 0 0 792 0 0 cm /Im0 Do Q"
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length 12 >>\nstream\nabcdefghijkl\nendstream",
	}
	var kids []string
	for range n {
		objs = append(objs, "<< /Type /Page /Parent 2 0 R /MediaBox "+box+" /Contents 3 0 R /Resources << /XObject << /Im0 4 0 R >> >> >>")
		kids = append(kids, strconv.Itoa(len(objs))+" 0 R")
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n)
	return classic(objs...)
}

const letter = "[0 0 612 792]"

type ocrAnswer struct {
	Files []File
	Info  *struct{ Pages, Recognized, Skipped, Empty, Unread int }
}

func askOCR(t *testing.T, c client, id string, body any, want int) ocrAnswer {
	t.Helper()
	var out ocrAnswer
	raw := c.call("POST", "/api/pdfs/"+id+"/tools/ocr", body, want)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func counts(out ocrAnswer) string {
	if out.Info == nil {
		return "no info"
	}
	said := fmt.Sprintf("%d pages: %d recognized, %d skipped, %d empty", out.Info.Pages, out.Info.Recognized, out.Info.Skipped, out.Info.Empty)
	if out.Info.Unread > 0 {
		said += fmt.Sprintf(", %d unread", out.Info.Unread)
	}
	return said
}

// argsAfter is the argument that follows flag.
func argsAfter(args []string, flag string) string {
	if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func TestOCRMakesANewPDFWithTheText(t *testing.T) {
	runner := &fakeOCR{layer: recognizedHello}
	c, _ := compressServer(t, runner, "ada-ocr")
	data := scanPDF(1, letter)
	id := uploadPDF(t, c, data)

	out := askOCR(t, c, id, nil, http.StatusCreated)
	if len(out.Files) != 1 || out.Files[0].Name != "a-ocr.pdf" || counts(out) != "1 pages: 1 recognized, 0 skipped, 0 empty" {
		t.Fatalf("files = %+v, %s", out.Files, counts(out))
	}
	if got := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK); !bytes.Equal(got, data) {
		t.Error("the original changed")
	}
	made := c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK)
	if got := text(t, made); !strings.Contains(got, "Hello scan") {
		t.Errorf("text = %q", got)
	}

	if !slices.Equal(runner.tools, []string{"pdftoppm", "Tesseract"}) {
		t.Fatalf("ran %q", runner.tools)
	}
	draw, read := runner.jobs[0], runner.jobs[1]
	for flag, want := range map[string]string{"-r": "300.000", "-f": "1", "-l": "1"} {
		if got := argsAfter(draw.Args, flag); got != want {
			t.Errorf("pdftoppm %s = %q, want %q", flag, got, want)
		}
	}
	for _, arg := range []string{"-cropbox", "-hide-annotations", "-gray", "-png", "-singlefile", "in/a.pdf", "out/page"} {
		if !slices.Contains(draw.Args, arg) {
			t.Errorf("pdftoppm args %q are missing %s", draw.Args, arg)
		}
	}
	if !bytes.Equal(draw.Files["a.pdf"], data) || string(read.Files["page.png"]) != "a picture" {
		t.Error("the programs did not get the file and then its picture")
	}
	if argsAfter(read.Args, "-l") != "eng" || argsAfter(read.Args, "--dpi") != "300" || argsAfter(read.Args, "-c") != "textonly_pdf=1" || read.Args[len(read.Args)-1] != "pdf" {
		t.Errorf("tesseract args %q", read.Args)
	}
	for _, job := range runner.jobs {
		if job.Limits.Time != ocrPageTime {
			t.Errorf("a program may take %v, want %v", job.Limits.Time, ocrPageTime)
		}
	}
}

func TestOCRLanguages(t *testing.T) {
	tests := []struct {
		body   string
		status int
		want   string // what Tesseract is told
	}{
		{``, http.StatusCreated, "eng"},
		{`{}`, http.StatusCreated, "eng"},
		{`{"languages": ["spa"]}`, http.StatusCreated, "spa"},
		{`{"languages": ["spa", "eng", "spa"]}`, http.StatusCreated, "eng+spa"},
		{`{"languages": []}`, http.StatusUnprocessableEntity, ""},
		{`{"languages": ["fra"]}`, http.StatusUnprocessableEntity, ""},
		{`{"languages": ["eng+osd"]}`, http.StatusUnprocessableEntity, ""},
		{`{"languages": ["-c"]}`, http.StatusUnprocessableEntity, ""},
		{`{"languages": "eng"}`, http.StatusBadRequest, ""},
		{`{"dpi": 4000}`, http.StatusBadRequest, ""},
	}
	for i, tt := range tests {
		t.Run(tt.body, func(t *testing.T) {
			runner := &fakeOCR{layer: recognizedHello}
			c, _ := compressServer(t, runner, fmt.Sprintf("lang%d-ocr", i))
			id := uploadPDF(t, c, scanPDF(1, letter))
			var body any
			if tt.body != "" {
				body = []byte(tt.body)
			}
			askOCR(t, c, id, body, tt.status)
			switch {
			case tt.want == "" && len(runner.jobs) > 0:
				t.Errorf("ran %q", runner.tools)
			case tt.want != "" && argsAfter(runner.jobs[1].Args, "-l") != tt.want:
				t.Errorf("-l %q, want %q", argsAfter(runner.jobs[1].Args, "-l"), tt.want)
			}
		})
	}
}

func TestOCRSkipsPagesThatHaveText(t *testing.T) {
	runner := &fakeOCR{layer: recognizedHello}
	c, _ := compressServer(t, runner, "bea-ocr")
	// The sample form, then a scan added to it.
	id := uploaded(t, c)
	c.call("POST", "/api/pdfs/"+id+"/merge?name=scan.pdf", scanPDF(1, letter), http.StatusOK)

	out := askOCR(t, c, id, nil, http.StatusCreated)
	if counts(out) != "2 pages: 1 recognized, 1 skipped, 0 empty" {
		t.Errorf("%s", counts(out))
	}
	if len(runner.jobs) != 2 || argsAfter(runner.jobs[0].Args, "-f") != "2" {
		t.Errorf("ran %q with %q", runner.tools, runner.jobs[0].Args)
	}
}

func TestOCRMakesNothingWhenThereIsNothingToDo(t *testing.T) {
	for name, tt := range map[string]struct {
		data   []byte
		layer  []byte
		counts string
		runs   int
	}{
		"every page has text":             {textLayer("BT /F 12 Tf 72 700 Td (Born digital) Tj ET"), recognizedHello, "1 pages: 0 recognized, 1 skipped, 0 empty", 0},
		"no words found":                  {scanPDF(2, letter), textLayer(""), "2 pages: 0 recognized, 0 skipped, 2 empty", 4},
		"a page that can’t be read whole": {packedPage, recognizedHello, "1 pages: 0 recognized, 0 skipped, 0 empty, 1 unread", 0},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &fakeOCR{layer: tt.layer}
			c, _ := compressServer(t, runner, "cal-ocr")
			id := uploadPDF(t, c, tt.data)
			before := listed(c)

			out := askOCR(t, c, id, nil, http.StatusOK)
			if len(out.Files) != 0 || counts(out) != tt.counts || len(runner.jobs) != tt.runs {
				t.Errorf("files = %+v, %s, ran %q", out.Files, counts(out), runner.tools)
			}
			if after := listed(c); after != before {
				t.Errorf("files went from %d to %d", before, after)
			}
		})
	}
}

func TestOCRLimits(t *testing.T) {
	t.Run("pages without text", func(t *testing.T) {
		runner := &fakeOCR{layer: recognizedHello}
		c, _ := compressServer(t, runner, "dee-ocr")
		id := uploadPDF(t, c, scanPDF(maxOCRPages+1, letter))
		body := c.call("POST", "/api/pdfs/"+id+"/tools/ocr", nil, http.StatusUnprocessableEntity)
		if !strings.Contains(string(body), "up to 20") || len(runner.jobs) != 0 {
			t.Errorf("answer = %s, ran %q", body, runner.tools)
		}
		id = uploadPDF(t, c, scanPDF(maxOCRPages, letter))
		if out := askOCR(t, c, id, nil, http.StatusCreated); out.Info.Recognized != maxOCRPages {
			t.Errorf("%s", counts(out))
		}
	})
	t.Run("a large page gets fewer dots", func(t *testing.T) {
		runner := &fakeOCR{layer: recognizedHello}
		c, _ := compressServer(t, runner, "eli-ocr")
		id := uploadPDF(t, c, scanPDF(1, "[0 0 1000 2400]"))
		askOCR(t, c, id, nil, http.StatusCreated)
		if dpi, read := argsAfter(runner.jobs[0].Args, "-r"), argsAfter(runner.jobs[1].Args, "--dpi"); dpi != "150.000" || read != "150" {
			t.Errorf("-r %s --dpi %s, want 150", dpi, read)
		}
	})
	t.Run("a page too large to read", func(t *testing.T) {
		runner := &fakeOCR{layer: recognizedHello}
		c, _ := compressServer(t, runner, "eve-ocr")
		id := uploadPDF(t, c, scanPDF(1, "[0 0 14400 14400]"))
		body := c.call("POST", "/api/pdfs/"+id+"/tools/ocr", nil, http.StatusUnprocessableEntity)
		if !strings.Contains(string(body), "too large") || len(runner.jobs) != 0 {
			t.Errorf("answer = %s, ran %q", body, runner.tools)
		}
	})
}

func TestOCRStoresNothingWhenAProgramFails(t *testing.T) {
	for name, tt := range map[string]struct {
		runner *fakeOCR
		want   string
	}{
		"too slow":         {&fakeOCR{err: native.ErrTimeout}, "took too long"},
		"too much memory":  {&fakeOCR{err: native.ErrMemory}, "too complex"},
		"failed":           {&fakeOCR{err: &native.ExitError{Tool: "Tesseract", Code: 1}}, "couldn’t be processed"},
		"nothing written":  {&fakeOCR{}, "couldn’t be processed"},
		"not a PDF":        {&fakeOCR{layer: []byte("%PDF-1.7 and nothing else")}, "couldn’t be processed"},
		"drawing too slow": {&fakeOCR{drawErr: native.ErrTimeout}, "took too long"},
		"drawing failed":   {&fakeOCR{drawErr: &native.ExitError{Tool: "pdftoppm", Code: 1}}, "couldn’t be processed"},
		"no picture":       {&fakeOCR{layer: recognizedHello, noPicture: true}, "couldn’t be processed"},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := compressServer(t, tt.runner, "fay-ocr")
			id := uploadPDF(t, c, scanPDF(1, letter))
			before := listed(c)
			body := c.call("POST", "/api/pdfs/"+id+"/tools/ocr", nil, http.StatusUnprocessableEntity)
			if !strings.Contains(string(body), tt.want) {
				t.Errorf("answer = %s, want %q", body, tt.want)
			}
			if after := listed(c); after != before {
				t.Errorf("files went from %d to %d", before, after)
			}
		})
	}
}

func TestOCRSaysWhyAPDFCannotTakeText(t *testing.T) {
	other := errors.New("something else")
	for _, tt := range []struct {
		err  error
		want string // what the person is told; "" when err stays as it is
	}{
		{pdf.ErrUnmarkable, "Part of this PDF can’t be read, so text can’t be added to it."},
		{pdf.ErrTooMuchToMark, "This PDF has too much on its pages to add text to."},
		{pdf.ErrMarkedTooLarge, native.ErrOutput.Error()},
		{other, ""},
	} {
		got := textLayerRefusal(tt.err)
		if tt.want == "" && got != tt.err || tt.want != "" && got.Error() != tt.want {
			t.Errorf("%v: %v", tt.err, got)
		}
	}
}

// What keeps a PDF from taking text is told before the pages are read, which
// takes long.
func TestOCRRefusesBeforeReadingWhatCannotTakeText(t *testing.T) {
	const inlinePage = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>"
	for name, tt := range map[string]struct {
		data   []byte
		status int
		want   string
		limit  int // of the new PDF, 0 for the usual
	}{
		"a page that is no object of its own": {
			data:   classic("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids ["+inlinePage+"] /Count 1 >>"),
			status: http.StatusUnprocessableEntity, want: "can’t be read",
		},
		"an object that can’t be read": {
			data: classic("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
				"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Annots [4 0 R] >>", "<< ]"),
			status: http.StatusUnprocessableEntity, want: "can’t be read",
		},
		"a result past the limit": {
			data: scanPDF(1, letter), status: http.StatusRequestEntityTooLarge, want: "too large", limit: 200,
		},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &fakeOCR{layer: recognizedHello}
			c, _ := compressServer(t, runner, "ola-ocr")
			id := uploadPDF(t, c, tt.data)
			before := listed(c)
			if tt.limit > 0 {
				old := maxPDFSize
				maxPDFSize = tt.limit
				defer func() { maxPDFSize = old }()
			}
			body := c.call("POST", "/api/pdfs/"+id+"/tools/ocr", nil, tt.status)
			if !strings.Contains(string(body), tt.want) || len(runner.jobs) != 0 {
				t.Errorf("answer = %s, ran %q", body, runner.tools)
			}
			if after := listed(c); after != before {
				t.Errorf("files went from %d to %d", before, after)
			}
		})
	}
}

// OCR is heavy, so it is only for those signed in, however a guest asks.
func TestOCRIsNotForGuests(t *testing.T) {
	runner := &fakeOCR{layer: recognizedHello}
	c, s := compressServer(t, runner, "gia-ocr")
	for name, query := range map[string]string{"naming the tool": "tool=ocr", "not naming it": "", "naming another": "tool=compress"} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.URL.RawQuery = query
				s.ServeHTTP(w, r)
			}))
			defer srv.Close()
			want := http.StatusForbidden
			if query == "tool=compress" {
				want = http.StatusBadRequest // let in as one tool, it may not run another
			}
			asGuest(t, srv.URL, "POST", "/api/pdfs/1-a.pdf/tools/ocr", nil, map[string][]byte{"1-a.pdf": scanPDF(1, letter)}, want)
			if len(runner.jobs) != 0 {
				t.Errorf("ran %q", runner.tools)
			}
		})
	}

	var health struct {
		Tools map[string]struct{ Guests, Available bool }
	}
	json.Unmarshal(c.call("GET", "/api/health", nil, http.StatusOK), &health)
	if got, ok := health.Tools["ocr"]; !ok || got.Guests || !got.Available {
		t.Errorf("health = %+v (listed %t)", got, ok)
	}
}

func TestOCRWithoutSignInIsForWhoeverUsesTheApp(t *testing.T) {
	s := New(testStore(t), "", nil)
	s.WithTools(&fakeOCR{layer: recognizedHello}, s.pdfWorker, s.guestTools)
	srv := httptest.NewServer(s)
	defer srv.Close()
	c := client{t, srv.URL}
	id := uploadPDF(t, c, scanPDF(1, letter))
	askOCR(t, c, id, nil, http.StatusCreated)
}

func TestOCRNeedsItsPrograms(t *testing.T) {
	c, _ := compressServer(t, runner{missing: true}, "hal-ocr")
	id := uploadPDF(t, c, scanPDF(1, letter))
	body := c.call("POST", "/api/pdfs/"+id+"/tools/ocr", nil, http.StatusNotImplemented)
	if !strings.Contains(string(body), "isn’t available") {
		t.Errorf("answer = %s", body)
	}
}

// What the app does with text, it does with recognized text too.
func TestOCRTextIsReadByTheConversions(t *testing.T) {
	c, _ := compressServer(t, &fakeOCR{layer: recognizedHello}, "ian-ocr")
	out := askOCR(t, c, uploadPDF(t, c, scanPDF(1, letter)), nil, http.StatusCreated)
	var made struct{ Files []File }
	json.Unmarshal(c.call("POST", "/api/pdfs/"+out.Files[0].ID+"/convert?to=xlsx", nil, http.StatusCreated), &made)
	if len(made.Files) != 1 {
		t.Fatalf("files = %+v", made.Files)
	}
	sheet := string(zipped(t, c.call("GET", "/api/files/"+made.Files[0].ID, nil, http.StatusOK))["xl/worksheets/sheet1.xml"])
	if !strings.Contains(sheet, "Hello scan") {
		t.Errorf("sheet = %s", sheet)
	}
}

// heavyPages is a PDF of n pages that all draw the same, which unpacks to far more
// than it takes in the file, after a line of text.
func heavyPages(n int) []byte {
	var packed bytes.Buffer
	w := zlib.NewWriter(&packed)
	w.Write([]byte("BT /F 12 Tf 72 700 Td (Born digital) Tj ET"))
	w.Write(bytes.Repeat([]byte{'\n'}, 8<<20))
	w.Close()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"",
		fmt.Sprintf("<< /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream", packed.Len(), packed.Bytes()),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	var kids []string
	for range n {
		objs = append(objs, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 3 0 R /Resources << /Font << /F 4 0 R >> >> >>")
		kids = append(kids, strconv.Itoa(len(objs))+" 0 R")
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n)
	return classic(objs...)
}

func TestPagesTooHeavyToLookThroughAreRefused(t *testing.T) {
	runner := &fakeOCR{layer: recognizedHello}
	c, _ := compressServer(t, runner, "max-ocr")
	id := uploadPDF(t, c, heavyPages(90))
	for path, want := range map[string]string{"/tools/ocr": "too much on its pages to add text", "/convert?to=pptx": "too much on its pages to make slides"} {
		body := c.call("POST", "/api/pdfs/"+id+path, nil, http.StatusUnprocessableEntity)
		if !strings.Contains(string(body), want) {
			t.Errorf("%s: answer = %s, want %q", path, body, want)
		}
	}
	if len(runner.jobs) != 0 {
		t.Errorf("ran %q", runner.tools)
	}
}

// The tests below use the real programs: run where they are installed, as in CI.

// scanOf is a scanner's PDF of a page: nothing but its picture, as a JPEG. entries
// are the boxes and rotation of the page, and place the cm that lays the picture
// over what they show. more are further objects, numbered from 6.
func scanOf(t *testing.T, s *native.Sandbox, source []byte, entries, place string, more ...string) []byte {
	t.Helper()
	res, err := s.Run(t.Context(), native.PDFToPPM{}, native.Job{
		Args: []string{"-r", "200", "-gray", "-jpeg", "-singlefile", "in/a.pdf", "out/page"}, Files: map[string][]byte{"a.pdf": source},
	})
	if err != nil {
		t.Fatal(err)
	}
	picture := res.Files["page.jpg"]
	// Asked for gray, pdftoppm may still write three channels, so the picture
	// says what it is.
	is, err := jpeg.DecodeConfig(bytes.NewReader(picture))
	if err != nil {
		t.Fatal(err)
	}
	space := "/DeviceRGB"
	if is.ColorModel == color.GrayModel {
		space = "/DeviceGray"
	}
	content := "q " + place + " cm /Im0 Do Q"
	return classic(append([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R " + entries + " /Contents 4 0 R /Resources << /XObject << /Im0 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent 8 /ColorSpace %s /Filter /DCTDecode /Length %d >>\nstream\n%s\nendstream", is.Width, is.Height, space, len(picture), picture),
	}, more...)...)
}

// printed is a Letter page with lines of text, in WinAnsi, from 100 points below
// its top.
func printed(lines ...string) []byte {
	content := "BT /F 28 Tf 72 692 Td 48 TL"
	for _, line := range lines {
		content += " (" + line + ") Tj T*"
	}
	return textLayer(content + " ET")
}

// looks is how pdftoppm shows the first page of data.
func looks(t *testing.T, s *native.Sandbox, data []byte) []byte {
	t.Helper()
	res, err := s.Run(t.Context(), native.PDFToPPM{}, native.Job{
		Args: []string{"-r", "100", "-cropbox", "-png", "-singlefile", "in/a.pdf", "out/page"}, Files: map[string][]byte{"a.pdf": data},
	})
	if err != nil {
		t.Fatal(err)
	}
	return res.Files["page.png"]
}

// mustRead stops the test, saying which step came up empty, unless Tesseract
// reads something in the picture of the scan.
func mustRead(t *testing.T, s *native.Sandbox, scan []byte) {
	t.Helper()
	res, err := s.Run(t.Context(), native.PDFToPPM{}, native.Job{
		Args: []string{"-r", "300", "-cropbox", "-gray", "-png", "-singlefile", "in/a.pdf", "out/page"}, Files: map[string][]byte{"a.pdf": scan},
	})
	if err != nil {
		t.Fatal(err)
	}
	picture, err := png.Decode(bytes.NewReader(res.Files["page.png"]))
	if err != nil {
		t.Fatal(err)
	}
	dark := 0
	for y := range picture.Bounds().Dy() {
		for x := range picture.Bounds().Dx() {
			if v, _, _, _ := picture.At(x, y).RGBA(); v < 0x8000 {
				dark++
			}
		}
	}
	if dark < 1000 {
		t.Fatalf("the picture of the scan is blank: %d dark pixels of %v. pdftoppm said %q", dark, picture.Bounds(), res.Stderr)
	}
	read, err := s.Run(t.Context(), native.Tesseract{}, native.Job{
		Args: []string{"in/page.png", "out/page", "-l", "eng", "--dpi", "300", "-c", "textonly_pdf=1", "pdf", "txt"}, Files: map[string][]byte{"page.png": res.Files["page.png"]},
	})
	if err != nil {
		t.Fatal(err)
	}
	layer, err := pdf.Open(read.Files["page.pdf"])
	found := false
	if err == nil {
		found, err = hasText(t.Context(), layer)
	}
	if err != nil || !found {
		t.Fatalf("no text in the layer (%v). Tesseract read %q and wrote %.3000q, and said %q", err, read.Files["page.txt"], read.Files["page.pdf"], read.Stderr)
	}
}

var (
	svgPage = regexp.MustCompile(`<g transform="matrix\(([^)]*)\)">`)
	svgText = regexp.MustCompile(`<text[^>]* transform="matrix\(([^)]*)\)"[^>]*>([^<]*)</text>`)
)

// wordAt is where the viewer of the app draws the start of a word on the first
// page, in points from its top left as shown.
func wordAt(t *testing.T, c client, id, word string) (x, y float64) {
	t.Helper()
	var shown struct{ Pages []struct{ SVG string } }
	if err := json.Unmarshal(c.call("GET", "/api/pdfs/"+id+"/pages", nil, http.StatusOK), &shown); err != nil || len(shown.Pages) == 0 {
		t.Fatalf("pages: %v", err)
	}
	svg := shown.Pages[0].SVG
	numbers := func(s string) (m [6]float64) {
		for i, f := range strings.Fields(s) {
			m[i], _ = strconv.ParseFloat(f, 64)
		}
		return m
	}
	page := numbers(svgPage.FindStringSubmatch(svg)[1])
	for _, found := range svgText.FindAllStringSubmatch(svg, -1) {
		if strings.TrimSpace(found[2]) == word {
			m := numbers(found[1])
			return m[4]*page[0] + m[5]*page[2] + page[4], m[4]*page[1] + m[5]*page[3] + page[5]
		}
	}
	t.Fatalf("no %q to select in %.2000s", word, svg)
	return 0, 0
}

func TestOCRWithTesseract(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.PDFToPPM{}, native.Tesseract{})
	c, _ := compressServer(t, sandbox, "jo-ocr")
	source := printed("The quick brown fox jumps", "El ni\xf1o so\xf1\xf3 ma\xf1ana")

	tests := []struct {
		name, entries, place string
		languages            []string
		words                []string
	}{
		{"English", "/MediaBox [0 0 612 792]", "612 0 0 792 0 0", []string{"eng"}, []string{"quick", "brown", "jumps"}},
		{"both languages", "/MediaBox [0 0 612 792]", "612 0 0 792 0 0", []string{"eng", "spa"}, []string{"quick", "niño", "soñó", "mañana"}},
		{"Spanish, turned and cropped", "/MediaBox [0 0 832 652] /CropBox [20 20 812 632] /Rotate 90", "0 612 -792 0 812 20", []string{"spa"}, []string{"niño", "soñó", "mañana"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scan := scanOf(t, sandbox, source, tt.entries, tt.place)
			id := uploadPDF(t, c, scan)
			mustRead(t, sandbox, scan)
			out := askOCR(t, c, id, map[string]any{"languages": tt.languages}, http.StatusCreated)
			if len(out.Files) != 1 || counts(out) != "1 pages: 1 recognized, 0 skipped, 0 empty" {
				t.Fatalf("files = %+v, %s", out.Files, counts(out))
			}
			made := c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK)
			got := text(t, made)
			for _, word := range tt.words {
				if !strings.Contains(got, word) {
					t.Errorf("no %q in %q", word, got)
				}
			}
			if !bytes.Equal(looks(t, sandbox, scan), looks(t, sandbox, made)) {
				t.Error("the page no longer looks the same")
			}
			// The first line starts 72 points in, on a baseline 100 points down,
			// the second 48 below it.
			word, baseline := tt.words[0], 100.0
			if word == "niño" {
				baseline = 148
			}
			if x, y := wordAt(t, c, out.Files[0].ID, word); x < 66 || x > 320 || y < baseline-8 || y > baseline+8 {
				t.Errorf("%q is selected at %.0f, %.0f, want it on the line at %.0f", word, x, y, baseline)
			}
			// It has its text now.
			again := askOCR(t, c, out.Files[0].ID, nil, http.StatusOK)
			if counts(again) != "1 pages: 0 recognized, 1 skipped, 0 empty" {
				t.Errorf("again: %s", counts(again))
			}
		})
	}
}

// A stamp, a comment or a filled field is not part of the scan, and has its text
// already where it has any, so none of it goes into the text of the page.
func TestOCRLeavesAnnotationsOutWithTesseract(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.PDFToPPM{}, native.Tesseract{})
	c, _ := compressServer(t, sandbox, "ned-ocr")
	scan := scanOf(t, sandbox, printed("The quick brown fox jumps"), "/MediaBox [0 0 612 792] /Annots [6 0 R]", "612 0 0 792 0 0",
		"<< /Type /Annot /Subtype /Stamp /Rect [72 300 540 380] /F 4 /AP << /N 7 0 R >> >>",
		"<< /Type /XObject /Subtype /Form /BBox [0 0 468 80] /Resources << /Font << /F 8 0 R >> >> /Length 40 >>\nstream\nBT /F 48 Tf 8 24 Td (CONFIDENTIAL) Tj ET\nendstream",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	)
	mustRead(t, sandbox, scan)
	out := askOCR(t, c, uploadPDF(t, c, scan), nil, http.StatusCreated)
	if len(out.Files) != 1 {
		t.Fatalf("files = %+v, %s", out.Files, counts(out))
	}
	got := text(t, c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK))
	if !strings.Contains(got, "quick") || strings.Contains(got, "CONFIDENTIAL") {
		t.Errorf("text = %q, want that of the scan alone", got)
	}
}

// LibreOffice reads the PDF to make slides, and must not show what the scan
// does not.
func TestOCRTextStaysOutOfSightInSlides(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.PDFToPPM{}, native.Tesseract{}, native.LibreOffice{})
	c, _ := compressServer(t, sandbox, "kit-ocr")
	scan := scanOf(t, sandbox, printed("The quick brown fox jumps"), "/MediaBox [0 0 612 792]", "612 0 0 792 0 0")
	mustRead(t, sandbox, scan)
	id := uploadPDF(t, c, scan)
	out := askOCR(t, c, id, nil, http.StatusCreated)
	var made struct{ Files []File }
	json.Unmarshal(c.call("POST", "/api/pdfs/"+out.Files[0].ID+"/convert?to=pptx", nil, http.StatusCreated), &made)
	if len(made.Files) != 1 {
		t.Fatalf("files = %+v", made.Files)
	}
	slide := string(zipped(t, c.call("GET", "/api/files/"+made.Files[0].ID, nil, http.StatusOK))["ppt/slides/slide1.xml"])
	for _, run := range regexp.MustCompile(`(?s)<a:r>.*?</a:r>`).FindAllString(slide, -1) {
		if !strings.Contains(run, `<a:alpha val="0"`) && !strings.Contains(run, "<a:noFill/>") {
			t.Fatalf("visible text on the slide: %s", run)
		}
	}
}

// Leaving the text of a scan out of its slides writes it anew, which has the
// limit of any new PDF.
func TestSlidesOfAScanTooLargeToWriteAnew(t *testing.T) {
	runner := &fakeOCR{}
	c, _ := compressServer(t, runner, "pia-ocr")
	id := uploadPDF(t, c, textLayer("BT 3 Tr /F 24 Tf 72 692 Td (Hello scan) Tj ET"))
	old := maxPDFSize
	maxPDFSize = 200
	defer func() { maxPDFSize = old }()

	body := c.call("POST", "/api/pdfs/"+id+"/convert?to=pptx", nil, http.StatusUnprocessableEntity)
	if !strings.Contains(string(body), "too large to make slides") || len(runner.jobs) != 0 {
		t.Errorf("answer = %s, ran %q", body, runner.tools)
	}
}

// A signed scan is only copied by those who say its signature may be left
// behind, as with the other tools.
func TestOCRAsksBeforeCopyingASignedPDF(t *testing.T) {
	signed := classic(
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
		"<< /FT /Sig /T (signature) /V << /Type /Sig /ByteRange [0 10 20 30] /Contents <00> >> >>",
	)
	runner := &fakeOCR{layer: recognizedHello}
	c, _ := compressServer(t, runner, "lea-ocr")
	id := uploadPDF(t, c, signed)

	body := c.call("POST", "/api/pdfs/"+id+"/tools/ocr", nil, http.StatusPreconditionRequired)
	if !strings.Contains(string(body), "digitally signed") || len(runner.jobs) != 0 {
		t.Errorf("answer = %s, ran %q", body, runner.tools)
	}
	var out ocrAnswer
	json.Unmarshal(c.call("POST", "/api/pdfs/"+id+"/tools/ocr?signed=break", nil, http.StatusCreated), &out)
	if len(out.Files) != 1 {
		t.Errorf("files = %+v", out.Files)
	}
}
