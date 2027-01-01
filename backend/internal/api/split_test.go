package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

func TestParseRanges(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		mode    string
		total   int
		want    []pageRange
		wantErr string
	}{
		{"ranges and single pages", "1-3, 5, 7-9", "ranges", 10, []pageRange{{1, 3}, {5, 5}, {7, 9}}, ""},
		{"spaces, dashes and a trailing comma", " 2 – 4 ,6, ", "ranges", 6, []pageRange{{2, 4}, {6, 6}}, ""},
		{"the same page in two ranges", "1-2, 2-3", "ranges", 4, []pageRange{{1, 2}, {2, 3}}, ""},
		{"every page", "", "pages", 3, []pageRange{{1, 1}, {2, 2}, {3, 3}}, ""},
		{"nothing typed", " , ", "ranges", 5, nil, "Enter the pages"},
		{"not a number", "1-3, x", "ranges", 5, nil, "“x” isn’t a page"},
		{"a half range", "3-", "ranges", 5, nil, "“3-” isn’t a page"},
		{"page zero", "0-2", "ranges", 5, nil, "start at 1"},
		{"backwards", "4-2", "ranges", 5, nil, "“4-2” runs backwards. Write it as 2-4"},
		{"past the end", "3-9", "ranges", 5, nil, "has 5 pages"},
		{"the whole PDF", "1-5", "ranges", 5, nil, "whole PDF"},
		{"one page only", "", "pages", 1, nil, "single page"},
		{"an unknown mode", "1", "halves", 5, nil, "Choose how to split"},
		{"too many PDFs", "", "pages", maxSplitFiles + 1, nil, "Up to 100"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := splitRanges(tt.mode, tt.text, tt.total)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want one with %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestSplitMakesNewPDFsAndLeavesTheOriginal(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	original := pagesFixture(5)
	var five File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=five.pdf", original, http.StatusCreated), &five)
	time.Sleep(2 * time.Millisecond)

	names := func(files []File) string {
		var n []string
		for _, f := range files {
			n = append(n, f.Name)
		}
		return strings.Join(n, ",")
	}
	pageCount := func(id string) int {
		var res struct{ Pages []json.RawMessage }
		json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+id+"/pages", nil, http.StatusOK), &res)
		return len(res.Pages)
	}

	// A range for each PDF, in the order asked for.
	var made []File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+five.ID+"/split", map[string]string{"mode": "ranges", "ranges": "4, 1-2"}, http.StatusCreated), &made)
	if names(made) != "five-page-4.pdf,five-pages-1-2.pdf" || pageCount(made[0].ID) != 1 || pageCount(made[1].ID) != 2 {
		t.Fatalf("made = %+v", made)
	}
	if made[0].Size == 0 || made[1].Size == 0 {
		t.Fatalf("sizes = %+v", made)
	}

	// Each is a PDF of its own, with a history that starts at its creation.
	if vers := c.history(made[1].ID); len(vers) != 1 || vers[0].Kind != "upload" {
		t.Fatalf("history = %s", kinds(vers))
	}
	if got := c.call(http.MethodGet, "/api/pdfs/"+five.ID, nil, http.StatusOK); !bytes.Equal(got, original) {
		t.Fatal("the original changed")
	}
	if vers := c.history(five.ID); len(vers) != 1 {
		t.Fatalf("the original's history changed: %s", kinds(vers))
	}

	// Every page: one PDF each, and a list that shows the newest first reads in page order.
	time.Sleep(2 * time.Millisecond)
	made = nil
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+five.ID+"/split", map[string]string{"mode": "pages"}, http.StatusCreated), &made)
	if names(made) != "five-page-1.pdf,five-page-2.pdf,five-page-3.pdf,five-page-4.pdf,five-page-5.pdf" {
		t.Fatalf("made = %s", names(made))
	}
	var list []File
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &list)
	if len(list) != 8 || names(list[:5]) != names(made) {
		t.Fatalf("list = %s", names(list))
	}
}

