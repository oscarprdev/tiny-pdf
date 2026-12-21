package save

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBucketSavesAtTheRoot(t *testing.T) {
	var gotPath, gotQuery, gotAuth, gotType, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotPath, gotQuery, gotAuth, gotType, gotBody = r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), string(body)
		if r.Method != http.MethodPut {
			t.Errorf("method = %s, want PUT", r.Method)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	b := NewBucket(srv.URL+"/", "secret", nil)
	if err := b.Save(context.Background(), "My report.pdf", "application/pdf", []byte("%PDF"), false); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/objects/My%20report.pdf" || gotQuery != "overwrite=false" || gotAuth != "Bearer secret" || gotType != "application/pdf" || gotBody != "%PDF" {
		t.Fatalf("request = %s ? %s, auth %q, type %q, body %q", gotPath, gotQuery, gotAuth, gotType, gotBody)
	}

	if err := b.Save(context.Background(), "a.pdf", "application/pdf", nil, true); err != nil || gotQuery != "overwrite=true" {
		t.Fatalf("replace: err %v, query %q", err, gotQuery)
	}
}

func TestBucketReportsFailures(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr error
	}{
		{"a taken name", http.StatusConflict, `{"error":{"code":"already_exists","message":"file exists"}}`, ErrExists},
		{"a refused key", http.StatusUnauthorized, `{"error":{"code":"unauthorized","message":"bad key"}}`, nil},
		{"a broken service", http.StatusBadGateway, "upstream down", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			}))
			defer srv.Close()
			err := NewBucket(srv.URL, "k", nil).Save(context.Background(), "a.pdf", "application/pdf", nil, false)
			if err == nil {
				t.Fatal("want an error")
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && errors.Is(err, ErrExists) {
				t.Fatalf("err = %v, should not be ErrExists", err)
			}
		})
	}
}

func TestBucketRefusesNamesWithFolders(t *testing.T) {
	b := NewBucket("http://unused.invalid", "k", nil)
	for _, name := range []string{"", "..", "a/b.pdf", `a\b.pdf`} {
		if err := b.Save(context.Background(), name, "application/pdf", nil, false); err == nil {
			t.Errorf("Save(%q) = nil, want an error", name)
		}
	}
}

func TestOffSavesNothing(t *testing.T) {
	var target Target = Off{}
	if target.Available() {
		t.Fatal("Off is available")
	}
	if err := target.Save(context.Background(), "a.pdf", "application/pdf", nil, false); !errors.Is(err, ErrOff) {
		t.Fatalf("err = %v, want ErrOff", err)
	}
}
