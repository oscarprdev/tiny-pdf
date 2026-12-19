package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	srv := httptest.NewServer(New(store, ""))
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
	srv := httptest.NewServer(New(store, ""))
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
