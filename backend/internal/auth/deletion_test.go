package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDeletionAnswers(t *testing.T) {
	const token = "deletion-secret"
	for _, tt := range []struct {
		name    string
		status  int
		body    string
		check   string // the user CheckDeletion names, "" when it fails
		finish  string // the same for FinishDeletion
		want    error  // of a failed call
		refused bool   // whether that failure is a definite no
	}{
		{name: "pending", status: 200, body: `{"userId":"u1","status":"pending"}`, check: "u1"},
		{name: "deleted", status: 200, body: `{"userId":"u1","status":"deleted"}`, check: "u1", finish: "u1"},
		{name: "unknown status", status: 200, body: `{"userId":"u1","status":"queued"}`},
		{name: "no user", status: 200, body: `{"status":"deleted"}`},
		{name: "not JSON", status: 200, body: `<html>`},
		{name: "null", status: 200, body: `null`},
		{name: "bad token", status: 400, body: `{"code":"INVALID_TOKEN"}`, want: ErrBadProof, refused: true},
		{name: "protected", status: 403, body: `{"code":"ACCOUNT_PROTECTED"}`, want: ErrProtected, refused: true},
		{name: "rate limited", status: 429, body: `{}`, want: ErrRateLimited, refused: true},
		{name: "no feature", status: 404, body: ``, want: ErrNotSupported, refused: true},
		{name: "no method", status: 405, body: ``, want: ErrNotSupported, refused: true},
		{name: "other refusal", status: 403, body: `{"code":"FORBIDDEN"}`, want: ErrRefused, refused: true},
		{name: "outage", status: 500, body: token},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var path atomic.Value
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path.Store(r.URL.Path)
				raw, _ := io.ReadAll(r.Body)
				var sent map[string]string
				json.Unmarshal(raw, &sent)
				if r.Method != http.MethodPost || sent["token"] != token ||
					r.Header.Get("X-App-Id") != "tiny-pdf" || r.Header.Get("Content-Type") != "application/json" ||
					r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
					t.Errorf("unexpected request %s %s %s %v", r.Method, r.URL, raw, r.Header)
				}
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			}))
			defer srv.Close()
			m := NewManager(srv.URL, "tiny-pdf", srv.Client())

			for _, call := range []struct {
				name string
				do   func(context.Context, string) (string, error)
				want string
			}{
				{"check", m.CheckDeletion, tt.check},
				{"finish", m.FinishDeletion, tt.finish},
			} {
				user, err := call.do(context.Background(), token)
				if got := path.Load(); got != "/api/auth/account-deletion/"+call.name {
					t.Fatalf("%s asked %v", call.name, got)
				}
				if user != call.want || (err == nil) != (call.want != "") {
					t.Fatalf("%s = %q, %v, want %q", call.name, user, err, call.want)
				}
				if tt.want != nil && !errors.Is(err, tt.want) {
					t.Fatalf("%s = %v, want %v", call.name, err, tt.want)
				}
				// A 200 that doesn't say what was asked is a definite no for finish.
				if tt.status != 200 && errors.Is(err, ErrRefused) != tt.refused {
					t.Fatalf("%s refused = %v, want %v", call.name, !tt.refused, tt.refused)
				}
				if err != nil && strings.Contains(err.Error(), token) {
					t.Fatalf("%s leaks the token: %v", call.name, err)
				}
			}
		})
	}
}

func TestNoAnswerIsNotARefusal(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	m := NewManager(srv.URL, "tiny-pdf", srv.Client())
	srv.Close()
	if _, err := m.FinishDeletion(context.Background(), "t"); err == nil || errors.Is(err, ErrRefused) {
		t.Fatalf("FinishDeletion = %v, want an unknown outcome", err)
	}
	if _, err := (Open{}).CheckDeletion(context.Background(), "t"); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("Open.CheckDeletion = %v", err)
	}
}

func TestVerifyFreshAsksAgain(t *testing.T) {
	var ended atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ended.Load() {
			w.Write([]byte(`null`))
			return
		}
		w.Write([]byte(`{"user":{"id":"u1"}}`))
	}))
	defer srv.Close()
	m := NewManager(srv.URL, "tiny-pdf", srv.Client())
	ctx := context.Background()
	if _, err := m.Verify(ctx, "live"); err != nil {
		t.Fatal(err)
	}
	ended.Store(true)

	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("Authorization", "Bearer live")
	if _, status, msg := AuthenticateFresh(m, r); status != http.StatusUnauthorized || msg != "Your session has ended. Sign in again." {
		t.Fatalf("AuthenticateFresh = %d %q", status, msg)
	}
	// The new answer replaces the remembered one.
	if _, err := m.Verify(ctx, "live"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Verify = %v, want ErrUnauthorized", err)
	}
}
