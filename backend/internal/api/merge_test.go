package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

func TestMerge(t *testing.T) {
	defer func(w time.Duration) { mergeWindow = w }(mergeWindow)
	mergeWindow = 0

	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	upload := func(name string, data []byte) File {
		time.Sleep(2 * time.Millisecond) // distinct ids
		var f File
		json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name="+name, data, http.StatusCreated), &f)
		return f
	}
	pageCount := func(id string) int {
		var res struct{ Pages []pdf.Page }
		json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+id+"/pages", nil, http.StatusOK), &res)
		return len(res.Pages)
	}
	a, b := upload("a.pdf", pdf.Sample(false)), upload("b.pdf", pdf.Sample(true))

	// A stored file is added to the end and stays where it was.
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/merge?source="+b.ID, nil, http.StatusOK)
	if n := pageCount(a.ID); n != 2 {
		t.Fatalf("a has %d pages after adding b", n)
	}
	if n := pageCount(b.ID); n != 1 {
		t.Fatalf("b has %d pages, it should not change", n)
	}
	var files []File
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &files)
	if len(files) != 2 {
		t.Fatalf("list = %+v", files)
	}

	// A PDF sent in the body is added without being stored.
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/merge", pdf.Sample(false), http.StatusOK)
	if n := pageCount(a.ID); n != 3 {
		t.Fatalf("a has %d pages after adding a body", n)
	}
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &files)
	if len(files) != 2 {
		t.Fatalf("a body must not create a file: %+v", files)
	}

	// Every merge is a version that tells how many pages it added, and it
	// can be undone from the history.
	vers := c.history(a.ID)
	if kinds(vers) != "merge,merge,upload" {
		t.Fatalf("history = %s", kinds(vers))
	}
	ch := c.changes(a.ID, vers[0].ID)
	if len(ch) != 1 || ch[0].Kind != "pages" || ch[0].Before != "2 pages" || ch[0].After != "3 pages" {
		t.Fatalf("changes = %+v", ch)
	}
	if ch := c.changes(a.ID, vers[1].ID); len(ch) != 1 || ch[0].Before != "1 page" {
		t.Fatalf("changes = %+v", ch)
	}
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/history/"+vers[2].ID+"/restore", nil, http.StatusOK)
	if n := pageCount(a.ID); n != 1 {
		t.Fatalf("a has %d pages after restoring the upload", n)
	}

	// Mistakes get a clear answer.
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/merge", []byte("not a pdf"), http.StatusUnprocessableEntity)
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/merge?source=1-gone.pdf", nil, http.StatusNotFound)
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/merge?source=..%2Fsecret", nil, http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/9-gone.pdf/merge?source="+b.ID, nil, http.StatusNotFound)
	if out := string(c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/merge", []byte("nope"), http.StatusUnprocessableEntity)); !strings.Contains(out, "the PDF to add") {
		t.Fatalf("error does not say which file is wrong: %s", out)
	}
}

func TestMovingAndRemovingParts(t *testing.T) {
	defer func(w time.Duration) { mergeWindow = w }(mergeWindow)
	mergeWindow = 0

	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	var files []File
	for _, name := range []string{"a.pdf", "b.pdf", "c.pdf"} {
		time.Sleep(2 * time.Millisecond)
		var f File
		json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name="+name, pdf.Sample(false), http.StatusCreated), &f)
		files = append(files, f)
	}
	a := files[0]
	for _, f := range files[1:] {
		time.Sleep(2 * time.Millisecond)
		c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/merge?source="+f.ID, nil, http.StatusOK)
	}

	names := func() string {
		var res struct{ Parts []pdf.Part }
		json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+a.ID+"/pages", nil, http.StatusOK), &res)
		var n []string
		for _, p := range res.Parts {
			n = append(n, p.Name)
		}
		return strings.Join(n, ",")
	}
	if got := names(); got != "a.pdf,b.pdf,c.pdf" {
		t.Fatalf("parts = %s", got)
	}

	time.Sleep(2 * time.Millisecond)
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/parts/0/move?to=2", nil, http.StatusOK)
	if got := names(); got != "b.pdf,c.pdf,a.pdf" {
		t.Fatalf("after move = %s", got)
	}
	vers := c.history(a.ID)
	if vers[0].Kind != "move" {
		t.Fatalf("history = %s", kinds(vers))
	}
	if ch := c.changes(a.ID, vers[0].ID); len(ch) != 1 || ch[0].Kind != "order" ||
		ch[0].Before != "a.pdf, b.pdf, c.pdf" || ch[0].After != "b.pdf, c.pdf, a.pdf" {
		t.Fatalf("changes = %+v", ch)
	}

	time.Sleep(2 * time.Millisecond)
	c.call(http.MethodDelete, "/api/pdfs/"+a.ID+"/parts/1", nil, http.StatusOK)
	if got := names(); got != "b.pdf,a.pdf" {
		t.Fatalf("after remove = %s", got)
	}
	vers = c.history(a.ID)
	if vers[0].Kind != "remove" {
		t.Fatalf("history = %s", kinds(vers))
	}
	if ch := c.changes(a.ID, vers[0].ID); len(ch) != 1 || ch[0].Label != "Removed pages" || ch[0].Before != "3 pages" || ch[0].After != "2 pages" {
		t.Fatalf("changes = %+v", ch)
	}

	// The removal can be undone from the history.
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/history/"+vers[1].ID+"/restore", nil, http.StatusOK)
	if got := names(); got != "b.pdf,c.pdf,a.pdf" {
		t.Fatalf("after restore = %s", got)
	}

	// Nothing changes, and nothing is saved, when a PDF is moved onto itself.
	before := len(c.history(a.ID))
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/parts/1/move?to=1", nil, http.StatusOK)
	if len(c.history(a.ID)) != before {
		t.Fatal("a move onto itself should not create a version")
	}

	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/parts/0/move?to=9", nil, http.StatusUnprocessableEntity)
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/parts/0/move", nil, http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/parts/x/move?to=1", nil, http.StatusBadRequest)
	c.call(http.MethodDelete, "/api/pdfs/"+a.ID+"/parts/7", nil, http.StatusUnprocessableEntity)
	c.call(http.MethodGet, "/api/pdfs/"+a.ID+"/parts/0", nil, http.StatusMethodNotAllowed)
	c.call(http.MethodDelete, "/api/pdfs/"+files[1].ID+"/parts/0", nil, http.StatusUnprocessableEntity) // not merged

	for i := 0; i < 2; i++ {
		time.Sleep(2 * time.Millisecond)
		c.call(http.MethodDelete, "/api/pdfs/"+a.ID+"/parts/0", nil, http.StatusOK)
	}
	c.call(http.MethodDelete, "/api/pdfs/"+a.ID+"/parts/0", nil, http.StatusUnprocessableEntity) // the last one
}

