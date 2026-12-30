package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// A protected PDF can't be read, but it is still the caller's file.
func TestAProtectedPDFIsStillTheCallersFile(t *testing.T) {
	store := testStore(t)
	s := New(store, "", signIn(t))
	c := as(t, s, "lee-protected")
	locked := bytes.Replace(pdf.Sample(false), []byte("/Root 1 0 R"), []byte("/Root 1 0 R /Encrypt << >>"), 1)
	if err := storage.PerOwner(store).Put(storage.WithOwner(t.Context(), "lee-protected"), "1-locked.pdf", locked); err != nil {
		t.Fatal(err)
	}

	if body := c.call("GET", "/api/pdfs/1-locked.pdf/pages", nil, http.StatusLocked); !strings.Contains(string(body), pdf.ErrEncrypted.Error()) {
		t.Errorf("pages = %s", body)
	}
	if got := c.call("GET", "/api/pdfs/1-locked.pdf?download=1", nil, http.StatusOK); !bytes.Equal(got, locked) {
		t.Error("the download is not the stored file")
	}
	var renamed File
	if err := json.Unmarshal(c.call("PATCH", "/api/pdfs/1-locked.pdf", map[string]string{"name": "vault"}, http.StatusOK), &renamed); err != nil || renamed.Name != "vault.pdf" {
		t.Fatalf("renamed = %+v, %v", renamed, err)
	}
	c.call("DELETE", "/api/pdfs/"+renamed.ID, nil, http.StatusNoContent)
	c.call("GET", "/api/pdfs/"+renamed.ID, nil, http.StatusNotFound)

	// Uploading one is still refused.
	c.call("POST", "/api/pdfs?name=locked.pdf", locked, http.StatusUnprocessableEntity)

	srv := httptest.NewServer(s)
	defer srv.Close()
	asGuest(t, srv.URL, "GET", "/api/pdfs/1-locked.pdf/pages", nil, map[string][]byte{"1-locked.pdf": locked}, http.StatusLocked)
}
