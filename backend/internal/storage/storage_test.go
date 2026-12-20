package storage

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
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

// fakeBucket is a tiny in-memory my-r2-bucket service. It already holds a
// file of another app, and lists one file per page to exercise cursors.
func fakeBucket(t *testing.T) *httptest.Server {
	var mu sync.Mutex
	objects := map[string][]byte{"other-app/logo.png": []byte("png")}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer secret-key-0123456789" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":{"code":"unauthorized","message":"missing or invalid API key"}}`)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		key := strings.TrimPrefix(req.URL.Path, "/v1/objects/")
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/v1/objects":
			q := req.URL.Query()
			if q.Get("recursive") != "true" {
				t.Errorf("list must be recursive: %s", req.URL.RawQuery)
			}
			var keys []string
			for k := range objects {
				if strings.HasPrefix(k, q.Get("folder")) {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			start, _ := strconv.Atoi(q.Get("cursor"))
			type file struct {
				Key          string    `json:"key"`
				Size         int       `json:"size"`
				LastModified time.Time `json:"last_modified"`
			}
			res := struct {
				Folders    []string `json:"folders"`
				Files      []file   `json:"files"`
				NextCursor string   `json:"next_cursor,omitempty"`
			}{Folders: []string{}, Files: []file{}}
			if start < len(keys) {
				res.Files = append(res.Files, file{keys[start], len(objects[keys[start]]), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
				if start+1 < len(keys) {
					res.NextCursor = strconv.Itoa(start + 1)
				}
			}
			json.NewEncoder(w).Encode(res)
		case req.Method == http.MethodPut:
			objects[key], _ = io.ReadAll(req.Body)
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"key":"`+key+`"}`)
		case req.Method == http.MethodGet:
			v, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				io.WriteString(w, `{"error":{"code":"not_found","message":"object not found"}}`)
				return
			}
			w.Write(v)
		case req.Method == http.MethodDelete:
			if _, ok := objects[key]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
}

func TestBucketKeepsToItsFolder(t *testing.T) {
	srv := fakeBucket(t)
	defer srv.Close()
	ctx := context.Background()
	b := NewBucket(BucketConfig{URL: srv.URL + "/", APIKey: "secret-key-0123456789", Folder: "/tiny-pdf/"}, srv.Client())
	if b.Name() != "bucket:"+strings.TrimPrefix(srv.URL, "http://")+"/tiny-pdf/" {
		t.Errorf("name = %s", b.Name())
	}
	b.Put(ctx, "a.pdf", []byte("x"))

	// The file is stored under the folder, and other apps' files stay hidden.
	raw := NewBucket(BucketConfig{URL: srv.URL, APIKey: "secret-key-0123456789"}, srv.Client())
	all, _ := raw.List(ctx, "")
	if len(all) != 2 || all[1].Key != "tiny-pdf/a.pdf" {
		t.Fatalf("bucket = %+v", all)
	}
	if list, err := b.List(ctx, ""); err != nil || len(list) != 1 || list[0].Key != "a.pdf" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if err := b.Delete(ctx, "missing.pdf"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete missing = %v", err)
	}

	wrong := NewBucket(BucketConfig{URL: srv.URL, APIKey: "nope", Folder: "tiny-pdf"}, srv.Client())
	if _, err := wrong.Get(ctx, "a.pdf"); err == nil || !strings.Contains(err.Error(), "unauthorized: missing or invalid API key") {
		t.Errorf("bad key error = %v", err)
	}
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
	bucket := fakeBucket(t)
	defer bucket.Close()
	local, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stores := []Storage{
		local,
		NewR2(R2Config{AccessKeyID: "key", SecretAccessKey: "secret", Bucket: "bucket", Endpoint: srv.URL}, srv.Client()),
		NewBucket(BucketConfig{URL: bucket.URL, APIKey: "secret-key-0123456789", Folder: "tiny-pdf"}, bucket.Client()),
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
