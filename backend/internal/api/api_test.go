package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

func TestAPIFlow(t *testing.T) {
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(store, ""))
	defer srv.Close()

	call := func(method, path string, body []byte, want int) []byte {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s = %d %s", method, path, res.StatusCode, out)
		}
		return out
	}

	call(http.MethodPost, "/api/pdfs?name=junk.pdf", []byte("not a pdf"), http.StatusUnprocessableEntity)

	var f File
	json.Unmarshal(call(http.MethodPost, "/api/pdfs?name=My%20Form.pdf", pdf.Sample(true), http.StatusCreated), &f)
	if f.Name != "My-Form.pdf" {
		t.Fatalf("uploaded = %+v", f)
	}

	var files []File
	json.Unmarshal(call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &files)
	if len(files) != 1 || files[0].ID != f.ID {
		t.Fatalf("list = %+v", files)
	}

	var fields []pdf.Field
	body, _ := json.Marshal(map[string]string{"name": "Linus", "plan": "pro"})
	json.Unmarshal(call(http.MethodPut, "/api/pdfs/"+f.ID+"/fields", body, http.StatusOK), &fields)
	if fields[0].Value != "Linus" {
		t.Fatalf("fields after fill = %+v", fields)
	}

	json.Unmarshal(call(http.MethodGet, "/api/pdfs/"+f.ID+"/fields", nil, http.StatusOK), &fields)
	if fields[0].Value != "Linus" || fields[4].Value != "pro" {
		t.Fatalf("fields not persisted: %+v", fields)
	}

	doc := call(http.MethodGet, "/api/pdfs/"+f.ID+"?download=1", nil, http.StatusOK)
	if !strings.HasPrefix(string(doc), "%PDF-") {
		t.Fatal("download is not a PDF")
	}

	call(http.MethodGet, "/api/pdfs/..%2Fsecret/fields", nil, http.StatusBadRequest)
	call(http.MethodDelete, "/api/pdfs/"+f.ID, nil, http.StatusNoContent)
	call(http.MethodGet, "/api/pdfs/"+f.ID, nil, http.StatusNotFound)
}
