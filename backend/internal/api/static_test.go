package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tinypdf/internal/storage"
)

// The built frontend is a static Next.js export: "/" is index.html (the landing
// page), "/app" is app.html (the overview) even though a folder of the same name
// sits beside it, assets are files. Without a 404.html, anything unknown falls
// back to index.html.
func TestStaticServesTheExport(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"index.html":          "landing",
		"app.html":            "overview",
		"app/__next._tree":    "segment data",
		"pdf.html":            "pdf view",
		"doc.html":            "doc view",
		"_next/static/app.js": "script",
		"docs/index.html":     "docs",
		"docs/page.html":      "docs page",
	} {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, dir, nil))
	defer srv.Close()

	for path, want := range map[string]string{
		"/":                    "landing",
		"/app":                 "overview",
		"/pdf":                 "pdf view",
		"/pdf?id=1-a.pdf":      "pdf view",
		"/doc?id=1-a.docx":     "doc view",
		"/_next/static/app.js": "script",
		"/docs":                "docs", // a folder serves its index
		"/docs/page":           "docs page",
		"/nowhere":             "landing",
	} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK || !strings.Contains(string(body), want) {
			t.Errorf("GET %s = %d %q, want %q", path, res.StatusCode, body, want)
		}
	}

	// A path that climbs out of the folder is turned down, never served.
	res, err := http.Get(srv.URL + "/..%2f..%2fetc/passwd")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("GET /..%%2f..%%2fetc/passwd = %d, want 400", res.StatusCode)
	}
}

// When the export has a 404.html, an unknown address gets it with a 404
// status instead of the overview. Real pages are served as before.
func TestStaticServesNotFoundPage(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"index.html": "overview",
		"pdf.html":   "pdf view",
		"404.html":   "page not found",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, dir, nil))
	defer srv.Close()

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantBody   string
	}{
		{"the overview", "/", http.StatusOK, "overview"},
		{"a page of the export", "/pdf?id=1-a.pdf", http.StatusOK, "pdf view"},
		{"an unknown address", "/nowhere", http.StatusNotFound, "page not found"},
		{"an unknown nested address", "/pdf/extra", http.StatusNotFound, "page not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := http.Get(srv.URL + tt.path)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != tt.wantStatus || !strings.Contains(string(body), tt.wantBody) {
				t.Errorf("GET %s = %d %q, want %d %q", tt.path, res.StatusCode, body, tt.wantStatus, tt.wantBody)
			}
			if tt.wantStatus == http.StatusNotFound && !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
				t.Errorf("GET %s Content-Type = %q, want text/html", tt.path, res.Header.Get("Content-Type"))
			}
		})
	}
}
