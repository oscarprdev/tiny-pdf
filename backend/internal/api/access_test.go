package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/auth"
	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// signIn stands in for Auth Manager: the token is the user's id. A token that
// starts with "admin" has the admin role, one that starts with "demo" has no
// role at all, and every other one is a member.
func signIn(t *testing.T) auth.Verifier {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		app := `{"role":"member"}`
		switch {
		case strings.HasPrefix(id, "admin"):
			app = `{"role":"admin"}`
		case strings.HasPrefix(id, "demo"):
			app = `null`
		}
		fmt.Fprintf(w, `{"user":{"id":%q,"email":%q},"app":%s}`, id, id+"@example.com", app)
	}))
	t.Cleanup(srv.Close)
	return auth.NewManager(srv.URL, "tiny-pdf", srv.Client())
}

// as is a client of s that is signed in with token.
func as(t *testing.T, s http.Handler, token string) client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
		s.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return client{t, srv.URL}
}

// testStore is a local folder, or a real Postgres when
// TINYPDF_TEST_DATABASE_URL is set.
func testStore(t *testing.T) storage.Storage {
	t.Helper()
	if url := os.Getenv("TINYPDF_TEST_DATABASE_URL"); url != "" {
		db, err := storage.OpenPostgres(context.Background(), url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestSignedOutRequestsReachNoStoredFile(t *testing.T) {
	srv := httptest.NewServer(New(testStore(t), "", signIn(t)))
	defer srv.Close()
	c := client{t, srv.URL}

	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/me"},
		{http.MethodGet, "/api/pdfs"},
		{http.MethodPost, "/api/pdfs?name=a.pdf"},
		{http.MethodGet, "/api/pdfs/1-a.pdf"},
		{http.MethodDelete, "/api/pdfs/1-a.pdf"},
		{http.MethodPost, "/api/pdfs/1-a.pdf/save"},
		{http.MethodGet, "/api/pdfs/1-a.pdf/history"},
		{http.MethodGet, "/api/docs"},
		{http.MethodPut, "/api/docs/1-a.docx"},
		{http.MethodPost, "/api/docs/1-a.docx/save"},
	} {
		c.call(route.method, route.path, nil, http.StatusUnauthorized)
	}
}

func TestOnlyAnAdminSavesToTheBucket(t *testing.T) {
	saver := &fakeSaver{files: map[string][]byte{}, types: map[string]string{}}
	s := New(testStore(t), "", signIn(t)).WithSaver(saver)
	nonce := fmt.Sprint(time.Now().UnixNano())

	// A member, and a user with no role in the app, like the demo account.
	for _, token := range []string{"member-" + nonce, "demo-" + nonce} {
		c := as(t, s, token)
		var up, conv File
		json.Unmarshal(c.call(http.MethodPost, "/api/pdfs?name=Form.pdf", pdf.Sample(false), http.StatusCreated), &up)
		json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/convert?to=docx", nil, http.StatusCreated), &conv)

		c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/save", nil, http.StatusForbidden)
		c.call(http.MethodPost, "/api/pdfs/"+up.ID+"/save?replace=1", nil, http.StatusForbidden)
		c.call(http.MethodPost, "/api/docs/"+conv.ID+"/save", nil, http.StatusForbidden)
		// Refused before anything is looked up.
		c.call(http.MethodPost, "/api/pdfs/1-gone.pdf/save", nil, http.StatusForbidden)

		if got := string(c.call(http.MethodGet, "/api/me", nil, http.StatusOK)); got != `{"admin":false,"save":false}`+"\n" {
			t.Fatalf("%s: me = %s", token, got)
		}
	}
	if len(saver.files) != 0 {
		t.Fatalf("reached the bucket: %v", saver.types)
	}

	admin := as(t, s, "admin-"+nonce)
	if got := string(admin.call(http.MethodGet, "/api/me", nil, http.StatusOK)); got != `{"admin":true,"save":true}`+"\n" {
		t.Fatalf("admin: me = %s", got)
	}
	var up File
	json.Unmarshal(admin.call(http.MethodPost, "/api/pdfs?name=Own.pdf", pdf.Sample(false), http.StatusCreated), &up)
	admin.call(http.MethodPost, "/api/pdfs/"+up.ID+"/save", nil, http.StatusOK)
	if saver.files["Own.pdf"] == nil {
		t.Fatal("the admin's file did not reach the bucket")
	}

	// Health is public and says nothing about the bucket.
	if health := string(admin.call(http.MethodGet, "/api/health", nil, http.StatusOK)); strings.Contains(health, `"save"`) {
		t.Fatalf("health = %s", health)
	}
}

func TestTheDemoAccountIsNeverAnAdmin(t *testing.T) {
	m := signIn(t).(*auth.Manager)
	saver := &fakeSaver{files: map[string][]byte{}, types: map[string]string{}}
	// Auth Manager calls this user an admin, but it is the account everyone shares.
	s := New(testStore(t), "", m).WithSaver(saver).WithDemo(auth.NewDemoAccount(m, "Admin-Shared@Example.com", "pw"))
	c := as(t, s, "admin-shared")

	if got := string(c.call(http.MethodGet, "/api/me", nil, http.StatusOK)); got != `{"admin":false,"save":false}`+"\n" {
		t.Fatalf("me = %s", got)
	}
	c.call(http.MethodPost, "/api/pdfs/1-a.pdf/save", nil, http.StatusForbidden)
}

func TestUsersOnlyReachTheirOwnFiles(t *testing.T) {
	store := testStore(t)
	saver := &fakeSaver{files: map[string][]byte{}, types: map[string]string{}}
	s := New(store, "", signIn(t)).WithSaver(saver)
	nonce := fmt.Sprint(time.Now().UnixNano())
	aliceID := "alice-" + nonce
	alice, bob := as(t, s, aliceID), as(t, s, "bob-"+nonce)
	admin := as(t, s, "admin-"+nonce)

	original := pdf.Sample(false)
	var file, doc File
	json.Unmarshal(alice.call(http.MethodPost, "/api/pdfs?name=Form.pdf", original, http.StatusCreated), &file)
	json.Unmarshal(alice.call(http.MethodPost, "/api/pdfs/"+file.ID+"/convert?to=docx", nil, http.StatusCreated), &doc)
	picture := storage.WithOwner(context.Background(), aliceID)
	if err := storage.PerOwner(store).Put(picture, docImageKey(doc.ID, "1.png"), []byte("png")); err != nil {
		t.Fatal(err)
	}
	alice.call(http.MethodGet, "/api/docs/"+doc.ID+"/images/1.png", nil, http.StatusOK)
	docBefore := alice.call(http.MethodGet, "/api/docs/"+doc.ID, nil, http.StatusOK)
	version := alice.history(file.ID)[0].ID

	// The same file, sent right after, is bob's own and not alice's id.
	time.Sleep(2 * time.Millisecond) // ids are timestamps: keep them apart
	var own File
	json.Unmarshal(bob.call(http.MethodPost, "/api/pdfs?name=Form.pdf", original, http.StatusCreated), &own)
	bob.call(http.MethodGet, "/api/pdfs/"+own.ID, nil, http.StatusOK)
	var pdfs, docs []File
	json.Unmarshal(bob.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK), &pdfs)
	json.Unmarshal(bob.call(http.MethodGet, "/api/docs", nil, http.StatusOK), &docs)
	if len(pdfs) != 1 || pdfs[0].ID != own.ID || len(docs) != 0 {
		t.Fatalf("bob sees pdfs = %+v, docs = %+v", pdfs, docs)
	}

	a, v := "/api/pdfs/"+file.ID, "/api/pdfs/"+file.ID+"/history/"+version
	for _, req := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, a, nil},
		{http.MethodGet, a + "?download=1", nil},
		{http.MethodGet, a + "/fields", nil},
		{http.MethodPut, a + "/fields", map[string]string{"name": "x"}},
		{http.MethodGet, a + "/pages", nil},
		{http.MethodGet, a + "/images/1", nil},
		{http.MethodPost, a + "/text", pdf.TextRequest{Text: "x"}},
		{http.MethodPost, a + "/cut", pdf.PieceMove{W: 0.1, H: 0.1}},
		{http.MethodPatch, a, map[string]string{"name": "mine"}},
		{http.MethodPost, a + "/split", map[string]string{"mode": "pages"}},
		{http.MethodPost, a + "/convert?to=docx", nil},
		{http.MethodPost, a + "/merge?source=" + own.ID, nil},
		{http.MethodPost, "/api/pdfs/" + own.ID + "/merge?source=" + file.ID, nil},
		{http.MethodPost, a + "/combine", map[string]any{"sources": []string{own.ID}}},
		{http.MethodPost, "/api/pdfs/" + own.ID + "/combine", map[string]any{"sources": []string{file.ID}}},
		{http.MethodDelete, a + "/parts/0", nil},
		{http.MethodGet, v, nil},
		{http.MethodGet, v + "/pages", nil},
		{http.MethodGet, v + "/changes", nil},
		{http.MethodPost, v + "/restore", nil},
	} {
		bob.call(req.method, req.path, req.body, http.StatusNotFound)
	}
	admin.call(http.MethodGet, a, nil, http.StatusNotFound)
	admin.call(http.MethodPost, a+"/save", nil, http.StatusNotFound)
	if vers := bob.history(file.ID); len(vers) != 0 {
		t.Fatalf("bob sees alice's history: %+v", vers)
	}
	bob.call(http.MethodDelete, a, nil, http.StatusNoContent) // deletes nothing of alice's

	d := "/api/docs/" + doc.ID
	bob.call(http.MethodGet, d, nil, http.StatusNotFound)
	bob.call(http.MethodGet, d+"/download", nil, http.StatusNotFound)
	bob.call(http.MethodGet, d+"/images/1.png", nil, http.StatusNotFound)
	bob.call(http.MethodPut, d, map[string]any{"blocks": []any{}}, http.StatusNotFound)
	bob.call(http.MethodPatch, d, map[string]string{"name": "mine"}, http.StatusNotFound)
	bob.call(http.MethodDelete, d, nil, http.StatusNoContent)
	admin.call(http.MethodPost, d+"/save", nil, http.StatusNotFound)

	// Everything of alice's is as it was.
	if got := alice.call(http.MethodGet, "/api/pdfs/"+file.ID, nil, http.StatusOK); !bytes.Equal(got, original) {
		t.Fatal("alice's PDF changed")
	}
	if got := alice.call(http.MethodGet, d, nil, http.StatusOK); !bytes.Equal(got, docBefore) {
		t.Fatal("alice's document changed")
	}
	alice.call(http.MethodGet, d+"/images/1.png", nil, http.StatusOK)
	if vers := alice.history(file.ID); len(vers) != 1 {
		t.Fatalf("alice's history = %+v", vers)
	}
	if len(saver.files) != 0 {
		t.Fatalf("reached the bucket: %v", saver.types)
	}
}
