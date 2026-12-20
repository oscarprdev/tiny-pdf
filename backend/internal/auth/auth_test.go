package auth

import (
	"context"
	"errors"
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
	// The browser loads PDFs and images itself, so GET may carry the token in the URL...
	if s, status, _ := Authenticate(m, req(http.MethodGet, "/api/pdfs/x.pdf?token=live", "")); status != 0 || s == nil {
		t.Fatalf("query token on GET: status %d", status)
	}
	// ...but a token in the URL never authorizes a change.
	if _, status, _ := Authenticate(m, req(http.MethodDelete, "/api/pdfs/x.pdf?token=live", "")); status != http.StatusUnauthorized {
		t.Fatalf("query token on DELETE: status %d, want 401", status)
	}
}
