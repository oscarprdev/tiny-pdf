//go:build linux || darwin

package native_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"tinypdf/internal/native"
	"tinypdf/internal/native/nativetest"
	"tinypdf/internal/pdf"
)

// These run the real programs, and are skipped where one is missing.

func run(t *testing.T, s *native.Sandbox, tool native.Tool, job native.Job) native.Result {
	t.Helper()
	res, err := s.Run(t.Context(), tool, job)
	if err != nil {
		t.Fatalf("%s %q: %v\n%s%s", tool.Name(), job.Args, err, res.Stdout, res.Stderr)
	}
	return res
}

func file(t *testing.T, res native.Result, name string) []byte {
	t.Helper()
	data, ok := res.Files[name]
	if !ok {
		t.Fatalf("no %s, only %q\n%s%s", name, slices.Collect(maps.Keys(res.Files)), res.Stdout, res.Stderr)
	}
	return data
}

// text is what a PDF says, as far as this app can read it.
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

func convert(name, to string, data []byte) native.Job {
	return native.Job{Args: []string{"--convert-to", to, "--outdir", "out", "in/" + name}, Files: map[string][]byte{name: data}}
}

func page(body string) []byte {
	return []byte(`<!DOCTYPE html><html><head><meta charset="utf-8"></head><body>` + body + `</body></html>`)
}

func TestLibreOfficeConverts(t *testing.T) {
	s := nativetest.Sandbox(t, native.LibreOffice{})
	out := file(t, run(t, s, native.LibreOffice{}, convert("a.html", "pdf", page("<p>Hello from a page</p>"))), "a.pdf")
	if got := text(t, out); !strings.Contains(got, "Hello from a page") {
		t.Errorf("text = %q", got)
	}
	docx := file(t, run(t, s, native.LibreOffice{}, convert("a.html", "docx:Office Open XML Text", page("<p>Hello</p>"))), "a.docx")
	back := file(t, run(t, s, native.LibreOffice{}, convert("b.docx", "pdf", docx)), "b.pdf")
	if got := text(t, back); !strings.Contains(got, "Hello") {
		t.Errorf("text = %q", got)
	}
	if left, _ := filepath.Glob("/tmp/OSL_PIPE_*"); len(left) > 0 && runtime.GOOS == "linux" {
		t.Errorf("sockets left behind: %q", left)
	}
	xlsx := file(t, run(t, s, native.LibreOffice{}, convert("a.csv", "xlsx", []byte("one,two\n1,2\n"))), "a.xlsx")
	if !bytes.HasPrefix(xlsx, []byte("PK")) {
		t.Errorf("xlsx = %.20q", xlsx)
	}
}

// loose is LibreOffice told to trust every document, so what holds is the sandbox.
type loose struct{ native.LibreOffice }

const trusting = `<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="MacroSecurityLevel" oor:op="fuse"><value>0</value></prop></item>
<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="SecureURL" oor:op="fuse"><value><it>file:///</it></value></prop></item>
<item oor:path="/org.openoffice.Office.Writer/Content/Update"><prop oor:name="Link" oor:op="fuse"><value>0</value></prop></item>
<item oor:path="/org.openoffice.Office.Calc/Content/Update"><prop oor:name="Link" oor:op="fuse"><value>0</value></prop></item>
</oor:items>
`

func (l loose) Setup(dir string) native.Setup {
	setup := l.LibreOffice.Setup(dir)
	setup.Files = map[string][]byte{"profile/user/registrymodifications.xcu": []byte(trusting)}
	return setup
}