func TestSplittingAPDF(t *testing.T) {
	defer func(w time.Duration) { mergeWindow = w }(mergeWindow)
	mergeWindow = 0

	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	var a, b File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=a.pdf", pdf.Sample(false), http.StatusCreated), &a)
	time.Sleep(2 * time.Millisecond)
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=b.pdf", pdf.Sample(true), http.StatusCreated), &b)
	time.Sleep(2 * time.Millisecond)
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/merge?source="+b.ID, nil, http.StatusOK)

	names := func() string {
		var res struct{ Parts []pdf.Part }
		json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+a.ID+"/pages", nil, http.StatusOK), &res)
		var n []string
		for _, p := range res.Parts {
			n = append(n, p.Name)
		}
		return strings.Join(n, ",")
	}
	// Every PDF here has one page, so there is nothing to split.
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/parts/0/split", nil, http.StatusUnprocessableEntity)
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/parts/x/split", nil, http.StatusBadRequest)
	c.call(http.MethodGet, "/api/pdfs/"+a.ID+"/parts/0/split", nil, http.StatusMethodNotAllowed)
	if got := names(); got != "a.pdf,b.pdf" {
		t.Fatalf("parts = %s", got)
	}

	// A PDF with several pages is split, and it shows in the history.
	var five File
	time.Sleep(2 * time.Millisecond)
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=five.pdf", pagesFixture(5), http.StatusCreated), &five)
	time.Sleep(2 * time.Millisecond)
	c.call(http.MethodPost, "/api/pdfs/"+five.ID+"/parts/0/split", nil, http.StatusOK)
	var res struct{ Parts []pdf.Part }
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+five.ID+"/pages", nil, http.StatusOK), &res)
	if len(res.Parts) != 5 || res.Parts[2].Name != "five.pdf · page 3" {
		t.Fatalf("parts = %+v", res.Parts)
	}
	vers := c.history(five.ID)
	if vers[0].Kind != "split" {
		t.Fatalf("history = %s", kinds(vers))
	}
	if ch := c.changes(five.ID, vers[0].ID); len(ch) != 1 || ch[0].Before != "1 PDF" || ch[0].After != "5 PDFs" {
		t.Fatalf("changes = %+v", ch)
	}
}

// pagesFixture is a PDF of n blank pages.
func pagesFixture(n int) []byte {
	var kids []string
	objs := []string{"", ""}
	for i := 0; i < n; i++ {
		objs = append(objs, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>")
		kids = append(kids, strconv.Itoa(len(objs))+" 0 R")
	}
	objs[0] = "<< /Type /Catalog /Pages 2 0 R >>"
	objs[1] = "<< /Type /Pages /Kids [" + strings.Join(kids, " ") + "] /Count " + strconv.Itoa(n) + " >>"
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		b.WriteString(strconv.Itoa(i+1) + " 0 obj\n" + o + "\nendobj\n")
	}
	xref := b.Len()
	b.WriteString("xref\n0 " + strconv.Itoa(len(objs)+1) + "\n0000000000 65535 f\r\n")
	for _, o := range offsets {
		b.WriteString(fmt.Sprintf("%010d 00000 n\r\n", o))
	}
	b.WriteString("trailer\n<< /Size " + strconv.Itoa(len(objs)+1) + " /Root 1 0 R >>\nstartxref\n" + strconv.Itoa(xref) + "\n%%EOF\n")
	return b.Bytes()
}

// The same file sent twice in a row is stored once.
func TestUploadingTheSameFileTwiceStoresItOnce(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	upload := func(name string) File {
		var f File
		json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name="+name, pdf.Sample(false), http.StatusCreated), &f)
		return f
	}
	list := func() []File {
		var files []File
		json.Unmarshal(c.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &files)
		return files
	}

	first := upload("form.pdf")
	if again := upload("form.pdf"); again.ID != first.ID || len(list()) != 1 {
		t.Fatalf("second upload = %+v, list = %+v", again, list())
	}
	time.Sleep(2 * time.Millisecond)
	if other := upload("other.pdf"); other.ID == first.ID || len(list()) != 2 {
		t.Fatalf("another name is another file: %+v", list())
	}

	// After deleting it, the same file can be uploaded again.
	c.call(http.MethodDelete, "/api/pdfs/"+first.ID, nil, http.StatusNoContent)
	time.Sleep(2 * time.Millisecond)
	if back := upload("form.pdf"); back.ID == first.ID || len(list()) != 2 {
		t.Fatalf("re-upload after delete = %+v", back)
	}
}
