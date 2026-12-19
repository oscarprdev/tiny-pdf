package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// AWS documented example "GET Bucket (List Objects)" for Signature V4.
func TestSigV4MatchesAWSExample(t *testing.T) {
	r := NewR2(R2Config{AccessKeyID: "AKIAIOSFODNN7EXAMPLE", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}, nil)
	r.region = "us-east-1"
	r.now = func() time.Time { return time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC) }

	q := canonicalQuery(url.Values{"max-keys": {"2"}, "prefix": {"J"}})
	req, _ := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/?"+q, nil)
	r.sign(req, "/", q, nil)

	want := "Signature=34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"
	if got := req.Header.Get("Authorization"); !strings.HasSuffix(got, want) {
		t.Fatalf("authorization = %s", got)
	}
}

// fakeR2 is a tiny in-memory S3 endpoint.
func fakeR2(t *testing.T) *httptest.Server {
	var mu sync.Mutex
	objects := map[string][]byte{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !strings.HasPrefix(req.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=key/") {
			t.Errorf("missing signature: %q", req.Header.Get("Authorization"))
		}
		mu.Lock()
		defer mu.Unlock()
		key := strings.TrimPrefix(req.URL.Path, "/bucket/")
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/bucket":
			var b strings.Builder
			b.WriteString("<ListBucketResult>")
			for k, v := range objects {
				if !strings.HasPrefix(k, req.URL.Query().Get("prefix")) {
					continue
				}
				b.WriteString("<Contents><Key>" + k + "</Key><Size>" + strconv.Itoa(len(v)) + "</Size><LastModified>2026-01-02T03:04:05.000Z</LastModified></Contents>")
			}
			b.WriteString("<IsTruncated>false</IsTruncated></ListBucketResult>")
			io.WriteString(w, b.String())
		case req.Method == http.MethodPut:
			objects[key], _ = io.ReadAll(req.Body)
		case req.Method == http.MethodGet:
			v, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Write(v)
		case req.Method == http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
}

func TestLocalRejectsEscapingKeys(t *testing.T) {
	local, _ := NewLocal(t.TempDir())
	for _, key := range []string{"../x.pdf", "a/../../x", "/abs", "a//b", `a\..\b`} {
		if err := local.Put(context.Background(), key, []byte("x")); err == nil {
			t.Errorf("key %q was accepted", key)
		}
	}
}

func TestStorages(t *testing.T) {
	srv := fakeR2(t)
	defer srv.Close()
	local, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stores := []Storage{
		local,
		NewR2(R2Config{AccessKeyID: "key", SecretAccessKey: "secret", Bucket: "bucket", Endpoint: srv.URL}, srv.Client()),
	}
	for _, s := range stores {
		t.Run(s.Name(), func(t *testing.T) {
			ctx := context.Background()
			if err := s.Put(ctx, "a.pdf", []byte("%PDF-1.4")); err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(ctx, "a.pdf")
			if err != nil || string(got) != "%PDF-1.4" {
				t.Fatalf("get = %q, %v", got, err)
			}
			if err := s.Put(ctx, "history/a.pdf/1-edit.pdf", []byte("v1")); err != nil {
				t.Fatal(err)
			}
			list, err := s.List(ctx, "")
			if err != nil || len(list) != 2 || list[0].Key != "a.pdf" || list[0].Size != 8 || list[1].Key != "history/a.pdf/1-edit.pdf" {
				t.Fatalf("list = %+v, %v", list, err)
			}
			list, err = s.List(ctx, "history/a.pdf/")
			if err != nil || len(list) != 1 || list[0].Size != 2 {
				t.Fatalf("prefix list = %+v, %v", list, err)
			}
			if err := s.Delete(ctx, "history/a.pdf/1-edit.pdf"); err != nil {
				t.Fatal(err)
			}
			if err := s.Delete(ctx, "a.pdf"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Get(ctx, "a.pdf"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("expected not found, got %v", err)
			}
		})
	}
}
