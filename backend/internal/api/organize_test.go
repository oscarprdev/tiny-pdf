package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tinypdf/internal/pdf"
)

// sizedPDF has pages that can be told apart by their width: 101, 102, ...
func sizedPDF(n int) []byte {
	data := pagesFixture(n)
	for i := range n {
		box := fmt.Sprintf("/MediaBox [0 0 %d 200]", 101+i)
		data = bytes.Replace(data, []byte("/MediaBox [0 0 200 200]"), []byte(box), 1)
	}
	return data // the boxes are as long as the one they replace, so the offsets hold
}

// unindexed is a PDF of the objects, numbered from 1, without a cross-reference
// table, which the server then builds itself.
func unindexed(objs ...string) []byte {
	var b strings.Builder
	b.WriteString("%PDF-1.7\n")
	for i, o := range objs {
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	return []byte(b.String())
}

// sizes are the shown pages of a PDF, as "width x height".
func sizes(t *testing.T, data []byte) string {
	t.Helper()
	d, err := pdf.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	pages, _ := d.Pages(nil)
	var out []string
	for _, p := range pages {
		out = append(out, fmt.Sprintf("%.0fx%.0f", p.Width, p.Height))
	}
	return strings.Join(out, " ")
}

type pageWanted struct {
	Page   int `json:"page"`
	Rotate int `json:"rotate,omitempty"`
}

func wanted(pages ...pageWanted) map[string]any { return map[string]any{"pages": pages} }

func TestOrganizeMakesANewPDF(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "ana-organize")
	var src File
	json.Unmarshal(c.call("POST", "/api/pdfs?name=report.pdf", sizedPDF(3), http.StatusCreated), &src)
	before := c.call("GET", "/api/pdfs/"+src.ID, nil, http.StatusOK)

	// Reordered, one left out, one twice and turned.
	out := c.tool(src.ID, "organize", wanted(pageWanted{Page: 3}, pageWanted{Page: 1, Rotate: 90}, pageWanted{Page: 3}), http.StatusCreated)
	if len(out.Files) != 1 || out.Files[0].Name != "report-organized.pdf" {
		t.Fatalf("files = %+v", out.Files)
	}
	if got := sizes(t, c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK)); got != "103x200 200x101 103x200" {
		t.Errorf("pages = %s", got)
	}
	if got := kinds(c.history(out.Files[0].ID)); got != "upload" {
		t.Errorf("history = %s", got)
	}
	if after := c.call("GET", "/api/pdfs/"+src.ID, nil, http.StatusOK); !bytes.Equal(before, after) || kinds(c.history(src.ID)) != "upload" {
		t.Error("the original changed")
	}
}