func dot() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for i := range 40 * 40 {
		img.Set(i%40, i/40, color.RGBA{uint8(i), 80, 200, 255})
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

// linking is documents that ask for what is at link, in each way we know.
func linking(t *testing.T, link string) map[string][]byte {
	t.Helper()
	docs := map[string][]byte{
		"img.html": page(`<p>text</p><img src="` + link + `" width="40" height="40"><link rel="stylesheet" href="` + link + `"><iframe src="` + link + `"></iframe><object data="` + link + `"></object>`),
		"text.fodt": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<office:document xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" xmlns:svg="urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0" xmlns:xlink="http://www.w3.org/1999/xlink" office:version="1.2" office:mimetype="application/vnd.oasis.opendocument.text"><office:body><office:text>
<text:p>text</text:p>
<text:section text:name="s" text:protected="false"><text:section-source xlink:type="simple" xlink:href="` + link + `" text:filter-name="Text"/><text:p>old</text:p></text:section>
<text:p><draw:frame svg:width="2cm" svg:height="2cm"><draw:image xlink:type="simple" xlink:href="` + link + `" xlink:actuate="onLoad"/></draw:frame></text:p>
</office:text></office:body></office:document>`),
		"cells.fods": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<office:document xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:xlink="http://www.w3.org/1999/xlink" xmlns:of="urn:oasis:names:tc:opendocument:xmlns:of:1.2" office:version="1.2" office:mimetype="application/vnd.oasis.opendocument.spreadsheet"><office:body><office:spreadsheet>
<table:table table:name="own"><table:table-row><table:table-cell office:value-type="string"><text:p>text</text:p></table:table-cell><table:table-cell table:formula="of:=COM.MICROSOFT.WEBSERVICE(&quot;` + link + `&quot;)"/><table:table-cell table:formula="of:=['` + link + `'#$Sheet1.A1]"/></table:table-row></table:table>
<table:table table:name="linked"><table:table-source xlink:type="simple" xlink:href="` + link + `" table:filter-name="Text - txt - csv (StarCalc)"/><table:table-row><table:table-cell/></table:table-row></table:table>
</office:spreadsheet></office:body></office:document>`),
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, content := range map[string]string{
		"[Content_Types].xml":          `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":                  `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/_rels/document.xml.rels": `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="p" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="` + link + `" TargetMode="External"/></Relationships>`,
		"word/document.xml":            `<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><w:body><w:p><w:r><w:t>text</w:t></w:r></w:p><w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText>INCLUDETEXT "` + link + `"</w:instrText></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p><w:p><w:r><w:drawing><wp:inline><wp:extent cx="500000" cy="500000"/><wp:docPr id="1" name="p"/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="1" name="p"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:link="p"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="500000" cy="500000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p></w:body></w:document>`,
	} {
		w, _ := z.Create(name)
		w.Write([]byte(content))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	docs["word.docx"] = b.Bytes()
	return docs
}

const nobody = 65534

// lend gives a folder of t.TempDir and files in it to the user that unshut runs as.
func lend(t *testing.T, dir string, files ...string) {
	t.Helper()
	if err := os.Chmod(filepath.Dir(dir), 0o711); err != nil { // the way to it is root's
		t.Fatal(err)
	}
	for _, name := range append(files, dir) {
		if err := os.Chown(name, nobody, nobody); err != nil {
			t.Fatal(err)
		}
	}
}

// unshut converts a document with LibreOffice and no sandbox, to show that it
// does ask for what the document links to.
func unshut(t *testing.T, name string, data []byte) {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, name), data, 0o600)
	var program string
	for _, p := range (native.LibreOffice{}).Paths() {
		if _, err := os.Stat(p); err == nil && program == "" {
			program = p
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "-env:UserInstallation=file://"+dir+"/profile", "--headless", "--convert-to", "pdf", "--outdir", dir, filepath.Join(dir, name))
	cmd.Env = append(os.Environ(), "HOME="+dir, "SAL_USE_VCLPLUGIN=svp")
	cmd.WaitDelay = time.Second // it may leave a child behind that holds its output
	if os.Getuid() == 0 {
		// As root it writes to the folders of the system, and leaves files there
		// that keep it from starting for anybody else.
		lend(t, dir, filepath.Join(dir, name))
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: nobody, Gid: nobody}}
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("outside: %v %s", err, out)
	}
}

