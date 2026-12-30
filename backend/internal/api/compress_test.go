package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"tinypdf/internal/native"
	"tinypdf/internal/native/nativetest"
	"tinypdf/internal/pdf"
)

// fakeQPDF answers a run of qpdf with out, and keeps the job it was given.
type fakeQPDF struct {
	out  []byte
	code int
	job  *native.Job
}

func (f fakeQPDF) Available(native.Tool) error { return nil }

func (f fakeQPDF) Run(_ context.Context, _ native.Tool, job native.Job) (native.Result, error) {
	if f.job != nil {
		*f.job = job
	}
	res := native.Result{Files: map[string][]byte{}, Code: f.code}
	if f.out != nil {
		res.Files["a.pdf"] = f.out
	}
	if f.code != 0 {
		return res, &native.ExitError{Tool: "qpdf", Code: f.code}
	}
	return res, nil
}

// bloated is the sample form with bytes a compression gets rid of.
func bloated() []byte {
	return append(pdf.Sample(false), strings.Repeat("% padding\n", 500)...)
}

func compressServer(t *testing.T, runner native.Runner, token string) (client, *Server) {
	t.Helper()
	s := New(testStore(t), "", signIn(t))
	s.WithTools(runner, s.pdfWorker, s.guestTools)
	return as(t, s, token), s
}

func uploadPDF(t *testing.T, c client, data []byte) string {
	t.Helper()
	var f File
	if err := json.Unmarshal(c.call("POST", "/api/pdfs?name=a.pdf", data, http.StatusCreated), &f); err != nil {
		t.Fatal(err)
	}
	return f.ID
}

type compressAnswer struct {
	Files []File
	Info  struct{ Before, After, Images int }
}

