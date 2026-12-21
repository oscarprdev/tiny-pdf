package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/document"
	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

func TestConvertCreatesADocumentAndLeavesThePDF(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	var up File
	original := pdf.Sample(false)
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=Form.pdf", original, http.StatusCreated), &up)

	var conv File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/convert?to=docx", nil, http.StatusCreated), &conv)
	if !strings.HasSuffix(conv.ID, "-Form.docx") || conv.Name != "Form.docx" || conv.Size == 0 {
		t.Fatalf("converted = %+v", conv)
	}

	// The PDF is as it was, and the list of PDFs does not show the document.
	if got := c.call(http.MethodGet, "/api/pdfs/"+up.ID, nil, http.StatusOK); !bytes.Equal(got, original) {
		t.Fatal("the PDF changed")
	}
	var pdfs, docs []File
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &pdfs)
	json.Unmarshal(c.call(http.MethodGet, "/api/docs", nil, http.StatusOK), &docs)
	if len(pdfs) != 1 || pdfs[0].ID != up.ID || len(docs) != 1 || docs[0].ID != conv.ID {
		t.Fatalf("pdfs = %+v, docs = %+v", pdfs, docs)
	}

	// Converting again makes another file.
	time.Sleep(2 * time.Millisecond)
	var again File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/convert?to=docx", nil, http.StatusCreated), &again)
	json.Unmarshal(c.call(http.MethodGet, "/api/docs", nil, http.StatusOK), &docs)
	if again.ID == conv.ID || len(docs) != 2 || docs[0].ID != again.ID {
		t.Fatalf("docs = %+v", docs)
	}

	// The text is there, with the title as a heading.
	var d document.Document
	json.Unmarshal(c.call(http.MethodGet, "/api/docs/"+conv.ID, nil, http.StatusOK), &d)
	if d.Source != "Form.pdf" || len(d.Blocks) == 0 || d.Blocks[0].Kind != document.Heading1 || d.Blocks[0].Runs[0].Text != "Tiny PDF sample form" {
		t.Fatalf("document = %+v", d)
	}

	// Saving changes the document and nothing else.
	d.Blocks[0].Runs[0].Text = "Edited title"
	d.Source = "ignored"
	c.call(http.MethodPut, "/api/docs/"+conv.ID, d, http.StatusOK)
	var saved document.Document
	json.Unmarshal(c.call(http.MethodGet, "/api/docs/"+conv.ID, nil, http.StatusOK), &saved)
	if saved.Blocks[0].Runs[0].Text != "Edited title" || saved.Source != "Form.pdf" {
		t.Fatalf("saved = %+v", saved)
	}
	var other document.Document
	json.Unmarshal(c.call(http.MethodGet, "/api/docs/"+again.ID, nil, http.StatusOK), &other)
	if other.Blocks[0].Runs[0].Text != "Tiny PDF sample form" {
		t.Fatal("saving one document changed another")
	}
	if got := c.call(http.MethodGet, "/api/pdfs/"+up.ID, nil, http.StatusOK); !bytes.Equal(got, original) {
		t.Fatal("the PDF changed")
	}

	// The download is a Word file with the edited text.
	res, err := http.Get(srv.URL + "/api/docs/" + conv.ID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	file, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if ct := res.Header.Get("Content-Type"); !strings.Contains(ct, "wordprocessingml") {
		t.Fatalf("content type = %q", ct)
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.Contains(cd, `attachment; filename="Form.docx"`) {
		t.Fatalf("content disposition = %q", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatalf("the download is not a zip: %v", err)
	}
	var xml string
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			xml = string(b)
		}
	}
	if !strings.Contains(xml, "Edited title") {
		t.Fatalf("document.xml = %s", xml)
	}
}

func TestDocumentsRefuseWhatTheyCannotDo(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	var up File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=Form.pdf", pdf.Sample(false), http.StatusCreated), &up)
	var conv File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/convert?to=docx", nil, http.StatusCreated), &conv)

	c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/convert?to=rtf", nil, http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/convert", nil, http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/1-gone.pdf/convert?to=docx", nil, http.StatusNotFound)
	c.call(http.MethodGet, "/api/docs/..%2f"+up.ID, nil, http.StatusBadRequest)
	c.call(http.MethodGet, "/api/docs/1-x.rtf", nil, http.StatusBadRequest)
	c.call(http.MethodGet, "/api/docs/1-gone.docx", nil, http.StatusNotFound)
	c.call(http.MethodDelete, "/api/docs/"+conv.ID, nil, http.StatusMethodNotAllowed)

	// A save needs a document that exists, a body that makes sense and valid blocks.
	good := document.Document{Blocks: []document.Block{{Kind: document.Paragraph, Runs: []document.Run{{Text: "x"}}}}}
	c.call(http.MethodPut, "/api/docs/1-gone.docx", good, http.StatusNotFound)
	c.call(http.MethodPut, "/api/docs/"+conv.ID, []byte("{nope"), http.StatusBadRequest)
	c.call(http.MethodPut, "/api/docs/"+conv.ID, document.Document{Blocks: []document.Block{{Kind: "script"}}}, http.StatusUnprocessableEntity)
	c.call(http.MethodPut, "/api/docs/"+conv.ID, document.Document{Blocks: []document.Block{{Kind: document.Image, Image: "../../x.png", Width: 1, Height: 1}}}, http.StatusUnprocessableEntity)
	c.call(http.MethodGet, "/api/docs/"+conv.ID+"/images/..%2f1.png", nil, http.StatusBadRequest)
	c.call(http.MethodGet, "/api/docs/"+conv.ID+"/images/99.png", nil, http.StatusNotFound)

	// A PDF with nothing to convert says so.
	var blank File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=Blank.pdf", blankPDF(), http.StatusCreated), &blank)
	if body := c.call(http.MethodPost, "/api/pdfs/"+blank.ID+"/convert?to=docx", nil, http.StatusUnprocessableEntity); !strings.Contains(string(body), "no text or picture") {
		t.Fatalf("error = %s", body)
	}
	var docs []File
	json.Unmarshal(c.call(http.MethodGet, "/api/docs", nil, http.StatusOK), &docs)
	if len(docs) != 1 {
		t.Fatalf("a failed conversion left a document: %+v", docs)
	}
}

// blankPDF is a one-page PDF that draws nothing but a gray square.
func blankPDF() []byte {
	var b bytes.Buffer
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Contents 4 0 R >>",
		"<< /Length 24 >>\nstream\n0.5 g 10 10 50 50 re f\nendstream",
	}
	b.WriteString("%PDF-1.4\n")
	var offsets []int
	for i, o := range objs {
		offsets = append(offsets, b.Len())
		b.WriteString(itoa(i+1) + " 0 obj\n" + o + "\nendobj\n")
	}
	xref := b.Len()
	b.WriteString("xref\n0 5\n0000000000 65535 f\r\n")
	for _, o := range offsets {
		b.WriteString(pad10(o) + " 00000 n\r\n")
	}
	b.WriteString("trailer\n<< /Size 5 /Root 1 0 R >>\nstartxref\n" + itoa(xref) + "\n%%EOF\n")
	return b.Bytes()
}

func itoa(n int) string { return strconv.Itoa(n) }

func pad10(n int) string { return fmt.Sprintf("%010d", n) }
