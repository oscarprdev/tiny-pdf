package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tinypdf/internal/auth"
	"tinypdf/internal/storage"
)

func TestAPIRequiresSignIn(t *testing.T) {
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") == "Bearer live" {
			w.Write([]byte(`{"user":{"id":"u1","email":"ada@example.com","name":"Ada"},"app":null}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer manager.Close()

	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(store, "", auth.NewManager(manager.URL, "tiny-pdf", manager.Client())))
	defer srv.Close()

	call := func(method, path, token string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(""))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}

	// Health is public and tells the UI where to sign in.
	status, body := call(http.MethodGet, "/api/health", "")
	var health struct {
		Auth *auth.Config `json:"auth"`
	}
	json.Unmarshal([]byte(body), &health)
	if status != http.StatusOK || health.Auth == nil || health.Auth.URL != manager.URL || health.Auth.AppID != "tiny-pdf" {
		t.Fatalf("health = %d %s", status, body)
	}

	if status, body := call(http.MethodGet, "/api/pdfs", ""); status != http.StatusUnauthorized || !strings.Contains(body, "sign in") {
		t.Fatalf("no token: %d %s", status, body)
	}
	if status, _ := call(http.MethodGet, "/api/docs", ""); status != http.StatusUnauthorized {
		t.Fatalf("documents without a token: %d", status)
	}
	if status, _ := call(http.MethodGet, "/api/pdfs", "expired"); status != http.StatusUnauthorized {
		t.Fatalf("expired token: %d", status)
	}
	if status, body := call(http.MethodGet, "/api/pdfs", "live"); status != http.StatusOK || body != "[]\n" {
		t.Fatalf("live token: %d %s", status, body)
	}
	if status, _ := call(http.MethodGet, "/api/pdfs?token=live", ""); status != http.StatusOK {
		t.Fatalf("token in the URL on GET: %d", status)
	}
}

func TestAPIOpenWithoutAuthManager(t *testing.T) {
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(store, "", nil))
	defer srv.Close()

	res, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), `"auth":null`) {
		t.Fatalf("health = %s, want auth null", body)
	}
	if res, err := http.Get(srv.URL + "/api/pdfs"); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("open API without a token: %v %v", res.StatusCode, err)
	}
}

func TestDemoLogin(t *testing.T) {
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("set-auth-token", "demo-token")
	}))
	defer manager.Close()
	m := auth.NewManager(manager.URL, "tiny-pdf", manager.Client())

	with := httptest.NewServer(New(store, "", m).WithDemo(auth.NewDemoAccount(m, "demo@example.com", "pw")))
	defer with.Close()
	res, err := http.Post(with.URL+"/api/demo-login", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), `"token":"demo-token"`) {
		t.Fatalf("demo login = %d %s", res.StatusCode, body)
	}
	health, err := http.Get(with.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer health.Body.Close()
	hb, _ := io.ReadAll(health.Body)
	if !strings.Contains(string(hb), `"demo":true`) {
		t.Fatalf("health = %s, want demo true", hb)
	}

	without := httptest.NewServer(New(store, "", m))
	defer without.Close()
	res2, err := http.Post(without.URL+"/api/demo-login", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusNotFound {
		t.Fatalf("no demo configured: %d, want 404", res2.StatusCode)
	}
}

// When Auth Manager turns the demo sign-in down, the page is told why.
func TestDemoLoginSaysWhyItFailed(t *testing.T) {
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"code":"INVALID_EMAIL_OR_PASSWORD","message":"Invalid email or password"}`)
	}))
	defer manager.Close()
	m := auth.NewManager(manager.URL, "tiny-pdf", manager.Client())
	srv := httptest.NewServer(New(store, "", m).WithDemo(auth.NewDemoAccount(m, "demo@example.com", "pw")))
	defer srv.Close()

	res, err := http.Post(srv.URL+"/api/demo-login", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusBadGateway ||
		!strings.Contains(string(body), "isn't available") ||
		!strings.Contains(string(body), "Auth Manager answered 401 INVALID_EMAIL_OR_PASSWORD.") {
		t.Fatalf("demo login = %d %s", res.StatusCode, body)
	}
	if strings.Contains(string(body), "pw") && strings.Contains(string(body), "demo@example.com") {
		t.Fatalf("the answer leaks the credentials: %s", body)
	}
}