func askCompress(t *testing.T, c client, id string, want int) compressAnswer {
	t.Helper()
	var out compressAnswer
	if err := json.Unmarshal(c.call("POST", "/api/pdfs/"+id+"/tools/compress", nil, want), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func listed(c client) int {
	var files []File
	json.Unmarshal(c.call("GET", "/api/pdfs", nil, http.StatusOK), &files)
	return len(files)
}

// classic is a PDF of those objects, numbered from 1, the first the catalog.
func classic(objs ...string) []byte {
	var doc bytes.Buffer
	doc.WriteString("%PDF-1.7\n")
	var offsets []int
	for i, o := range objs {
		offsets = append(offsets, doc.Len())
		fmt.Fprintf(&doc, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := doc.Len()
	fmt.Fprintf(&doc, "xref\n0 %d\n0000000000 65535 f\r\n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&doc, "%010d 00000 n\r\n", off)
	}
	fmt.Fprintf(&doc, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return doc.Bytes()
}

func TestCompressMakesASmallerPDF(t *testing.T) {
	var job native.Job
	c, _ := compressServer(t, fakeQPDF{out: pdf.Sample(false), job: &job}, "cora-compress")
	data := bloated()
	id := uploadPDF(t, c, data)

	out := askCompress(t, c, id, http.StatusCreated)
	if len(out.Files) != 1 || out.Files[0].Name != "a-compressed.pdf" {
		t.Fatalf("files = %+v", out.Files)
	}
	if out.Info.Before != len(data) || out.Info.After != len(pdf.Sample(false)) || out.Info.Images != 0 {
		t.Errorf("info = %+v", out.Info)
	}
	if got := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK); !bytes.Equal(got, data) {
		t.Error("the original changed")
	}
	if !bytes.Equal(job.Files["a.pdf"], data) {
		t.Error("qpdf did not get the file")
	}
	for _, arg := range []string{"--object-streams=generate", "--recompress-flate", "in/a.pdf", "out/a.pdf"} {
		if !slices.Contains(job.Args, arg) {
			t.Errorf("args %q are missing %s", job.Args, arg)
		}
	}
	// The time of the tool, not the shorter one a program gets by default.
	if job.Limits.Time != usualToolTime {
		t.Errorf("qpdf may take %v, want %v", job.Limits.Time, usualToolTime)
	}
}

func TestCompressNeverReturnsALargerFile(t *testing.T) {
	data := pdf.Sample(false)
	for name, out := range map[string][]byte{"as large": data, "larger": bloated()} {
		t.Run(name, func(t *testing.T) {
			c, _ := compressServer(t, fakeQPDF{out: out}, "cleo-compress")
			id := uploadPDF(t, c, data)
			before := listed(c)

			got := askCompress(t, c, id, http.StatusOK)
			if len(got.Files) != 0 || got.Info.Before != len(data) || got.Info.After != len(data) || got.Info.Images != 0 {
				t.Errorf("answer = %+v", got)
			}
			if after := listed(c); after != before {
				t.Errorf("files went from %d to %d", before, after)
			}
		})
	}
}

func TestCompressStoresNothingItCannotTrust(t *testing.T) {
	tests := []struct {
		name string
		qpdf fakeQPDF
	}{
		{"qpdf failed", fakeQPDF{out: pdf.Sample(false), code: 2}},
		{"nothing written", fakeQPDF{}},
		{"not a PDF", fakeQPDF{out: []byte("%PDF-1.7 and nothing else")}},
		{"pages lost", fakeQPDF{out: twoPages(t)}},
		{"a warning about the file", fakeQPDF{out: pdf.Sample(false), code: 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := compressServer(t, tt.qpdf, "cass-compress")
			id := uploadPDF(t, c, append(bloated(), bytes.Repeat([]byte("% more\n"), 2000)...))
			before := listed(c)
			askCompress(t, c, id, http.StatusUnprocessableEntity)
			if after := listed(c); after != before {
				t.Errorf("files went from %d to %d", before, after)
			}
		})
	}
}

// twoPages is a PDF with another number of pages than the sample.
func twoPages(t *testing.T) []byte {
	t.Helper()
	one, err := pdf.Open(pdf.Sample(false))
	if err != nil {
		t.Fatal(err)
	}
	other, err := pdf.Open(pdf.Sample(false))
	if err != nil {
		t.Fatal(err)
	}
	two, err := one.Merge(other, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	return two
}

func TestCompressSaysWhyItRefusesADamagedPDF(t *testing.T) {
	c, _ := compressServer(t, fakeQPDF{out: pdf.Sample(false), code: 3}, "cade-compress")
	id := uploadPDF(t, c, bloated())
	body := c.call("POST", "/api/pdfs/"+id+"/tools/compress", nil, http.StatusUnprocessableEntity)
	if !strings.Contains(string(body), "has errors") {
		t.Errorf("answer = %s", body)
	}
}

func TestCompressRefusesASignedPDF(t *testing.T) {
	signed := classic(
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
		"<< /FT /Sig /T (signature) /V << /Type /Sig /ByteRange [0 10 20 30] /Contents <00> >> >>",
	)
	c, _ := compressServer(t, fakeQPDF{out: pdf.Sample(false)}, "carl-compress")
	id := uploadPDF(t, c, signed)
	body := c.call("POST", "/api/pdfs/"+id+"/tools/compress", nil, http.StatusUnprocessableEntity)
	if !strings.Contains(string(body), "signed") {
		t.Errorf("answer = %s", body)
	}
}

func TestCompressIsOpenToGuests(t *testing.T) {
	c, s := compressServer(t, fakeQPDF{out: pdf.Sample(false)}, "cyd-compress")
	// A guest says which tool it is in the address, so it can be let in unread.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.RawQuery = "tool=compress"
		s.ServeHTTP(w, r)
	}))
	defer srv.Close()
	data := bloated()
	got := asGuest(t, srv.URL, "POST", "/api/pdfs/1-a.pdf/tools/compress", nil, map[string][]byte{"1-a.pdf": data}, http.StatusOK)
	var out compressAnswer
	if err := json.Unmarshal(got.result, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Files) != 1 || out.Files[0].Name != "a-compressed.pdf" {
		t.Fatalf("result = %s", got.result)
	}
	if out.Info.Before != len(data) || out.Info.After != len(pdf.Sample(false)) {
		t.Errorf("info = %+v", out.Info)
	}
	// The browser keeps a guest's files, so the new one has to come back.
	if !bytes.Equal(got.files[out.Files[0].ID], pdf.Sample(false)) {
		t.Errorf("file %q was not sent back", out.Files[0].ID)
	}

	var health struct {
		Tools map[string]struct{ Guests, Available bool }
	}
	json.Unmarshal(c.call("GET", "/api/health", nil, http.StatusOK), &health)
	if got := health.Tools["compress"]; !got.Guests || !got.Available {
		t.Errorf("health = %+v", got)
	}
}

func TestCompressNeedsQPDF(t *testing.T) {
	c, _ := compressServer(t, runner{missing: true}, "cal-compress")
	id := uploadPDF(t, c, bloated())
	askCompress(t, c, id, http.StatusNotImplemented)
}

// photoPDF is a page with a line of text and a photo saved at a higher quality
// than it needs, merged with the sample form.
func photoPDF(t *testing.T) (data []byte, photo []byte) {
	t.Helper()
	const w, h = 800, 600
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			wave := 40 * math.Sin(float64(x)/17) * math.Cos(float64(y)/23)
			img.SetRGBA(x, y, color.RGBA{uint8(100 + wave), uint8(60 + 120*x/w), uint8(60 + 120*y/h), 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 98}); err != nil {
		t.Fatal(err)
	}
	photo = b.Bytes()
	content := "BT /Helv 22 Tf 72 730 Td (Text that stays) Tj ET q 400 0 0 300 72 300 cm /Im0 Do Q"
	doc := classic(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /Helv 5 0 R >> /XObject << /Im0 6 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent 8 /ColorSpace /DeviceRGB /Filter /DCTDecode /Length %d >>\nstream\n%s\nendstream", w, h, len(photo), photo),
	)
	first, err := pdf.Open(doc)
	if err != nil {
		t.Fatal(err)
	}
	form, err := pdf.Open(pdf.Sample(false))
	if err != nil {
		t.Fatal(err)
	}
	data, err = first.Merge(form, "photo", "form")
	if err != nil {
		t.Fatal(err)
	}
	return data, photo
}

func text(t *testing.T, data []byte) string {
	t.Helper()
	doc, err := pdf.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	content, _, err := doc.Extract()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, block := range content.Blocks {
		for _, r := range block.Runs {
			b.WriteString(r.Text)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// worstBlock is the peak signal-to-noise ratio, in dB, of the 16 by 16 block
// where two pictures of one size differ most.
func worstBlock(a, b image.Image) float64 {
	bounds := a.Bounds()
	worst := math.Inf(1)
	for top := 0; top < bounds.Dy(); top += 16 {
		for left := 0; left < bounds.Dx(); left += 16 {
			var sum, count float64
			for y := top; y < min(top+16, bounds.Dy()); y++ {
				for x := left; x < min(left+16, bounds.Dx()); x++ {
					r1, g1, b1, _ := a.At(x, y).RGBA()
					r2, g2, b2, _ := b.At(x, y).RGBA()
					for _, d := range []float64{float64(r1>>8) - float64(r2>>8), float64(g1>>8) - float64(g2>>8), float64(b1>>8) - float64(b2>>8)} {
						sum += d * d
						count++
					}
				}
			}
			if sum > 0 {
				worst = min(worst, 10*math.Log10(255*255*count/sum))
			}
		}
	}
	return worst
}

// checkPhoto looks at the one JPEG of made: still an RGB picture of the size it
// had, and within the bound of the one it was.
func checkPhoto(t *testing.T, made, photo []byte) {
	t.Helper()
	start := bytes.Index(made, []byte{0xff, 0xd8, 0xff})
	if start < 0 {
		t.Fatal("no JPEG in the result")
	}
	dict := string(made[max(0, bytes.LastIndex(made[:start], []byte(" obj"))):start])
	for _, want := range []string{"/DeviceRGB", "/Width 800", "/Height 600", "/BitsPerComponent 8", "/DCTDecode"} {
		if !strings.Contains(dict, want) {
			t.Errorf("image dictionary %q is missing %s", dict, want)
		}
	}
	after, err := jpeg.Decode(bytes.NewReader(made[start:]))
	if err != nil {
		t.Fatal(err)
	}
	before, err := jpeg.Decode(bytes.NewReader(photo))
	if err != nil {
		t.Fatal(err)
	}
	if after.Bounds() != before.Bounds() || after.ColorModel() != before.ColorModel() {
		t.Fatalf("picture went from %v to %v", before.Bounds(), after.Bounds())
	}
	if got := worstBlock(before, after); got < 35 {
		t.Errorf("worst block = %.1f dB, want at least 35", got)
	}
}

// With the real qpdf: run where it is installed, as in CI.
func TestCompressWithQPDF(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.QPDF{})
	c, _ := compressServer(t, sandbox, "cruz-compress")
	data, photo := photoPDF(t)
	id := uploadPDF(t, c, data)

	out := askCompress(t, c, id, http.StatusCreated)
	if len(out.Files) != 1 || out.Info.Before != len(data) || out.Info.After >= len(data) || out.Info.Images != 1 {
		t.Fatalf("answer = %+v for %d bytes", out, len(data))
	}
	made := c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK)
	if len(made) != out.Info.After || len(made) >= len(photo) {
		t.Errorf("made %d bytes, info says %d, the photo alone was %d", len(made), out.Info.After, len(photo))
	}
	if got, want := text(t, made), text(t, data); got != want || !strings.Contains(got, "Text that stays") {
		t.Errorf("text = %q, want %q", got, want)
	}

	checkPhoto(t, made, photo)

	before, _ := pdf.Open(data)
	after, err := pdf.Open(made)
	if err != nil {
		t.Fatal(err)
	}
	fieldsBefore, fieldsAfter := before.Fields(), after.Fields()
	if fmt.Sprint(fieldsBefore) != fmt.Sprint(fieldsAfter) || len(fieldsAfter) == 0 {
		t.Errorf("fields = %v, want %v", fieldsAfter, fieldsBefore)
	}
	if got, want := fmt.Sprint(after.Parts()), fmt.Sprint(before.Parts()); got != want {
		t.Errorf("parts = %s, want %s", got, want)
	}

	// Compressing the result again has nothing left to gain from the image.
	again := askCompress(t, c, out.Files[0].ID, http.StatusOK)
	if again.Info.Images != 0 || again.Info.After > again.Info.Before {
		t.Errorf("again = %+v", again.Info)
	}
}
