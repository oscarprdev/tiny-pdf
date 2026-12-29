package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

type client struct {
	t   *testing.T
	url string
}

func (c client) call(method, path string, body any, want int) []byte {
	c.t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		r = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		r = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, c.url+path, r)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		c.t.Fatalf("%s %s = %d %s", method, path, res.StatusCode, out)
	}
	return out
}

func (c client) history(id string) []HistoryVersion {
	c.t.Helper()
	var vers []HistoryVersion
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+id+"/history", nil, http.StatusOK), &vers)
	return vers
}

func (c client) changes(id, ver string) []Change {
	c.t.Helper()
	var ch []Change
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+id+"/history/"+ver+"/changes", nil, http.StatusOK), &ch)
	return ch
}

func kinds(vers []HistoryVersion) string {
	var k []string
	for _, v := range vers {
		k = append(k, v.Kind)
	}
	return strings.Join(k, ",")
}

func TestHistory(t *testing.T) {
	defer func(w time.Duration) { mergeWindow = w }(mergeWindow)
	mergeWindow = 0 // every save is its own version

	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	var f File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=form.pdf", pdf.Sample(false), http.StatusCreated), &f)
	if v := c.history(f.ID); len(v) != 1 || v[0].Kind != "upload" || !v[0].Current {
		t.Fatalf("after upload: %+v", v)
	}
	if ch := c.changes(f.ID, c.history(f.ID)[0].ID); len(ch) != 0 {
		t.Fatalf("upload has no changes: %+v", ch)
	}

	fill := func(v string) {
		time.Sleep(2 * time.Millisecond) // distinct version timestamps
		c.call(http.MethodPut, "/api/pdfs/"+f.ID+"/fields", map[string]string{"name": v}, http.StatusOK)
	}
	fill("Grace")
	fill("Linus")

	// Text: marking a selection adds no version, changing it does.
	var rendered struct{ Pages []pdf.Page }
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+f.ID+"/pages", nil, http.StatusOK), &rendered)
	op, _ := strconv.Atoi(regexp.MustCompile(`data-r="(\d+)"[^>]*>Tiny PDF sample form<`).FindStringSubmatch(rendered.Pages[0].SVG)[1])
	var e pdf.TextEdit
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+f.ID+"/text", pdf.TextRequest{Start: &pdf.TextPos{Run: op}, End: &pdf.TextPos{Run: op, Offset: 4}, Selected: "Tiny"}, http.StatusOK), &e)
	if got := kinds(c.history(f.ID)); got != "edit,edit,upload" {
		t.Fatalf("marking a selection should not add a version: %s", got)
	}
	time.Sleep(2 * time.Millisecond)
	c.call(http.MethodPost, "/api/pdfs/"+f.ID+"/text", pdf.TextRequest{Edit: e.ID, Text: "Small"}, http.StatusOK)

	vers := c.history(f.ID)
	if got := kinds(vers); got != "edit,edit,edit,upload" || !vers[0].Current || vers[1].Current {
		t.Fatalf("history = %+v", vers)
	}
	if ch := c.changes(f.ID, vers[0].ID); len(ch) != 1 || ch[0] != (Change{"text", "Page 1", "Tiny", "Small"}) {
		t.Fatalf("text change = %+v", ch)
	}
	if ch := c.changes(f.ID, vers[1].ID); len(ch) != 1 || ch[0] != (Change{"field", "name", "Grace", "Linus"}) {
		t.Fatalf("field change = %+v", ch)
	}

	// Old versions can be viewed and downloaded.
	upload := vers[3].ID
	if doc := c.call(http.MethodGet, "/api/pdfs/"+f.ID+"/history/"+upload+"?download=1", nil, http.StatusOK); !bytes.Equal(doc, pdf.Sample(false)) {
		t.Fatal("the upload version must be the uploaded bytes")
	}
	if p := c.call(http.MethodGet, "/api/pdfs/"+f.ID+"/history/"+upload+"/pages", nil, http.StatusOK); !strings.Contains(string(p), "Tiny PDF sample form") {
		t.Fatal("version pages not rendered")
	}

	// Restoring brings the upload back and records it, so it can be undone.
	time.Sleep(2 * time.Millisecond)
	c.call(http.MethodPost, "/api/pdfs/"+f.ID+"/history/"+upload+"/restore", nil, http.StatusOK)
	var fields []pdf.Field
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+f.ID+"/fields", nil, http.StatusOK), &fields)
	if fields[0].Value != "Ada Lovelace" {
		t.Fatalf("restore did not bring the old value back: %+v", fields[0])
	}
	vers = c.history(f.ID)
	if vers[0].Kind != "restore" || len(vers) != 5 {
		t.Fatalf("after restore: %s", kinds(vers))
	}
	ch := c.changes(f.ID, vers[0].ID)
	if len(ch) != 2 || ch[0] != (Change{"field", "name", "Linus", "Ada Lovelace"}) || ch[1] != (Change{"text", "Page 1", "Small", "Tiny"}) {
		t.Fatalf("restore changes = %+v", ch)
	}

	c.call(http.MethodGet, "/api/pdfs/"+f.ID+"/history/../x/changes", nil, http.StatusBadRequest)
	c.call(http.MethodGet, "/api/pdfs/"+f.ID+"/history/123-edit", nil, http.StatusNotFound)

	// Deleting the PDF deletes its history.
	c.call(http.MethodDelete, "/api/pdfs/"+f.ID, nil, http.StatusNoContent)
	if left, _ := store.List(context.Background(), ""); len(left) != 0 {
		t.Fatalf("left behind: %+v", left)
	}
}