func TestOrganizeSaysWhatItCannotDo(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "ben-organize")
	var src, long, unreadable, heavy File
	json.Unmarshal(c.call("POST", "/api/pdfs?name=a.pdf", sizedPDF(3), http.StatusCreated), &src)
	json.Unmarshal(c.call("POST", "/api/pdfs?name=long.pdf", pagesFixture(maxOrganize+1), http.StatusCreated), &long)
	// The content of its first page is packed in a way the server can't unpack.
	json.Unmarshal(c.call("POST", "/api/pdfs?name=unreadable.pdf", unindexed(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"<< /Filter /LZWDecode /Length 2 >>\nstream\nxx\nendstream",
	), http.StatusCreated), &unreadable)
	// Its page has a note of 1 MB, which every copy of the page writes out again.
	json.Unmarshal(c.call("POST", "/api/pdfs?name=heavy.pdf", unindexed(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [<< /Subtype /Text /Rect [0 0 1 1] /Contents ("+strings.Repeat("a", 1<<20)+") >>] >>",
	), http.StatusCreated), &heavy)

	many := make([]pageWanted, maxOrganize+1)
	for i := range many {
		many[i] = pageWanted{Page: 1}
	}
	tests := []struct {
		name, id string
		body     any
		status   int
		msg      string
	}{
		{"nothing said", src.ID, nil, http.StatusUnprocessableEntity, "Keep at least one page."},
		{"no pages", src.ID, wanted(), http.StatusUnprocessableEntity, "Keep at least one page."},
		{"page zero", src.ID, wanted(pageWanted{}), http.StatusUnprocessableEntity, "has 3 pages, so there is no page 0"},
		{"past the end", src.ID, wanted(pageWanted{Page: 4}), http.StatusUnprocessableEntity, "there is no page 4"},
		{"half a turn and a bit", src.ID, wanted(pageWanted{Page: 1, Rotate: 45}), http.StatusUnprocessableEntity, "steps of 90°"},
		{"nothing changes", src.ID, wanted(pageWanted{Page: 1}, pageWanted{Page: 2}, pageWanted{Page: 3}), http.StatusUnprocessableEntity, "Nothing would change"},
		{"too many pages asked for", src.ID, wanted(many...), http.StatusUnprocessableEntity, "up to 500"},
		{"too many pages to read", long.ID, wanted(pageWanted{Page: 1}), http.StatusUnprocessableEntity, "501 pages"},
		{"a page that can't be read", unreadable.ID, wanted(pageWanted{Page: 1}), http.StatusUnprocessableEntity, "Part of this PDF can’t be read, so pages can’t be left out of it."},
		{"too much to copy", heavy.ID, wanted(many[:100]...), http.StatusUnprocessableEntity, "That’s too much to copy. Keep fewer pages or copies."},
		{"an unknown option", src.ID, []byte(`{"order": [1]}`), http.StatusBadRequest, "invalid options"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := client{t, c.url}
			body := client.call("POST", "/api/pdfs/"+tt.id+"/tools/organize", tt.body, tt.status)
			if !strings.Contains(string(body), tt.msg) {
				t.Errorf("answer = %s, want %q", body, tt.msg)
			}
		})
	}
	var list []File
	json.Unmarshal(c.call("GET", "/api/pdfs", nil, http.StatusOK), &list)
	if len(list) != 4 {
		t.Errorf("files = %+v", list)
	}
}

func TestOrganizeKeepsWithinTheSizeOfAPDF(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "eve-organize")
	id := uploaded(t, c)
	old := maxPDFSize
	maxPDFSize = len(pdf.Sample(false))
	defer func() { maxPDFSize = old }()
	c.tool(id, "organize", wanted(pageWanted{Page: 1}, pageWanted{Page: 1}, pageWanted{Page: 1}), http.StatusRequestEntityTooLarge)
}

func TestGuestsCanOrganize(t *testing.T) {
	srv := httptest.NewServer(New(testStore(t), "", signIn(t)))
	defer srv.Close()
	const id = "1-a.pdf"
	const path = "/api/pdfs/" + id + "/tools/organize"
	files := map[string][]byte{id: sizedPDF(2)}

	body, _ := json.Marshal(wanted(pageWanted{Page: 2, Rotate: 270}))
	out := asGuest(t, srv.URL, "POST", path, body, files, http.StatusOK)
	made := only(t, out.files, "-a-organized.pdf")
	if got := sizes(t, out.files[made]); got != "200x102" {
		t.Errorf("pages = %s", got)
	}
	if _, changed := out.files[id]; changed || len(out.deleted) > 0 {
		t.Error("the original changed")
	}
	guestTool(t, srv.URL, "organize", path, files, http.StatusUnprocessableEntity) // asks for nothing
	// The limit of pages holds for guests too.
	asGuest(t, srv.URL, "POST", path, body, map[string][]byte{id: pagesFixture(maxOrganize + 1)}, http.StatusUnprocessableEntity)

	var health struct {
		Tools map[string]struct{ Guests, Available bool }
	}
	c := client{t, srv.URL}
	json.Unmarshal(c.call("GET", "/api/health", nil, http.StatusOK), &health)
	if got := health.Tools["organize"]; !got.Guests || !got.Available {
		t.Errorf("health = %+v", got)
	}
}
