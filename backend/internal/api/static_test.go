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

// The built frontend is a static Next.js export: "/" is index.html, "/pdf" is
// pdf.html, assets are files. Anything unknown falls back to the overview.
func TestStaticServesTheExport(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"index.html":          "overview",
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
		"/":                    "overview",
		"/pdf":                 "pdf view",
		"/pdf?id=1-a.pdf":      "pdf view",
		"/doc?id=1-a.docx":     "doc view",
		"/_next/static/app.js": "script",
		"/docs":                "docs", // a folder serves its index
		"/docs/page":           "docs page",
		"/nowhere":             "overview",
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
