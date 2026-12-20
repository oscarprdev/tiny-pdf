package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDemoAccountSignIn(t *testing.T) {
	var got struct{ Email, Password string }
	var origin, appID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/auth/sign-in/email" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		origin, appID = r.Header.Get("Origin"), r.Header.Get("X-App-Id")
		json.NewDecoder(r.Body).Decode(&got)
		if got.Password != "right" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("set-auth-token", "demo-token")
		w.Write([]byte(`{"token":"ignored"}`))
	}))
	defer srv.Close()
	m := NewManager(srv.URL, "tiny-pdf", srv.Client())

	token, err := NewDemoAccount(m, "demo@example.com", "right").SignIn(context.Background(), "https://app.example.com")
	if err != nil || token != "demo-token" {
		t.Fatalf("SignIn = %q, %v", token, err)
	}
	if got.Email != "demo@example.com" || origin != "https://app.example.com" || appID != "tiny-pdf" {
		t.Fatalf("sent email %q origin %q app %q", got.Email, origin, appID)
	}

	_, err = NewDemoAccount(m, "demo@example.com", "wrong").SignIn(context.Background(), "")
	var refused *SignInError
	if !errors.As(err, &refused) || refused.Status != http.StatusUnauthorized {
		t.Fatalf("wrong password: err = %v, want a SignInError with status 401", err)
	}
}

func TestNoDemo(t *testing.T) {
	var d Demo = NoDemo{}
	if d.Available() {
		t.Fatal("NoDemo is available")
	}
	if _, err := d.SignIn(context.Background(), ""); !errors.Is(err, ErrNoDemo) {
		t.Fatalf("SignIn error = %v, want ErrNoDemo", err)
	}
}
