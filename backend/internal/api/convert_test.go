package api

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// zipped is what is in a zip, by name.
func zipped(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		if files[f.Name], err = io.ReadAll(r); err != nil {
			t.Fatal(err)
		}
		r.Close()
	}
	return files
}

func TestConvertToExcel(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "noa-convert")
	id := uploaded(t, c)
	f := c.converted(id, "xlsx")
	if f.Name != "a.xlsx" {
		t.Errorf("name = %s", f.Name)
	}
	sheet := string(zipped(t, c.call("GET", "/api/files/"+f.ID, nil, http.StatusOK))["xl/worksheets/sheet1.xml"])
	if !strings.Contains(sheet, ">Tiny PDF sample form<") || !strings.Contains(sheet, ">Newsletter<") {
		t.Errorf("sheet = %s", sheet)
	}
	picture := upload(c, "scan", picturePDF())
	if body := c.call("POST", "/api/pdfs/"+picture+"/convert?to=xlsx", nil, http.StatusUnprocessableEntity); !strings.Contains(string(body), "no text") {
		t.Errorf("a scan: %s", body)
	}
}

// drawing stands in for a program that writes files.
type drawing struct {
	out map[string][]byte
	err error
	job *native.Job
}

func (drawing) Available(native.Tool) error { return nil }

func (d drawing) Run(_ context.Context, _ native.Tool, job native.Job) (native.Result, error) {
	*d.job = job
	return native.Result{Files: maps.Clone(d.out)}, d.err
}

func drawingServer(t *testing.T, token string, out map[string][]byte, err error) (client, *native.Job) {
	t.Helper()
	s, job := New(testStore(t), "", signIn(t)), &native.Job{}
	s.WithTools(drawing{out, err, job}, s.pdfWorker, s.guestTools)
	return as(t, s, token), job
}

const (
	pngStart = "\x89PNG\r\n\x1a\n"
	jpgStart = "\xff\xd8\xff"
)

func TestPagesBecomePictures(t *testing.T) {
	c, job := drawingServer(t, "tea-convert", map[string][]byte{"page-1.png": []byte(pngStart + "1")}, nil)
	f := c.converted(uploaded(t, c), "png")
	if f.Name != "a.png" || string(c.call("GET", "/api/files/"+f.ID, nil, http.StatusOK)) != pngStart+"1" {
		t.Errorf("one page: %+v", f)
	}
	if got := strings.Join(job.Args, " "); got != "-r 150.000 -cropbox -png in/a.pdf out/page" {
		t.Errorf("args = %s", got)
	}

	c, job = drawingServer(t, "tea-convert", map[string][]byte{"page-2.jpg": []byte(jpgStart + "2"), "page-1.jpg": []byte(jpgStart + "1")}, nil)
	id := upload(c, "two", pagesFixture(2))
	f = c.converted(id, "jpg")
	got := zipped(t, c.call("GET", "/api/files/"+f.ID, nil, http.StatusOK))
	if f.Name != "two-jpg.zip" || len(got) != 2 || string(got["two-page-01.jpg"]) != jpgStart+"1" || string(got["two-page-02.jpg"]) != jpgStart+"2" {
		t.Errorf("two pages: %+v, %q", f, got)
	}
	if !slices.Contains(job.Args, "-jpeg") {
		t.Errorf("args = %q", job.Args)
	}
	// A picture for each page, or none at all.
	id = upload(c, "three", pagesFixture(3))
	c.call("POST", "/api/pdfs/"+id+"/convert?to=jpg", nil, http.StatusUnprocessableEntity)
	id = upload(c, "many", pagesFixture(101))
	if body := c.call("POST", "/api/pdfs/"+id+"/convert?to=jpg", nil, http.StatusUnprocessableEntity); !strings.Contains(string(body), "up to 100") {
		t.Errorf("101 pages: %s", body)
	}

	// A large page is drawn with fewer dots.
	large := bytes.ReplaceAll(pagesFixture(1), []byte("[0 0 200 200]"), []byte("[0 0 99 7200]"))
	c.call("POST", "/api/pdfs/"+upload(c, "large", large)+"/convert?to=jpg", nil, http.StatusUnprocessableEntity)
	if job.Args[1] != "50.000" {
		t.Errorf("a large page: %q", job.Args)
	}
}

func TestPicturesThatTakeTooMuchSayWhatToDo(t *testing.T) {
	most := maxPDFSize
	t.Cleanup(func() { maxPDFSize = most })
	two := map[string][]byte{"page-1.png": []byte(pngStart), "page-2.png": []byte(pngStart)}
	for name, tt := range map[string]struct {
		err  error
		most int
		want string
	}{
		"while they are drawn": {native.ErrOutput, most, "Try JPG, or split"}, "together": {nil, 100, "Try JPG, or split"},
	} {
		c, _ := drawingServer(t, "una-convert", two, tt.err)
		id := upload(c, "two", pagesFixture(2))
		maxPDFSize = tt.most
		if body := c.call("POST", "/api/pdfs/"+id+"/convert?to=png", nil, http.StatusUnprocessableEntity); !strings.Contains(string(body), tt.want) {
			t.Errorf("%s: %s", name, body)
		}
		maxPDFSize = most
	}
}

// LibreOffice paints the text a PDF hides, as that of a recognized scan, so it
// is handed the PDF without it.
func TestSlidesLeaveHiddenTextOut(t *testing.T) {
	slide := map[string][]byte{"a.pptx": pack(map[string]string{"ppt/slides/slide1.xml": "x"}, nil)}
	c, job := drawingServer(t, "ida-convert", slide, nil)
	c.converted(upload(c, "scan", textLayer("BT 3 Tr /F 24 Tf 72 692 Td (Hello scan) Tj ET")), "pptx")
	d, err := pdf.Open(job.Files["a.pdf"])
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := d.PagesWithoutText(t.Context(), 0); err != nil || len(got) != 1 {
		t.Errorf("LibreOffice was handed the hidden text: pages without text = %v", got)
	}

	shown := textLayer("BT /F 24 Tf 72 692 Td (Hello) Tj ET")
	c.converted(upload(c, "shown", shown), "pptx")
	if !bytes.Equal(job.Files["a.pdf"], shown) {
		t.Error("a PDF that hides no text was rewritten")
	}
}

func TestPagesBecomeSlides(t *testing.T) {
	slides := func(n int) map[string][]byte {
		parts := map[string]string{"ppt/slides/_rels/slide1.xml.rels": "x", "ppt/slideLayouts/slideLayout1.xml": "x"}
		for i := range n {
			parts[fmt.Sprintf("ppt/slides/slide%d.xml", i+1)] = "x"
		}
		return map[string][]byte{"a.pptx": pack(parts, nil)}
	}
	c, job := drawingServer(t, "vic-convert", slides(2), nil)
	id := upload(c, "two", pagesFixture(2))
	if f := c.converted(id, "pptx"); f.Name != "two.pptx" {
		t.Errorf("file = %+v", f)
	}
	if job.Args[0] != "--infilter=impress_pdf_import" {
		t.Errorf("args = %q", job.Args)
	}
	for name, out := range map[string]map[string][]byte{"a slide less": slides(1), "nothing": nil, "junk": {"a.pptx": []byte("PK\x03\x04")}} {
		c, _ := drawingServer(t, "vic-convert", out, nil)
		if body := c.call("POST", "/api/pdfs/"+upload(c, "two", pagesFixture(2))+"/convert?to=pptx", nil, http.StatusUnprocessableEntity); !strings.Contains(string(body), "couldn’t be processed") {
			t.Errorf("%s: %s", name, body)
		}
	}
}
