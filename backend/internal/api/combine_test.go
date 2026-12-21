package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

func TestCombineMakesANewPDFAndLeavesTheOthers(t *testing.T) {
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
	parts := func(id string) string {
		var res struct{ Parts []pdf.Part }
		json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+id+"/pages", nil, http.StatusOK), &res)
		var n []string
		for _, p := range res.Parts {
			n = append(n, p.Name)
		}
		return strings.Join(n, ",")
	}
	one, two, three := pagesFixture(1), pagesFixture(2), pagesFixture(3)
	a, b, d := upload("a.pdf", one), upload("b.pdf", two), upload("d.pdf", three)
	time.Sleep(2 * time.Millisecond)

	// The first PDF, then the others in the order given.
	var made File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/combine", map[string][]string{"sources": {d.ID, b.ID}}, http.StatusCreated), &made)
	if made.Name != "a-merged.pdf" || made.Size == 0 {
		t.Fatalf("made = %+v", made)
	}
	if got := parts(made.ID); got != "a.pdf,d.pdf,b.pdf" {
		t.Fatalf("parts = %s", got)
	}
	var res struct{ Pages []pdf.Page }
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+made.ID+"/pages", nil, http.StatusOK), &res)
	if len(res.Pages) != 6 {
		t.Fatalf("the new PDF has %d pages, want 6", len(res.Pages))
	}
	if vers := c.history(made.ID); len(vers) != 1 || vers[0].Kind != "upload" {
		t.Fatalf("history = %s", kinds(vers))
	}

	// None of the PDFs that went in changed.
	for id, want := range map[string][]byte{a.ID: one, b.ID: two, d.ID: three} {
		if got := c.call(http.MethodGet, "/api/pdfs/"+id, nil, http.StatusOK); !bytes.Equal(got, want) {
			t.Fatalf("%s changed", id)
		}
		if vers := c.history(id); len(vers) != 1 {
			t.Fatalf("history of %s changed: %s", id, kinds(vers))
		}
	}
}

func TestCombineRefusesWhatItCannotDo(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	var a, b File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=a.pdf", pagesFixture(1), http.StatusCreated), &a)
	time.Sleep(2 * time.Millisecond)
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=b.pdf", pagesFixture(1), http.StatusCreated), &b)

	sources := func(ids ...string) map[string][]string { return map[string][]string{"sources": ids} }
	body := c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/combine", sources(), http.StatusBadRequest)
	if !strings.Contains(string(body), "at least one") {
		t.Fatalf("error = %s", body)
	}
	tooMany := make([]string, maxCombine+1)
	for i := range tooMany {
		tooMany[i] = b.ID
	}
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/combine", sources(tooMany...), http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/combine", sources("..%2Fsecret"), http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/combine", []byte("{nope"), http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/"+a.ID+"/combine", sources(b.ID, "1-gone.pdf"), http.StatusNotFound)
	c.call(http.MethodPost, "/api/pdfs/9-gone.pdf/combine", sources(b.ID), http.StatusNotFound)
	c.call(http.MethodGet, "/api/pdfs/"+a.ID+"/combine", nil, http.StatusMethodNotAllowed)

	// None of those made a file.
	var list []File
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &list)
	if len(list) != 2 {
		t.Fatalf("a refused combine left files behind: %d files", len(list))
	}
}
