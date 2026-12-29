package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tinypdf/internal/auth"
	"tinypdf/internal/pdf"
	"tinypdf/internal/save"
	"tinypdf/internal/storage"
)

// fakeSaver keeps what is saved, and refuses a taken name like the bucket does.
type fakeSaver struct {
	files map[string][]byte
	types map[string]string
}

func (f *fakeSaver) Available() bool { return true }

func (f *fakeSaver) Save(_ context.Context, name, contentType string, data []byte, replace bool) error {
	if _, ok := f.files[name]; ok && !replace {
		return save.ErrExists
	}
	f.files[name], f.types[name] = data, contentType
	return nil
}

// adminVerifier lets everyone in as an admin, so no token is needed.
type adminVerifier struct{ auth.Open }

func (adminVerifier) Verify(context.Context, string) (*auth.Session, error) {
	return &auth.Session{Role: "admin"}, nil
}

func TestSaveCopiesAFileToTheBucket(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	saver := &fakeSaver{files: map[string][]byte{}, types: map[string]string{}}
	srv := httptest.NewServer(New(store, "", adminVerifier{}).WithSaver(saver))
	defer srv.Close()
	c := client{t, srv.URL}

	var me struct{ Save bool }
	json.Unmarshal(c.call(http.MethodGet, "/api/me", nil, http.StatusOK), &me)
	if !me.Save {
		t.Fatal("me does not say saving works")
	}

	original := pdf.Sample(false)
	var up File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=Form.pdf", original, http.StatusCreated), &up)

	// A PDF goes under its name, as it is.
	var saved struct{ Name string }
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/save", nil, http.StatusOK), &saved)
	if saved.Name != "Form.pdf" || !bytes.Equal(saver.files["Form.pdf"], original) || saver.types["Form.pdf"] != "application/pdf" {
		t.Fatalf("saved = %+v, files = %v", saved, saver.types)
	}

	// A taken name is refused until replacing is asked for.
	if body := c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/save", nil, http.StatusConflict); !strings.Contains(string(body), "already in your bucket") {
		t.Fatalf("conflict = %s", body)
	}
	c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/save?replace=1", nil, http.StatusOK)

	// A document goes as the file it downloads as.
	var conv File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/convert?to=docx", nil, http.StatusCreated), &conv)
	c.call(http.MethodPost, "/api/docs/"+conv.ID+"/save", nil, http.StatusOK)
	file := saver.files["Form.docx"]
	if _, err := zip.NewReader(bytes.NewReader(file), int64(len(file))); err != nil {
		t.Fatalf("the saved document is not a Word file: %v", err)
	}
	if !strings.Contains(saver.types["Form.docx"], "wordprocessingml") {
		t.Fatalf("content type = %q", saver.types["Form.docx"])
	}

	c.call(http.MethodPost, "/api/pdfs/1-gone.pdf/save", nil, http.StatusNotFound)
	c.call(http.MethodPost, "/api/docs/1-gone.docx/save", nil, http.StatusNotFound)
}

func TestSaveSaysWhenTheBucketIsNotSetUp(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", adminVerifier{}))
	defer srv.Close()
	c := client{t, srv.URL}

	var me struct{ Save bool }
	json.Unmarshal(c.call(http.MethodGet, "/api/me", nil, http.StatusOK), &me)
	if me.Save {
		t.Fatal("me says saving works")
	}
	var up File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=Form.pdf", pdf.Sample(false), http.StatusCreated), &up)
	c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/save", nil, http.StatusServiceUnavailable)
}