func TestADocumentLoadsNothingFromTheNetwork(t *testing.T) {
	s := nativetest.Sandbox(t, native.LibreOffice{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write(dot())
	}))
	defer srv.Close()
	docs := linking(t, srv.URL+"/dot.png")
	unshut(t, "img.html", docs["img.html"])
	if hits.Load() == 0 {
		t.Fatal("not even asked for outside, so this proves nothing")
	}
	hits.Store(0)
	for name, data := range docs {
		for _, office := range []native.Tool{native.LibreOffice{}, loose{}} {
			run(t, s, office, convert(name, "pdf", data))
		}
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("%d requests", n)
	}
}

func TestQPDFTakesAPasswordFromAFile(t *testing.T) {
	s := nativetest.Sandbox(t, native.QPDF{})
	locked := file(t, run(t, s, native.QPDF{}, native.Job{
		Args:    []string{"@secret/args", "in/a.pdf", "out/a.pdf"},
		Files:   map[string][]byte{"a.pdf": pdf.Sample(false)},
		Secrets: map[string][]byte{"args": []byte("--encrypt\n--user-password=open sesame\n--owner-password=owner\n--bits=256\n--\n")},
	}), "a.pdf")
	if _, err := pdf.Open(locked); !errors.Is(err, pdf.ErrEncrypted) {
		t.Fatalf("not encrypted: %v", err)
	}
	unlock := func(password string) (native.Result, error) {
		return s.Run(t.Context(), native.QPDF{}, native.Job{
			Args:    []string{"--decrypt", "@secret/args", "in/a.pdf", "out/a.pdf"},
			Files:   map[string][]byte{"a.pdf": locked},
			Secrets: map[string][]byte{"args": []byte("--password=" + password + "\n")},
		})
	}
	if _, err := unlock("wrong"); !errors.Is(err, native.ErrFailed) {
		t.Errorf("wrong password: %v", err)
	}
	res, err := unlock("open sesame")
	if err != nil {
		t.Fatalf("%v %s", err, res.Stderr)
	}
	if _, err := pdf.Open(file(t, res, "a.pdf")); err != nil {
		t.Errorf("unlocked: %v", err)
	}
}

func TestPopplerReadsAndDraws(t *testing.T) {
	s := nativetest.Sandbox(t, native.PDFInfo{}, native.PDFToPPM{}, native.PDFToCairo{})
	in := map[string][]byte{"a.pdf": pdf.Sample(false)}
	if out := run(t, s, native.PDFInfo{}, native.Job{Args: []string{"in/a.pdf"}, Files: in}).Stdout; !bytes.Contains(out, []byte("Pages:")) {
		t.Errorf("pdfinfo = %s", out)
	}
	for _, tool := range []native.Tool{native.PDFToPPM{}, native.PDFToCairo{}} {
		res := run(t, s, tool, native.Job{Args: []string{"-png", "-r", "50", "-singlefile", "in/a.pdf", "out/page"}, Files: in})
		img, err := png.Decode(bytes.NewReader(file(t, res, "page.png")))
		if err != nil || img.Bounds().Dx() < 100 {
			t.Errorf("%s: %v", tool.Name(), err)
		}
	}
}

func TestTesseractMakesTextInBothLanguages(t *testing.T) {
	s := nativetest.Sandbox(t, native.LibreOffice{}, native.PDFToPPM{}, native.Tesseract{})
	doc := file(t, run(t, s, native.LibreOffice{}, convert("a.html", "pdf", page(`<p style="font-size:24pt">The quick brown fox jumps</p><p style="font-size:24pt">El niño soñó mañana</p>`))), "a.pdf")
	scan := file(t, run(t, s, native.PDFToPPM{}, native.Job{
		Args: []string{"-png", "-r", "200", "-singlefile", "in/a.pdf", "out/page"}, Files: map[string][]byte{"a.pdf": doc},
	}), "page.png")
	res := run(t, s, native.Tesseract{}, native.Job{
		Args: []string{"in/page.png", "out/page", "-l", "eng+spa", "--dpi", "200", "pdf", "txt"}, Files: map[string][]byte{"page.png": scan},
	})
	for _, want := range []string{"The quick brown fox jumps", "El niño soñó mañana"} {
		if got := string(file(t, res, "page.txt")); !strings.Contains(got, want) {
			t.Errorf("txt: no %q in %q", want, got)
		}
		for _, word := range strings.Fields(want) {
			if got := text(t, file(t, res, "page.pdf")); !strings.Contains(got, word) {
				t.Errorf("pdf: no %q in %q", word, got)
			}
		}
	}
}

