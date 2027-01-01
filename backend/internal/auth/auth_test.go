package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// fakeManager stands in for Auth Manager: one live token, everything else rejected.
func fakeManager(t *testing.T, calls *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		if r.URL.Path != "/api/auth/get-session" || r.Header.Get("X-App-Id") != "tiny-pdf" {
			t.Errorf("unexpected request %s %s with x-app-id %q", r.Method, r.URL.Path, r.Header.Get("X-App-Id"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Header.Get("Authorization") {
		case "Bearer live":
			w.Write([]byte(`{"user":{"id":"u1","email":"ada@example.com","name":"Ada"},"session":{"id":"s1"},"app":{"role":"member","permissions":["pdfs:write"]}}`))
		case "Bearer brief", "Bearer over", "Bearer odd":
			// Sessions that end in 20 seconds, ended already, or say it strangely.
			at := map[string]string{
				"Bearer brief": time.Now().Add(20 * time.Second).UTC().Format(time.RFC3339Nano),
				"Bearer over":  time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano),
				"Bearer odd":   "next week",
			}[r.Header.Get("Authorization")]
			fmt.Fprintf(w, `{"user":{"id":"u1"},"session":{"id":"s2","expiresAt":%q}}`, at)
		case "Bearer stranger":
			w.Write([]byte(`null`))
		case "Bearer broken":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"code":"UNAUTHORIZED"}`))
		}
	}))
}

func TestManagerVerify(t *testing.T) {
	var calls int32
	srv := fakeManager(t, &calls)
	defer srv.Close()
	m := NewManager(srv.URL+"/", "tiny-pdf", srv.Client())

	s, err := m.Verify(context.Background(), "live")
	if err != nil {
		t.Fatal(err)
	}
	if s.UserID != "u1" || s.Email != "ada@example.com" || s.Name != "Ada" || s.Role != "member" || len(s.Permissions) != 1 {
		t.Fatalf("session = %+v", s)
	}
	if cfg := m.Config(); cfg.URL != srv.URL || cfg.AppID != "tiny-pdf" {
		t.Fatalf("config = %+v", cfg)
	}

	for _, token := range []string{"stranger", "expired"} {
		if _, err := m.Verify(context.Background(), token); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("Verify(%q) = %v, want ErrUnauthorized", token, err)
		}
	}
	if _, err := m.Verify(context.Background(), "broken"); err == nil || errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Verify(broken) = %v, want an upstream error", err)
	}
}

func TestManagerCachesAnswers(t *testing.T) {
	var calls int32
	srv := fakeManager(t, &calls)
	defer srv.Close()
	now := time.Now()
	m := NewManager(srv.URL, "tiny-pdf", srv.Client())
	m.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		if _, err := m.Verify(context.Background(), "live"); err != nil {
			t.Fatal(err)
		}
		m.Verify(context.Background(), "expired")
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("Auth Manager was asked %d times, want 2 (one per token)", got)
	}

	// Outages are not remembered, so the next request tries again.
	m.Verify(context.Background(), "broken")
	m.Verify(context.Background(), "broken")
	if got := atomic.LoadInt32(&calls); got != 4 {
		t.Fatalf("Auth Manager was asked %d times, want 4", got)
	}

	// After the live answer expires it is checked again.
	now = now.Add(cacheOK + time.Second)
	m.Verify(context.Background(), "live")
	if got := atomic.LoadInt32(&calls); got != 5 {
		t.Fatalf("Auth Manager was asked %d times, want 5", got)
	}
}

func TestAuthenticate(t *testing.T) {
	var calls int32
	srv := fakeManager(t, &calls)
	defer srv.Close()
	m := NewManager(srv.URL, "tiny-pdf", srv.Client())

	req := func(method, target, authorization string) *http.Request {
		r := httptest.NewRequest(method, target, nil)
		if authorization != "" {
			r.Header.Set("Authorization", authorization)
		}
		return r
	}

	if s, status, _ := Authenticate(Open{}, req(http.MethodGet, "/api/pdfs", "")); status != 0 || s == nil {
		t.Fatalf("Open: status %d, session %v", status, s)
	}
	if _, status, msg := Authenticate(m, req(http.MethodGet, "/api/pdfs", "")); status != http.StatusUnauthorized || msg == "" {
		t.Fatalf("no token: %d %q", status, msg)
	}
	if s, status, _ := Authenticate(m, req(http.MethodGet, "/api/pdfs", "Bearer live")); status != 0 || s.Name != "Ada" {
		t.Fatalf("header token: status %d, session %+v", status, s)
	}
	if _, status, _ := Authenticate(m, req(http.MethodGet, "/api/pdfs", "Bearer expired")); status != http.StatusUnauthorized {
		t.Fatalf("expired token: status %d", status)
	}
	if _, status, _ := Authenticate(m, req(http.MethodGet, "/api/pdfs", "Bearer broken")); status != http.StatusBadGateway {
		t.Fatalf("auth manager down: status %d", status)
	}
	// Only the header counts: a token in the URL signs nobody in.
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if _, status, _ := Authenticate(m, req(method, "/api/pdfs/x.pdf?token=live", "")); status != http.StatusUnauthorized {
			t.Fatalf("query token on %s: status %d, want 401", method, status)
		}
	}
}

// A session is trusted for a minute, but never past its own end.
func TestASessionIsNotTrustedPastItsExpiry(t *testing.T) {
	var calls int32
	srv := fakeManager(t, &calls)
	defer srv.Close()
	now := time.Now()
	m := NewManager(srv.URL, "tiny-pdf", srv.Client())
	m.now = func() time.Time { return now }

	verify := func(token string, want int32) {
		t.Helper()
		if _, err := m.Verify(context.Background(), token); err != nil {
			t.Fatalf("Verify(%q) = %v", token, err)
		}
		if got := atomic.LoadInt32(&calls); got != want {
			t.Fatalf("after %q, Auth Manager was asked %d times, want %d", token, got, want)
		}
	}
	verify("brief", 1)
	verify("brief", 1)
	// A date that can't be read is as if there were none.
	verify("odd", 2)
	now = now.Add(30 * time.Second) // within the minute, past the session
	m.Verify(context.Background(), "brief")
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("an expired session was trusted: asked %d times, want 3", got)
	}
	verify("odd", 3)

	if _, err := m.Verify(context.Background(), "over"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Verify(over) = %v, want ErrUnauthorized", err)
	}
}

func TestAuthenticateSaysWhatToDo(t *testing.T) {
	var calls int32
	srv := fakeManager(t, &calls)
	defer srv.Close()
	m := NewManager(srv.URL, "tiny-pdf", srv.Client())

	for _, tt := range []struct{ name, authorization, want string }{
		{"no token", "", "Sign in to use tiny-pdf."},
		{"rejected", "Bearer expired", "Your session has ended. Sign in again."},
		{"outage", "Bearer broken", "We couldn’t check your sign-in. Try again in a moment."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/pdfs", nil)
			r.Header.Set("Authorization", tt.authorization)
			if _, _, msg := Authenticate(m, r); msg != tt.want {
				t.Fatalf("message = %q, want %q", msg, tt.want)
			}
		})
	}
}