func TestSplitRefusesWhatItCannotDo(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	var five, one, many File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=five.pdf", pagesFixture(5), http.StatusCreated), &five)
	time.Sleep(2 * time.Millisecond)
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=one.pdf", pagesFixture(1), http.StatusCreated), &one)
	time.Sleep(2 * time.Millisecond)
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=many.pdf", pagesFixture(maxSplitFiles+1), http.StatusCreated), &many)

	ranges := func(text string) map[string]string { return map[string]string{"mode": "ranges", "ranges": text} }
	body := c.call(http.MethodPost, "/api/pdfs/"+five.ID+"/split", ranges("3-9"), http.StatusBadRequest)
	if !strings.Contains(string(body), "has 5 pages") {
		t.Fatalf("error = %s", body)
	}
	c.call(http.MethodPost, "/api/pdfs/"+five.ID+"/split", ranges(""), http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/"+five.ID+"/split", ranges("1-5"), http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/"+five.ID+"/split", map[string]string{"mode": "halves"}, http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/"+five.ID+"/split", []byte("{nope"), http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/"+one.ID+"/split", map[string]string{"mode": "pages"}, http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/"+many.ID+"/split", map[string]string{"mode": "pages"}, http.StatusBadRequest)
	c.call(http.MethodPost, "/api/pdfs/1-gone.pdf/split", map[string]string{"mode": "pages"}, http.StatusNotFound)
	c.call(http.MethodGet, "/api/pdfs/"+five.ID+"/split", nil, http.StatusMethodNotAllowed)

	// None of those made a file.
	var list []File
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &list)
	if len(list) != 3 {
		t.Fatalf("a refused split left files behind: %d files", len(list))
	}
}

func TestSplitTakesPagesOfEncodedPDFs(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()

	for name, fixture := range map[string][]byte{
		"ascii85.pdf":  filteredFixture("/ASCII85Decode", "9jqo^~>"),
		"asciihex.pdf": filteredFixture("/ASCIIHexDecode", "6e0a>"),
	} {
		t.Run(name, func(t *testing.T) {
			c := client{t, srv.URL}
			first, err := pdf.Open(fixture)
			if err != nil {
				t.Fatal(err)
			}
			other, err := pdf.Open(pagesFixture(1))
			if err != nil {
				t.Fatal(err)
			}
			merged, err := first.Merge(other, "a.pdf", "b.pdf")
			if err != nil {
				t.Fatal(err)
			}
			var file File
			json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name="+name, merged, http.StatusCreated), &file)
			c.call(http.MethodPost, "/api/pdfs/"+file.ID+"/split", map[string]string{"mode": "ranges", "ranges": "1"}, http.StatusCreated)
		})
	}
}

// A page that cannot be read stops anything that would leave pages out, and
// nothing is stored.
func TestTakingPagesFromAnUnreadablePDFStoresNothing(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	first, err := pdf.Open(unreadableFixture())
	if err != nil {
		t.Fatal(err)
	}
	other, err := pdf.Open(pagesFixture(1))
	if err != nil {
		t.Fatal(err)
	}
	merged, err := first.Merge(other, "a.pdf", "b.pdf")
	if err != nil {
		t.Fatal(err)
	}
	var file File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=m.pdf", merged, http.StatusCreated), &file)

	tests := []struct {
		name, method, path string
		body               any
	}{
		{"split", http.MethodPost, "/split", map[string]string{"mode": "ranges", "ranges": "1"}},
		{"remove a part", http.MethodDelete, "/parts/1", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := c.call(tt.method, "/api/pdfs/"+file.ID+tt.path, tt.body, http.StatusUnprocessableEntity)
			if !strings.Contains(string(body), "can’t be read") {
				t.Errorf("error = %s", body)
			}
			if got := c.call(http.MethodGet, "/api/pdfs/"+file.ID, nil, http.StatusOK); !bytes.Equal(got, merged) {
				t.Error("the file changed")
			}
			if vers := c.history(file.ID); len(vers) != 1 {
				t.Errorf("history = %s", kinds(vers))
			}
			var list []File
			json.Unmarshal(c.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &list)
			if len(list) != 1 {
				t.Errorf("%d files, want 1", len(list))
			}
		})
	}
}

// unreadableFixture is a one page PDF whose content uses a filter the engine
// does not decode.
func unreadableFixture() []byte { return filteredFixture("/LZWDecode", "xx") }

// filteredFixture is a one page PDF with its content packed as filter says.
func filteredFixture(filter, data string) []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R >>",
		fmt.Sprintf("<< /Filter %s /Length %d >>\nstream\n%s\nendstream", filter, len(data), data),
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f\r\n", len(objs)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n\r\n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}
