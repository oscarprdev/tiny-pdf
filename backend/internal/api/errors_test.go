package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

const secret = "dial tcp 10.0.0.7:5432: connection refused"

// downStore fails every call with an error nobody outside should read.
type downStore struct{ storage.Storage }

func (downStore) List(context.Context, string) ([]storage.Object, error) {
	return nil, errors.New(secret)
}
func (downStore) Get(context.Context, string) ([]byte, error) { return nil, errors.New(secret) }

type downSaver struct{}

func (downSaver) Available() bool { return true }
func (downSaver) Save(context.Context, string, string, []byte, bool) error {
	return errors.New(secret)
}

func says(t *testing.T, body []byte, want string) {
	t.Helper()
	if got := string(body); got != `{"error":"`+want+`"}`+"\n" {
		t.Fatalf("answer = %s, want %q", got, want)
	}
}

func TestFailuresDoNotShowWhatBrokeInside(t *testing.T) {
	const unreachable = "Your files can’t be reached right now. Try again in a moment."
	srv := httptest.NewServer(New(downStore{testStore(t)}, "", nil))
	defer srv.Close()
	c := client{t, srv.URL}
	says(t, c.call(http.MethodGet, "/api/pdfs", nil, http.StatusBadGateway), unreachable)
	says(t, c.call(http.MethodGet, "/api/pdfs/1-a.pdf", nil, http.StatusBadGateway), unreachable)

	c = as(t, New(testStore(t), "", signIn(t)).WithSaver(downSaver{}), "admin-down")
	id := upload(c, "a", pdf.Sample(false))
	says(t, c.call(http.MethodPost, "/api/pdfs/"+id+"/save", nil, http.StatusBadGateway),
		"The copy couldn’t be saved to the bucket. Try again in a moment.")
}

func TestABrokenUploadIsExplained(t *testing.T) {
	s := New(testStore(t), "", nil)
	large := strings.Repeat("x", maxUpload+1)
	for _, path := range []string{"/api/pdfs?name=a.pdf", "/api/pdfs/1-a.pdf/merge", "/api/pdfs/1-a.pdf/tools/watermark"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(large)))
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s = %d", path, w.Code)
		}
		says(t, w.Body.Bytes(), "That file is too large. The limit is 25 MB.")
	}
	for _, path := range []string{"/api/pdfs?name=a.pdf", "/api/guest"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, iotest.ErrReader(errors.New("gone"))))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d %s", path, w.Code, w.Body)
		}
		says(t, w.Body.Bytes(), "The upload was cut short. Try again.")
	}
}
