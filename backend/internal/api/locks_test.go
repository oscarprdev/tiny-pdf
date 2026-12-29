package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// stall holds up the first read of one file, as a PDF that takes forever to
// work on would, until the test is over.
type stall struct {
	storage.Storage
	key     string // the end of the key to hold up
	reading chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *stall) Get(ctx context.Context, key string) ([]byte, error) {
	if s.key != "" && strings.HasSuffix(key, s.key) {
		s.once.Do(func() {
			close(s.reading)
			<-s.release
		})
	}
	return s.Storage.Get(ctx, key)
}

// send is a request that gives up after a few seconds, and its status.
func send(c client, method, path string, body []byte) (int, error) {
	req, err := http.NewRequest(method, c.url+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	io.Copy(io.Discard, res.Body)
	return res.StatusCode, nil
}

func uploaded(t *testing.T, c client) string {
	t.Helper()
	var f File
	if err := json.Unmarshal(c.call("POST", "/api/pdfs?name=a.pdf", pdf.Sample(false), http.StatusCreated), &f); err != nil {
		t.Fatal(err)
	}
	return f.ID
}

func TestASlowEditBlocksNobodyElse(t *testing.T) {
	store := &stall{Storage: testStore(t), reading: make(chan struct{}), release: make(chan struct{})}
	s := New(store, "", signIn(t))
	ana, ben := as(t, s, "ana-locks"), as(t, s, "ben-locks")
	anas := uploaded(t, ana)
	time.Sleep(2 * time.Millisecond) // distinct ids: the stall matches on the id alone
	bens := uploaded(t, ben)

	store.key = anas
	done := make(chan struct{})
	go func() {
		defer close(done)
		send(ana, "PUT", "/api/pdfs/"+anas+"/fields", []byte("{}"))
	}()
	t.Cleanup(func() {
		close(store.release)
		<-done
	})
	<-store.reading

	if status, err := send(ben, "PUT", "/api/pdfs/"+bens+"/fields", []byte("{}")); status != http.StatusOK {
		t.Errorf("another user's edit: %d, %v", status, err)
	}
	// What is sent is looked at before waiting for a turn, even one's own.
	if status, err := send(ana, "POST", "/api/pdfs/"+anas+"/merge", []byte("not a PDF")); status != http.StatusUnprocessableEntity {
		t.Errorf("a broken PDF to merge: %d, %v", status, err)
	}
}
