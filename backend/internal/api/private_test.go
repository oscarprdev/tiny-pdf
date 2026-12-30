package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"tinypdf/internal/storage"
)

// privateRoutes uploads a PDF with a picture as token, converts it and gives
// the addresses that answer with what is in those files.
func privateRoutes(t *testing.T, s http.Handler, store storage.Storage, token string) []string {
	t.Helper()
	c := as(t, s, token)
	var file, doc File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=Photo.pdf", picturePDF(), http.StatusCreated), &file)
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+file.ID+"/convert?to=docx", nil, http.StatusCreated), &doc)
	picture := storage.WithOwner(context.Background(), token)
	if err := storage.PerOwner(store).Put(picture, docImageKey(doc.ID, "9.png"), []byte("png")); err != nil {
		t.Fatal(err)
	}
	version := c.history(file.ID)[0].ID
	made := c.converted(file.ID, "html")
	p, d := "/api/pdfs/"+file.ID, "/api/docs/"+doc.ID
	v := p + "/history/" + version
	return []string{
		"/api/pdfs", p, p + "?download=1", p + "/fields", p + "/pages", p + "/images/5",
		p + "/history", v, v + "/pages", v + "/images/5", v + "/changes",
		"/api/docs", d, d + "/download", d + "/images/9.png",
		"/api/files", "/api/files/" + made.ID,
		"/api/me",
	}
}

// get asks for path, with the Authorization header when token is not empty.
func get(t *testing.T, url, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res
}

// An address ends up in logs and in the browser's history, so a token in one
// signs nobody in.
func TestATokenInTheAddressIsRefused(t *testing.T) {
	store := testStore(t)
	s := New(store, "", signIn(t))
	paths := privateRoutes(t, s, store, "ana-address")
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)

	for _, path := range paths {
		with := path + "?token=ana-address"
		if strings.Contains(path, "?") {
			with = path + "&token=ana-address"
		}
		if res := get(t, srv.URL+with, ""); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET %s = %d, want 401", with, res.StatusCode)
		}
	}
}

// Every user asks for the same addresses, so nothing answered to one may stay
// in the browser for the next.
func TestAnswersWithUserFilesAreNeverKept(t *testing.T) {
	for _, tt := range []struct {
		name   string
		worker PDFWorker
	}{
		{"in the server", nil},
		{"in a worker", NewPDFSubprocess(os.Args[0], PDFWorkerArg)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := testStore(t)
			s := New(store, "", signIn(t))
			if tt.worker != nil {
				s.WithPDFWorker(tt.worker)
			}
			paths := privateRoutes(t, s, store, "ana-kept")
			srv := httptest.NewServer(s)
			t.Cleanup(srv.Close)

			check := func(path, token string, want int) {
				t.Helper()
				res := get(t, srv.URL+path, token)
				if res.StatusCode != want {
					t.Errorf("GET %s = %d, want %d", path, res.StatusCode, want)
				}
				if got := res.Header.Get("Cache-Control"); got != "no-store" {
					t.Errorf("GET %s: Cache-Control = %q", path, got)
				}
				if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
					t.Errorf("GET %s: X-Content-Type-Options = %q", path, got)
				}
			}
			for _, path := range paths {
				check(path, "ana-kept", http.StatusOK)
			}
			check("/api/pdfs/1-none.pdf", "ana-kept", http.StatusNotFound)
			check("/api/pdfs", "", http.StatusUnauthorized)
		})
	}
}
