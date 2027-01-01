package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/auth"
	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// kept lists what is stored for a user.
func kept(t *testing.T, store storage.Storage, user string) []string {
	t.Helper()
	objs, err := storage.PerOwner(store).List(storage.WithOwner(context.Background(), user), "")
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, o := range objs {
		keys = append(keys, o.Key)
	}
	return keys
}

// fillAccount gives a user one of everything that is stored: a PDF with its
// history, a document with a picture and a converted file.
func fillAccount(t *testing.T, c client, store storage.Storage, user string) {
	t.Helper()
	id := upload(c, "Form", pdf.Sample(false))
	var doc File
	json.Unmarshal(c.call(http.MethodPost, "/api/pdfs/"+id+"/convert?to=docx", nil, http.StatusCreated), &doc)
	c.converted(id, "html")
	owned := storage.WithOwner(context.Background(), user)
	if err := storage.PerOwner(store).Put(owned, docImageKey(doc.ID, "1.png"), []byte("png")); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(kept(t, store, user), "\n")
	for _, part := range []string{"history/", "docs/", "files/", "Form.pdf"} {
		if !strings.Contains(all, part) {
			t.Fatalf("nothing under %s in:\n%s", part, all)
		}
	}
}

func TestRemovingMyDataDeletesOnlyMine(t *testing.T) {
	store := testStore(t)
	s := New(store, "", signIn(t))
	nonce := fmt.Sprint(time.Now().UnixNano())
	aliceID, bobID := "alice-"+nonce, "bob-"+nonce
	alice, bob := as(t, s, aliceID), as(t, s, bobID)
	fillAccount(t, alice, store, aliceID)
	fillAccount(t, bob, store, bobID)
	bobs := strings.Join(kept(t, store, bobID), "\n")

	// Nothing in the request says whose files: only the session does.
	alice.call(http.MethodDelete, "/api/me?user="+bobID+"&id="+bobID, map[string]string{"userId": bobID}, http.StatusNoContent)

	if left := kept(t, store, aliceID); len(left) != 0 {
		t.Fatalf("alice still has %v", left)
	}
	if got := strings.Join(kept(t, store, bobID), "\n"); got != bobs {
		t.Fatalf("bob had:\n%s\nand now has:\n%s", bobs, got)
	}
	// The same file sent right after is a new one, not the id that was deleted.
	again := upload(alice, "Form", pdf.Sample(false))
	alice.call(http.MethodGet, "/api/pdfs/"+again, nil, http.StatusOK)
	// Doing it again, and with nothing left, is fine.
	alice.call(http.MethodDelete, "/api/me", nil, http.StatusNoContent)
	alice.call(http.MethodDelete, "/api/me", nil, http.StatusNoContent)
	alice.call(http.MethodPost, "/api/me", nil, http.StatusMethodNotAllowed)
}

// nameless signs everyone in without saying who they are.
type nameless struct{ auth.Open }

func (nameless) Config() *auth.Config {
	return &auth.Config{URL: "http://auth.invalid", AppID: "tiny-pdf"}
}

// Without a user of one's own, the caller's files are the whole store.
func TestThereIsNoAccountToRemoveWithoutAUser(t *testing.T) {
	for name, verifier := range map[string]auth.Verifier{"no sign-in": nil, "no user id": nameless{}} {
		t.Run(name, func(t *testing.T) {
			store, err := storage.NewLocal(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			s := New(store, "", verifier)
			c := as(t, s, "anyone")
			upload(c, "mine", pdf.Sample(false))
			if err := store.Put(context.Background(), "users/75/1-other.pdf", []byte("%PDF-")); err != nil {
				t.Fatal(err)
			}
			before := len(kept(t, store, ""))

			body := c.call(http.MethodDelete, "/api/me", nil, http.StatusForbidden)
			says(t, body, "There is no account to remove without sign-in.")
			if after := len(kept(t, store, "")); after != before || after < 3 {
				t.Fatalf("%d files, had %d", after, before)
			}
		})
	}
}

// stuckStore can't delete the PDFs themselves.
type stuckStore struct{ storage.Storage }

func (s stuckStore) Delete(ctx context.Context, key string) error {
	if strings.HasSuffix(key, "-stuck.pdf") && !strings.Contains(key, "/history/") {
		return errors.New(secret)
	}
	return s.Storage.Delete(ctx, key)
}

func TestAFileThatCannotBeDeletedDoesNotStopTheRest(t *testing.T) {
	store := testStore(t)
	user := fmt.Sprintf("stuck-%d", time.Now().UnixNano())
	c := as(t, New(stuckStore{store}, "", signIn(t)), user)
	// The one that stays sorts before the other, so more is deleted after it.
	stuck := upload(c, "stuck", pdf.Sample(false))
	time.Sleep(2 * time.Millisecond) // ids are timestamps: keep them apart
	upload(c, "free", pdf.Sample(false))

	says(t, c.call(http.MethodDelete, "/api/me", nil, http.StatusBadGateway),
		"Some of your files couldn’t be deleted. Try again.")
	if left := kept(t, store, user); len(left) != 1 || !strings.HasSuffix(left[0], stuck) {
		t.Fatalf("left %v, want only %s", left, stuck)
	}
}

// leftStore cancels the request as the first file is deleted, and like a
// database refuses whatever is asked for on a cancelled context.
type leftStore struct {
	storage.Storage
	leave *context.CancelFunc
}

func (s leftStore) Delete(ctx context.Context, key string) error {
	(*s.leave)()
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.Storage.Delete(ctx, key)
}

func TestAClosedPageDoesNotStopTheRemovalHalfway(t *testing.T) {
	store := testStore(t)
	user := fmt.Sprintf("leaving-%d", time.Now().UnixNano())
	leave := context.CancelFunc(func() {})
	s := New(leftStore{store, &leave}, "", signIn(t))
	c := as(t, s, user)
	upload(c, "a", pdf.Sample(false))
	upload(c, "b", pdf.Sample(false))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	leave = cancel
	r := httptest.NewRequestWithContext(ctx, http.MethodDelete, "/api/me", nil)
	r.Header.Set("Authorization", "Bearer "+user)
	s.ServeHTTP(httptest.NewRecorder(), r)

	if left := kept(t, store, user); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

func TestRemovingMyDataWaitsForMyOtherChanges(t *testing.T) {
	store := testStore(t)
	user := fmt.Sprintf("busy-%d", time.Now().UnixNano())
	s := New(store, "", signIn(t))
	upload(as(t, s, user), "a", pdf.Sample(false))
	before := len(kept(t, store, user))

	done, ok := s.edits.take(context.Background(), user)
	if !ok {
		t.Fatal("no turn")
	}
	defer done()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, http.MethodDelete, "/api/me", nil)
	r.Header.Set("Authorization", "Bearer "+user)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)

	if w.Code != http.StatusServiceUnavailable || len(kept(t, store, user)) != before {
		t.Fatalf("answered %d while a change was running", w.Code)
	}
}
