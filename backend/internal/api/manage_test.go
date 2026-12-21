package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

func TestRenameMovesAPDFAndItsHistory(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	original := pdf.Sample(false)
	var up File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=Form.pdf", original, http.StatusCreated), &up)
	stamp, _, _ := strings.Cut(up.ID, "-")

	var renamed File
	json.Unmarshal(c.call(http.MethodPatch, "/api/pdfs/"+up.ID, map[string]string{"name": "Annual report.pdf"}, http.StatusOK), &renamed)
	if renamed.ID != stamp+"-Annual-report.pdf" || renamed.Name != "Annual-report.pdf" || renamed.Size != int64(len(original)) {
		t.Fatalf("renamed = %+v", renamed)
	}

	// The file is under its new id only, with the same bytes and history.
	if got := c.call(http.MethodGet, "/api/pdfs/"+renamed.ID, nil, http.StatusOK); !bytes.Equal(got, original) {
		t.Fatal("the renamed PDF changed")
	}
	c.call(http.MethodGet, "/api/pdfs/"+up.ID, nil, http.StatusNotFound)
	var files []File
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &files)
	if len(files) != 1 || files[0].ID != renamed.ID {
		t.Fatalf("list = %+v", files)
	}
	var vers []HistoryVersion
	json.Unmarshal(c.call(http.MethodGet, "/api/pdfs/"+renamed.ID+"/history", nil, http.StatusOK), &vers)
	if len(vers) != 1 || vers[0].Kind != "upload" {
		t.Fatalf("history = %+v", vers)
	}
	if old, _ := store.List(context.Background(), historyPrefix(up.ID)); len(old) != 0 {
		t.Fatalf("the old history stayed: %+v", old)
	}

	// The same name again changes nothing.
	var same File
	json.Unmarshal(c.call(http.MethodPatch, "/api/pdfs/"+renamed.ID, map[string]string{"name": "Annual-report"}, http.StatusOK), &same)
	if same.ID != renamed.ID {
		t.Fatalf("same name = %+v", same)
	}
}

func TestRenameRefusesWhatItCannotDo(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	var up File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=Form.pdf", pdf.Sample(false), http.StatusCreated), &up)
	stamp, _, _ := strings.Cut(up.ID, "-")
	store.Put(context.Background(), stamp+"-Taken.pdf", pdf.Sample(false))

	tests := []struct {
		name string
		path string
		body any
		want int
	}{
		{"an empty name", "/api/pdfs/" + up.ID, map[string]string{"name": "  "}, http.StatusBadRequest},
		{"a name too long", "/api/pdfs/" + up.ID, map[string]string{"name": strings.Repeat("a", maxNameLength+1)}, http.StatusBadRequest},
		{"a body that is not JSON", "/api/pdfs/" + up.ID, []byte("{nope"), http.StatusBadRequest},
		{"a PDF that is gone", "/api/pdfs/1-gone.pdf", map[string]string{"name": "x"}, http.StatusNotFound},
		{"a name another file has", "/api/pdfs/" + up.ID, map[string]string{"name": "Taken"}, http.StatusConflict},
		{"a document that is gone", "/api/docs/1-gone.docx", map[string]string{"name": "x"}, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client{t, srv.URL}.call(http.MethodPatch, tt.path, tt.body, tt.want)
		})
	}
	c.call(http.MethodGet, "/api/pdfs/"+up.ID, nil, http.StatusOK) // still there after every refusal
}

func TestRenameAndDeleteADocument(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}

	var up File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=Form.pdf", pdf.Sample(false), http.StatusCreated), &up)
	var conv File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/convert?to=docx", nil, http.StatusCreated), &conv)
	picture := []byte("png bytes")
	store.Put(context.Background(), docImageKey(conv.ID, "1.png"), picture)
	stamp, _, _ := strings.Cut(conv.ID, "-")

	// A new name keeps the format; the text and the pictures move.
	var renamed File
	json.Unmarshal(c.call(http.MethodPatch, "/api/docs/"+conv.ID, map[string]string{"name": "Meeting notes"}, http.StatusOK), &renamed)
	if renamed.ID != stamp+"-Meeting-notes.docx" || renamed.Name != "Meeting-notes.docx" {
		t.Fatalf("renamed = %+v", renamed)
	}
	c.call(http.MethodGet, "/api/docs/"+renamed.ID, nil, http.StatusOK)
	if got := c.call(http.MethodGet, "/api/docs/"+renamed.ID+"/images/1.png", nil, http.StatusOK); !bytes.Equal(got, picture) {
		t.Fatal("the picture did not move")
	}
	c.call(http.MethodGet, "/api/docs/"+conv.ID, nil, http.StatusNotFound)
	if old, _ := store.List(context.Background(), docImageKey(conv.ID, "")); len(old) != 0 {
		t.Fatalf("the old pictures stayed: %+v", old)
	}

	// Deleting takes the document and its pictures, and leaves the PDF.
	c.call(http.MethodDelete, "/api/docs/"+renamed.ID, nil, http.StatusNoContent)
	c.call(http.MethodGet, "/api/docs/"+renamed.ID, nil, http.StatusNotFound)
	var docs []File
	json.Unmarshal(c.call(http.MethodGet, "/api/docs", nil, http.StatusOK), &docs)
	if len(docs) != 0 {
		t.Fatalf("docs = %+v", docs)
	}
	if left, _ := store.List(context.Background(), "docs/"); len(left) != 0 {
		t.Fatalf("left behind: %+v", left)
	}
	c.call(http.MethodGet, "/api/pdfs/"+up.ID, nil, http.StatusOK)
}