func TestPDFSigSignsAndValidates(t *testing.T) {
	s := nativetest.Sandbox(t, native.Certutil{}, native.PK12Util{}, native.PDFSig{})
	password := map[string][]byte{"password": []byte("p12 password\n")}

	// An identity, as a person would bring it: a .p12 file with a password.
	db := run(t, s, native.Certutil{}, native.Job{Args: []string{"-N", "-d", "sql:out", "--empty-password"}}).Files
	seed := func(files map[string][]byte) map[string][]byte {
		in := map[string][]byte{}
		for name, data := range files {
			in["out/"+name] = data
		}
		return in
	}
	in := seed(db)
	in["noise"] = bytes.Repeat([]byte("not random at all, just a test. "), 64)
	db = run(t, s, native.Certutil{}, native.Job{
		Args:  []string{"-S", "-x", "-n", "signer", "-s", "CN=Ana Signer", "-t", "CTu,CTu,CTu", "-k", "rsa", "-g", "2048", "-Z", "SHA256", "-m", "7", "-v", "12", "-z", "in/noise", "-d", "sql:out"},
		Files: in,
	}).Files
	p12 := file(t, run(t, s, native.PK12Util{}, native.Job{
		Args: []string{"-o", "out/id.p12", "-n", "signer", "-d", "sql:out", "-w", "secret/password"}, Files: seed(db), Secrets: password,
	}), "id.p12")

	// Signing with it: a database for this once, then pdfsig.
	db = run(t, s, native.Certutil{}, native.Job{Args: []string{"-N", "-d", "sql:out", "--empty-password"}}).Files
	in = seed(db)
	in["id.p12"] = p12
	if res, err := s.Run(t.Context(), native.PK12Util{}, native.Job{
		Args: []string{"-i", "in/id.p12", "-d", "sql:out", "-w", "secret/password"}, Files: in, Secrets: map[string][]byte{"password": []byte("wrong\n")},
	}); err == nil {
		t.Errorf("a wrong password was taken: %s", res.Stdout)
	}
	db = run(t, s, native.PK12Util{}, native.Job{Args: []string{"-i", "in/id.p12", "-d", "sql:out", "-w", "secret/password"}, Files: in, Secrets: password}).Files
	delete(db, "id.p12")

	in = maps.Clone(db)
	in["a.pdf"] = pdf.Sample(false)
	signed := file(t, run(t, s, native.PDFSig{}, native.Job{Args: []string{"-nssdir", "sql:in", "-add-signature", "-nick", "signer", "in/a.pdf", "out/signed.pdf"}, Files: in}), "signed.pdf")

	check := func(data []byte) string {
		in := maps.Clone(db)
		in["a.pdf"] = data
		res, err := s.Run(t.Context(), native.PDFSig{}, native.Job{Args: []string{"-nssdir", "sql:in", "in/a.pdf"}, Files: in})
		if err != nil && !errors.Is(err, native.ErrFailed) {
			t.Fatal(err)
		}
		return string(res.Stdout) + string(res.Stderr)
	}
	if got := check(signed); !strings.Contains(got, "Signature is Valid") || !strings.Contains(got, "Ana Signer") {
		t.Errorf("signed: %s", got)
	}
	changed := bytes.Replace(signed, []byte("%PDF-1"), []byte("%PDF-2"), 1)
	if got := check(changed); strings.Contains(got, "Signature is Valid") {
		t.Errorf("changed after signing: %s", got)
	}
}
