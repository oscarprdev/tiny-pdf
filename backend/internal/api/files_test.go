package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// converted asks for the stored PDF id as another format, and gives the file.
func (c client) converted(id, to string) File {
	c.t.Helper()
	var out toolAnswer
	json.Unmarshal(c.call("POST", "/api/pdfs/"+id+"/convert?to="+to, nil, http.StatusCreated), &out)
	if len(out.Files) != 1 {
		c.t.Fatalf("files = %+v", out.Files)
	}
	return out.Files[0]
}

func (c client) madeFiles() []File {
	c.t.Helper()
	var list []File
	json.Unmarshal(c.call("GET", "/api/files", nil, http.StatusOK), &list)
	return list
}

func TestAConvertedFileIsKeptNextToThePDF(t *testing.T) {
	s := New(testStore(t), "", signIn(t))
	user := fmt.Sprintf("kim-files-%d", time.Now().UnixNano())
	c := as(t, s, user)
	id := uploaded(t, c)
	before := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK)

	first := c.converted(id, "html")
	time.Sleep(2 * time.Millisecond)
	second := c.converted(id, "html")
	if first.Name != "a.html" || !validFile.MatchString(first.ID) {
		t.Fatalf("file = %+v", first)
	}
	if list := c.madeFiles(); len(list) != 2 || list[0].ID != second.ID || list[1].Size != first.Size {
		t.Fatalf("list = %+v", list)
	}
	if after := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK); !bytes.Equal(before, after) || files(c) != 1 {
		t.Error("the PDFs changed")
	}

	// It is sent as what it is, and never to be shown by the browser.
	res, err := http.Get(c.url + "/api/files/" + first.ID)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if int64(len(page)) != first.Size || !strings.Contains(string(page), "Tiny PDF sample form") {
		t.Errorf("page = %.300s", page)
	}
	for name, want := range map[string]string{
		"Content-Type": "text/html; charset=utf-8", "Content-Disposition": `attachment; filename="a.html"`,
		"X-Content-Type-Options": "nosniff", "Cache-Control": "no-store",
	} {
		if got := res.Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}

	var renamed File
	json.Unmarshal(c.call("PATCH", "/api/files/"+first.ID, map[string]string{"name": "My page.html"}, http.StatusOK), &renamed)
	if renamed.Name != "My-page.html" || !bytes.Equal(c.call("GET", "/api/files/"+renamed.ID, nil, http.StatusOK), page) {
		t.Errorf("renamed = %+v", renamed)
	}
	c.call("GET", "/api/files/"+first.ID, nil, http.StatusNotFound)
	c.call("PATCH", "/api/files/"+renamed.ID, map[string]string{"name": " "}, http.StatusBadRequest)
	c.call("PATCH", "/api/files/"+first.ID, map[string]string{"name": "x"}, http.StatusNotFound)
	stamp, _, _ := strings.Cut(renamed.ID, "-")
	taken := stamp + "-taken.html"
	if err := s.store.Put(storage.WithOwner(t.Context(), user), filesPrefix+taken, page); err != nil {
		t.Fatal(err)
	}
	c.call("PATCH", "/api/files/"+renamed.ID, map[string]string{"name": "taken"}, http.StatusConflict)

	c.call("DELETE", "/api/files/"+taken, nil, http.StatusNoContent)
	c.call("DELETE", "/api/files/"+renamed.ID, nil, http.StatusNoContent)
	c.call("DELETE", "/api/files/"+renamed.ID, nil, http.StatusNoContent)
	if list := c.madeFiles(); len(list) != 1 || list[0].ID != second.ID {
		t.Errorf("left = %+v", list)
	}
}

func TestConvertedFilesArePrivate(t *testing.T) {
	store := testStore(t)
	s := New(store, "", signIn(t))
	ana, ben := as(t, s, "ana-files"), as(t, s, "ben-files")
	f := ana.converted(uploaded(t, ana), "html")
	path := "/api/files/" + f.ID

	ben.call("GET", path, nil, http.StatusNotFound)
	ben.call("PATCH", path, map[string]string{"name": "mine"}, http.StatusNotFound)
	ben.call("DELETE", path, nil, http.StatusNoContent)
	ben.call("POST", path+"/save", nil, http.StatusForbidden)
	ana.call("GET", path, nil, http.StatusOK)

	for _, bad := range []string{"1-a.pdf", "1-a.exe", "a.html", "1-a.html.docx", "..%2F1-a.html", "1-a%20b.html"} {
		ana.call("GET", "/api/files/"+bad, nil, http.StatusBadRequest)
	}
	ana.call("POST", "/api/files", []byte("x"), http.StatusMethodNotAllowed)
	ana.call("PUT", path, []byte("x"), http.StatusMethodNotAllowed)
	ana.call("GET", path+"/save", nil, http.StatusMethodNotAllowed)

	srv := httptest.NewServer(s)
	defer srv.Close()
	out := client{t, srv.URL}
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		out.call(method, path, nil, http.StatusUnauthorized)
		asGuest(t, srv.URL, method, path, nil, map[string][]byte{"files/" + f.ID: []byte("x")}, http.StatusBadRequest)
	}
}

func TestAConvertedFileIsSavedToTheBucket(t *testing.T) {
	saver := &fakeSaver{files: map[string][]byte{}, types: map[string]string{}}
	c := as(t, New(testStore(t), "", signIn(t)).WithSaver(saver), "admin-files")
	f := c.converted(uploaded(t, c), "html")
	c.call("POST", "/api/files/"+f.ID+"/save", nil, http.StatusOK)
	if len(saver.files["a.html"]) == 0 || saver.types["a.html"] != "text/html; charset=utf-8" {
		t.Errorf("saved = %v", saver.types)
	}
	c.call("POST", "/api/files/"+f.ID+"/save", nil, http.StatusConflict)
	c.call("POST", "/api/files/"+f.ID+"/save?replace=1", nil, http.StatusOK)
}

func TestConvertedFilesCountForTheQuota(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)).WithQuota(int64(2*len(pdf.Sample(false))+100)), fmt.Sprintf("lea-files-%d", time.Now().UnixNano()))
	id := uploaded(t, c)
	c.call("POST", "/api/pdfs/"+id+"/convert?to=html", nil, http.StatusInsufficientStorage)
	if list := c.madeFiles(); len(list) != 0 {
		t.Errorf("stored = %+v", list)
	}
}

func TestAToolOnlyMakesTheKindItSays(t *testing.T) {
	tool := &Tool{Limits: ToolLimits{Files: 1, Output: 100}}
	for _, tt := range []struct {
		ext, data string
		ok        bool
	}{
		{"", "%PDF-1.7", true}, {"", "PK\x03\x04", false}, {"xlsx", "PK\x03\x04", true}, {"xlsx", "%PDF-1.7", false},
		{"png", "\x89PNG\r\n\x1a\n", true}, {"jpg", "\xff\xd8\xff\xe0", true}, {"html", "<!doctype html>\n", true}, {"html", "<script>", false}, {"exe", "MZ", false},
	} {
		if err := tool.checkResult(&ToolResult{Ext: tt.ext, Files: []NewFile{{"a", []byte(tt.data)}}}); (err == nil) != tt.ok {
			t.Errorf("%q as %q: %v", tt.data, tt.ext, err)
		}
	}
	if err := tool.checkResult(&ToolResult{Ext: "jpg", Files: []NewFile{{"a", bytes.Repeat([]byte("\xff\xd8\xff"), 50)}}}); err != native.ErrOutput {
		t.Errorf("too large: %v", err)
	}
}