func TestVersionsMadeInTheSameMillisecondStayInOrder(t *testing.T) {
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(store, "", nil)
	ctx := storage.WithOwner(context.Background(), "")
	now := time.Now()
	s.record(ctx, "1-a.pdf", nil, []byte("one"), "upload", now)
	s.record(ctx, "1-a.pdf", []byte("one"), []byte("two"), "edit", now)

	vers, err := s.versions(ctx, "1-a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(vers); got != "upload,edit" {
		t.Errorf("history = %q, want the upload then the edit", got)
	}
}

func TestHistoryMergesQuickEdits(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	// A file stored before history existed gets its old state as the base.
	store.Put(context.Background(), "1-old.pdf", pdf.Sample(true))
	for _, v := range []string{"a", "ab", "abc"} {
		c.call(http.MethodPut, "/api/pdfs/1-old.pdf/fields", map[string]string{"email": v}, http.StatusOK)
	}
	vers := c.history("1-old.pdf")
	if kinds(vers) != "edit,upload" {
		t.Fatalf("quick edits should merge into one version: %s", kinds(vers))
	}
	if ch := c.changes("1-old.pdf", vers[0].ID); len(ch) != 1 || ch[0].Before != "" || ch[0].After != "abc" {
		t.Fatalf("merged change = %+v", ch)
	}
}

// Moving a piece of a page is its own version, the page still renders, and
// a move of nothing, or to nowhere, saves nothing.
func TestCutMovesAPieceAndIsInTheHistory(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	var f File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=form.pdf", pdf.Sample(false), http.StatusCreated), &f)
	piece := pdf.PieceMove{Page: 0, X: 0.08, Y: 0.05, W: 0.6, H: 0.06}

	c.call(http.MethodPost, "/api/pdfs/"+f.ID+"/cut", piece, http.StatusOK) // not moved: no new version
	if got := kinds(c.history(f.ID)); got != "upload" {
		t.Fatalf("a move to nowhere changed the history: %s", got)
	}

	piece.DX, piece.DY = 0.1, 0.2
	time.Sleep(2 * time.Millisecond)
	c.call(http.MethodPost, "/api/pdfs/"+f.ID+"/cut", piece, http.StatusOK)
	vers := c.history(f.ID)
	if kinds(vers) != "cut,upload" || !vers[0].Current {
		t.Fatalf("history = %+v", vers)
	}
	if ch := c.changes(f.ID, vers[0].ID); len(ch) != 0 {
		t.Fatalf("changes = %+v", ch)
	}
	pages := string(c.call(http.MethodGet, "/api/pdfs/"+f.ID+"/pages", nil, http.StatusOK))
	if strings.Count(pages, "Tiny PDF sample form") != 2 {
		t.Fatal("the page should draw the piece again where it went")
	}

	c.call(http.MethodPost, "/api/pdfs/"+f.ID+"/cut", pdf.PieceMove{Page: 7, W: 0.5, H: 0.5, DX: 0.1}, http.StatusUnprocessableEntity)
	c.call(http.MethodPost, "/api/pdfs/"+f.ID+"/cut", []byte("nope"), http.StatusBadRequest)
}
