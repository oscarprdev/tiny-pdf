//go:build linux || darwin

package api

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"tinypdf/internal/document"
	"tinypdf/internal/native"
	"tinypdf/internal/native/nativetest"
	"tinypdf/internal/pdf"
)

// These run the real programs, and are skipped where one is missing. In CI, a
// missing one fails.

const secretText = "PRIVATEWORDS"

// pdfOf converts a file the way a request does.
func pdfOf(t *testing.T, sandbox native.Runner, name string, data []byte) []byte {
	t.Helper()
	res, err := officeToPDF(t.Context(), &ToolInput{Name: name, Data: data, Runner: sandbox})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res.Files[0].Data
}

func saysIn(t *testing.T, data []byte) string {
	t.Helper()
	doc, err := pdf.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, sheet := range doc.Sheets() {
		for _, row := range sheet.Rows {
			for _, c := range row {
				b.WriteString(c.Text + "|")
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// showsMagenta tells whether any page has the color of the picture.
func showsMagenta(t *testing.T, sandbox native.Runner, data []byte) bool {
	t.Helper()
	res, err := sandbox.Run(t.Context(), native.PDFToPPM{}, native.Job{Args: []string{"-png", "-r", "50", "in/a.pdf", "out/page"}, Files: map[string][]byte{"a.pdf": data}})
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range res.Files {
		img, err := png.Decode(bytes.NewReader(page))
		if err != nil {
			t.Fatal(err)
		}
		if hasMagenta(img) {
			return true
		}
	}
	return false
}

func hasMagenta(img image.Image) bool {
	box := img.Bounds()
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if r, g, b, _ := img.At(x, y).RGBA(); r > 0xc000 && g < 0x4000 && b > 0xc000 {
				return true
			}
		}
	}
	return false
}

// askedFor is what officeDocs asks for at base.
func askedFor(t *testing.T) map[string][]byte {
	t.Helper()
	book, err := document.Xlsx([]document.Sheet{{Name: "Page", Rows: [][]document.Cell{{{Text: secretText}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{
		"pic.png": magentaPicture(), "text.txt": []byte(secretText), "book.xlsx": book,
		"style.css": []byte("body { background-color: #ff00ff } p { color: #ff00ff; background-color: #ff00ff }"),
	}
}

func TestOfficeFilesKeepTheirTextAndPictures(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.LibreOffice{}, native.PDFToPPM{})
	for ext, data := range officeDocs("") {
		out := pdfOf(t, sandbox, "a."+ext, data)
		if got := saysIn(t, out); !strings.Contains(got, "Señal") {
			t.Errorf("%s says %q", ext, got)
		}
		// Also what shows that the tests below would see the picture.
		if !showsMagenta(t, sandbox, out) {
			t.Errorf("%s has no picture", ext)
		}
	}
}

func TestADocumentGetsNothingFromTheNetwork(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.LibreOffice{}, native.PDFToPPM{})
	there := askedFor(t)
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Write(there[strings.TrimPrefix(r.URL.Path, "/")])
	}))
	defer srv.Close()
	take := func() []string {
		mu.Lock()
		defer mu.Unlock()
		got := asked
		asked = nil
		return got
	}
	for ext, data := range officeDocs(srv.URL) {
		nativetest.Unshut(t, "a."+ext, data)
		// Outside, LibreOffice does go and ask for what a web page links to. What
		// an Office file links to it leaves alone, also when told to trust it.
		if outside := take(); ext == "html" && len(outside) == 0 {
			t.Error("a page asks for nothing outside, so this proves nothing")
		}
		checkNothingGotIn(t, sandbox, ext, data)
		if inside := take(); len(inside) != 0 {
			t.Errorf("%s asked for %q", ext, inside)
		}
	}
}

func checkNothingGotIn(t *testing.T, sandbox native.Runner, ext string, data []byte) {
	t.Helper()
	out := pdfOf(t, sandbox, "a."+ext, data)
	if got := saysIn(t, out); strings.Contains(got, secretText) || !strings.Contains(got, "Señal") {
		t.Errorf("%s says %q", ext, got)
	}
	if showsMagenta(t, sandbox, out) {
		t.Errorf("%s shows the picture", ext)
	}
}

func TestADocumentGetsNoLocalFile(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.LibreOffice{}, native.PDFToPPM{})
	// One folder as the server's are, and one the programs may read, as it is
	// among those of the system.
	for _, parent := range []string{"/tmp", "/usr/share"} {
		dir, err := os.MkdirTemp(parent, "tinypdf-test-")
		if err != nil {
			t.Logf("%s is left out: %v", parent, err)
			continue
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		os.Chmod(dir, 0o755)
		for name, data := range askedFor(t) {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for ext, data := range officeDocs("file://" + dir) {
			out := nativetest.Unshut(t, "a."+ext, data)
			if ext == "html" && !showsMagenta(t, sandbox, out) {
				t.Error("a page gets no picture outside, so this proves nothing")
			}
			t.Run(strings.TrimPrefix(parent, "/")+"/"+ext, func(t *testing.T) { checkNothingGotIn(t, sandbox, ext, data) })
		}
	}
}

// A picture that says it is a PNG and is a drawing, which can show other files.
func TestAPictureInAPageIsWhatItSays(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.LibreOffice{}, native.PDFToPPM{})
	dir, err := os.MkdirTemp("/usr/share", "tinypdf-test-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	os.Chmod(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, "pic.png"), magentaPicture(), 0o644); err != nil {
		t.Fatal(err)
	}
	page := []byte(`<!DOCTYPE html><html><body><p>Señal</p><img src="data:image/png;base64,` + drawingOf("file://"+dir+"/pic.png") + `" width="90" height="90"></body></html>`)
	if !showsMagenta(t, sandbox, nativetest.Unshut(t, "a.html", page)) {
		t.Error("the drawing shows no picture outside, so this proves nothing")
	}
	checkNothingGotIn(t, sandbox, "html", page)
}

// aTable is a PDF of two pages, the first with a table.
func aTable(t *testing.T, sandbox native.Runner) []byte {
	t.Helper()
	return pdfOf(t, sandbox, "a.html", []byte(`<html><body><h1>Año nuevo</h1><p>Una línea de texto.</p>
<table border="1" width="100%"><tr><td>Item</td><td>Units</td><td>Price</td></tr><tr><td>Paper clips</td><td>12</td><td>1,234.50</td></tr><tr><td>Ink</td><td>007</td><td>1.234</td></tr><tr><td>a_x0041_.txt</td><td>3</td><td>9</td></tr></table>
<p style="page-break-before: always">Second page</p></body></html>`))
}

func TestExcelFilesAreReadBackByLibreOffice(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.LibreOffice{})
	source := aTable(t, sandbox)
	doc, err := pdf.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	res, err := toXlsx(t.Context(), &ToolInput{Name: "a.pdf", Data: source, Doc: doc})
	if err != nil {
		t.Fatal(err)
	}
	back, err := sandbox.Run(t.Context(), native.LibreOffice{}, native.Job{
		Args:  []string{"--infilter=Calc MS Excel 2007 XML", "--convert-to", "csv:Text - txt - csv (StarCalc):44,34,76", "--outdir", "out", "in/a.xlsx"},
		Files: map[string][]byte{"a.xlsx": res.Files[0].Data},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(bytes.NewReader(back.Files["a.csv"]))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	want := [][]string{{"Año nuevo", "", ""}, {"Una línea de texto.", "", ""}, {"Item", "Units", "Price"}, {"Paper clips", "12", "1,234.50"}, {"Ink", "007", "1.234"}, {"a_x0041_.txt", "3", "9"}}
	if err != nil || !reflect.DeepEqual(rows, want) {
		t.Errorf("rows = %q, %v\nwant %q", rows, err, want)
	}
}

func TestPagesAreDrawnAsPictures(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.PDFToPPM{})
	picture, err := pdf.FromPicture(magentaPicture())
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := pdf.Open(picture)
	other, _ := pdf.Open(pagesFixture(1))
	two, err := doc.Merge(other, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	for tool, format := range map[string]string{"png": "png", "jpg": "jpeg"} {
		for pages, data := range map[int][]byte{1: picture, 2: two} {
			doc, err := pdf.Open(data)
			if err != nil {
				t.Fatal(err)
			}
			res, err := registry["convert/"+tool].Run(t.Context(), &ToolInput{Name: "a.pdf", Data: data, Doc: doc, Runner: sandbox})
			if err != nil {
				t.Fatal(err)
			}
			made := map[string][]byte{"only": res.Files[0].Data}
			first := "only"
			if pages > 1 {
				made, first = zipped(t, res.Files[0].Data), "a-page-01."+tool
			}
			if len(made) != pages {
				t.Fatalf("%d pictures of %d pages", len(made), pages)
			}
			img, got, err := image.Decode(bytes.NewReader(made[first]))
			// 45 points at 150 dots per inch, rounded up.
			if err != nil || got != format || img.Bounds().Dx() != 94 || !hasMagenta(img) {
				t.Errorf("%s: %s, %v", tool, got, err)
			}
		}
	}
}

func TestSlidesKeepTheTextAndThePicture(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.LibreOffice{}, native.PDFToPPM{})
	table, err := pdf.Open(aTable(t, sandbox))
	if err != nil {
		t.Fatal(err)
	}
	picture, _ := pdf.FromPicture(magentaPicture())
	last, _ := pdf.Open(picture)
	source, err := table.Merge(last, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := pdf.Open(source)
	res, err := toPptx(t.Context(), &ToolInput{Name: "a.pdf", Data: source, Doc: doc, Runner: sandbox})
	if err != nil {
		t.Fatal(err)
	}
	parts := zipped(t, res.Files[0].Data)
	for slide, want := range map[int][]string{1: {"<a:t>Año nuevo</a:t>", "<a:t>Una línea de texto.</a:t>", "Paper clips", "1,234.50"}, 2: {"Second page"}} {
		xml := string(parts[fmt.Sprintf("ppt/slides/slide%d.xml", slide)])
		for _, text := range want {
			if !strings.Contains(xml, text) {
				t.Errorf("slide %d has no text %q", slide, text)
			}
		}
	}
	if !strings.Contains(string(parts["ppt/slides/slide3.xml"]), "<p:pic>") {
		t.Error("the picture is not one")
	}
	// And back, as whoever opens it sees it.
	back := pdfOf(t, sandbox, "a.pptx", res.Files[0].Data)
	if got := saysIn(t, back); !strings.Contains(got, "Año nuevo") || !strings.Contains(got, "Second page") || !showsMagenta(t, sandbox, back) {
		t.Errorf("back as a PDF it says %q", got)
	}
}

// The whole way: the server, its worker, the sandbox and LibreOffice.
func TestConversionsRunInTheWorker(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.LibreOffice{}, native.PDFToPPM{})
	s := New(testStore(t), "", signIn(t)).
		WithTools(sandbox, NewToolSubprocess(os.Args[0], PDFWorkerArg), NewGuestToolSubprocess(os.Args[0], GuestWorkerArg)).
		WithPDFWorker(NewPDFSubprocess(os.Args[0], PDFWorkerArg))
	c := as(t, s, "wes-office")
	c.sent("office-to-pdf", "Señal.docx", officeDocs("")["docx"], http.StatusCreated)
	c.sent("image-to-pdf", "a.png", magentaPicture(), http.StatusCreated)
	if n := files(c); n != 2 {
		t.Fatalf("%d PDFs", n)
	}
	id := uploaded(t, c)
	for ext, name := range map[string]string{"pptx": "a.pptx", "png": "a.png", "jpg": "a.jpg", "xlsx": "a.xlsx", "html": "a.html"} {
		if f := c.converted(id, ext); f.Name != name || f.Size == 0 {
			t.Errorf("%s: %+v", ext, f)
		}
	}
	if n := len(c.madeFiles()); n != 5 {
		t.Errorf("%d files", n)
	}
}
