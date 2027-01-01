package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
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

// remove asks to delete the account of user with the given deletion token.
func remove(c client, token string, want int) []byte {
	c.t.Helper()
	return c.call(http.MethodPost, "/api/me/delete-account", map[string]string{"token": token}, want)
}

func mentions(t *testing.T, body []byte, part string) {
	t.Helper()
	if !strings.Contains(string(body), part) {
		t.Fatalf("answer = %s, want %q in it", body, part)
	}
}

// quickly makes the attempts to finish a deletion follow each other at once.
func quickly(t *testing.T) {
	t.Helper()
	before := finishPause
	finishPause = time.Millisecond
	t.Cleanup(func() { finishPause = before })
}

func TestAWrongOrMissingProofDeletesNothing(t *testing.T) {
	store := testStore(t)
	am := &accounts{}
	s := New(store, "", signInWith(t, am))
	nonce := fmt.Sprint(time.Now().UnixNano())
	aliceID, bobID := "alice-"+nonce, "bob-"+nonce
	alice := as(t, s, aliceID)
	fillAccount(t, alice, store, aliceID)
	before := strings.Join(kept(t, store, aliceID), "\n")

	for _, tt := range []struct {
		name, token string
		check       *amAnswer
		status      int
		says        string
	}{
		{"no token", "", nil, 400, "Enter your password again to delete your account. Nothing was deleted."},
		{"too long", strings.Repeat("x", maxDeletionToken+1), nil, 400, "Enter your password again"},
		{"huge body", strings.Repeat("x", maxDeletionBody), nil, 400, "Enter your password again"},
		{"unknown", "made-up", nil, 403, "Your confirmation has expired. Enter your password again. Nothing was deleted."},
		{"of another user", "del-" + bobID, nil, 403, "That confirmation is for another account. Nothing was deleted."},
		{"protected", "del-" + aliceID, &amAnswer{status: 403, body: `{"code":"ACCOUNT_PROTECTED"}`}, 403, "This account is protected"},
		{"too many tries", "del-" + aliceID, &amAnswer{status: 429}, 429, "Wait a minute"},
		{"no feature", "del-" + aliceID, &amAnswer{status: 404}, 503, "Accounts can’t be deleted yet. Nothing was deleted."},
		{"outage", "del-" + aliceID, &amAnswer{status: 500}, 502, "We couldn’t reach Auth Manager. Nothing was deleted."},
		{"no answer", "del-" + aliceID, &amAnswer{}, 502, "Nothing was deleted."},
		{"garbage", "del-" + aliceID, &amAnswer{status: 200, body: "<html>"}, 502, "Nothing was deleted."},
		{"unknown status", "del-" + aliceID, &amAnswer{status: 200, body: `{"userId":"` + aliceID + `","status":"queued"}`}, 502, "Nothing was deleted."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.check != nil {
				am.fail("check", *tt.check)
			}
			mentions(t, remove(client{t, alice.url}, tt.token, tt.status), tt.says)
			if got := strings.Join(kept(t, store, aliceID), "\n"); got != before {
				t.Fatalf("files changed:\n%s", got)
			}
			if am.asked("finish") != 0 || am.gone(aliceID) {
				t.Fatal("finish was asked for")
			}
		})
	}
}

// The old address took no proof, so it does nothing any more.
func TestTheOldRemovalDeletesNothing(t *testing.T) {
	store := testStore(t)
	user := fmt.Sprintf("old-%d", time.Now().UnixNano())
	c := as(t, New(store, "", signIn(t)), user)
	upload(c, "a", pdf.Sample(false))
	before := len(kept(t, store, user))

	says(t, c.call(http.MethodDelete, "/api/me", nil, http.StatusGone), "Reload the page to delete your account.")
	c.call(http.MethodGet, "/api/me/delete-account", nil, http.StatusMethodNotAllowed)
	if len(kept(t, store, user)) != before {
		t.Fatal("files were deleted")
	}
}

// A remembered session is not enough for what can't be undone.
func TestAnEndedSessionDeletesNothing(t *testing.T) {
	store := testStore(t)
	am := &accounts{}
	user := fmt.Sprintf("ended-%d", time.Now().UnixNano())
	c := as(t, New(store, "", signInWith(t, am)), user)
	upload(c, "a", pdf.Sample(false))
	before := len(kept(t, store, user))
	am.signOut(user)
	c.call(http.MethodGet, "/api/pdfs", nil, http.StatusOK) // still remembered

	remove(c, "del-"+user, http.StatusUnauthorized)
	if len(kept(t, store, user)) != before || am.asked("check") != 0 {
		t.Fatal("an ended session got through")
	}
}

func TestDeletingMyAccountDeletesOnlyMine(t *testing.T) {
	store := testStore(t)
	am := &accounts{}
	s := New(store, "", signInWith(t, am))
	nonce := fmt.Sprint(time.Now().UnixNano())
	aliceID, bobID := "alice-"+nonce, "bob-"+nonce
	alice, bob := as(t, s, aliceID), as(t, s, bobID)
	fillAccount(t, alice, store, aliceID)
	fillAccount(t, bob, store, bobID)
	bobs := strings.Join(kept(t, store, bobID), "\n")

	// Nothing in the request says whose: only the session and the proof do.
	alice.call(http.MethodPost, "/api/me/delete-account?user="+bobID+"&id="+bobID,
		map[string]string{"token": "del-" + aliceID, "userId": bobID}, http.StatusNoContent)

	if left := kept(t, store, aliceID); len(left) != 0 {
		t.Fatalf("alice still has %v", left)
	}
	if !am.gone(aliceID) || am.gone(bobID) {
		t.Fatalf("accounts deleted: %v", am.deleted)
	}
	if got := strings.Join(kept(t, store, bobID), "\n"); got != bobs {
		t.Fatalf("bob had:\n%s\nand now has:\n%s", bobs, got)
	}
}

// nameless signs everyone in without saying who they are.
type nameless struct{ auth.Open }

func (nameless) Config() *auth.Config {
	return &auth.Config{URL: "http://auth.invalid", AppID: "tiny-pdf"}
}

// Without a user of one's own, the caller's files are the whole store.
func TestThereIsNoAccountToDeleteWithoutAUser(t *testing.T) {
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

			says(t, remove(c, "del-anyone", http.StatusForbidden), "There is no account to delete without sign-in.")
			if after := len(kept(t, store, "")); after != before || after < 3 {
				t.Fatalf("%d files, had %d", after, before)
			}
		})
	}
}

// stuckStore can't delete the PDFs themselves while stuck.
type stuckStore struct {
	storage.Storage
	stuck *atomic.Bool
}

func (s stuckStore) Delete(ctx context.Context, key string) error {
	if s.stuck.Load() && strings.HasSuffix(key, "-stuck.pdf") && !strings.Contains(key, "/history/") {
		return errors.New(secret)
	}
	return s.Storage.Delete(ctx, key)
}

func TestTheAccountStaysWhileAFileCannotBeDeleted(t *testing.T) {
	store := testStore(t)
	am := &accounts{}
	user := fmt.Sprintf("stuck-%d", time.Now().UnixNano())
	var stuck atomic.Bool
	stuck.Store(true)
	c := as(t, New(stuckStore{store, &stuck}, "", signInWith(t, am)), user)
	// The one that stays sorts before the other, so more is deleted after it.
	left := upload(c, "stuck", pdf.Sample(false))
	time.Sleep(2 * time.Millisecond) // ids are timestamps: keep them apart
	upload(c, "free", pdf.Sample(false))

	says(t, remove(c, "del-"+user, http.StatusBadGateway),
		"Some of your files couldn’t be deleted, so your account is still there. Try again.")
	if got := kept(t, store, user); len(got) != 1 || !strings.HasSuffix(got[0], left) {
		t.Fatalf("left %v, want only %s", got, left)
	}
	if am.asked("finish") != 0 || am.gone(user) {
		t.Fatal("the account was deleted with files left")
	}

	stuck.Store(false)
	remove(c, "del-"+user, http.StatusNoContent)
	if got := kept(t, store, user); len(got) != 0 || !am.gone(user) {
		t.Fatalf("retry left %v, account gone: %v", got, am.gone(user))
	}
}

func TestSuccessIsOnlyReportedWhenConfirmed(t *testing.T) {
	quickly(t)
	unconfirmed := "Your files were deleted, but we couldn’t confirm that your account was. Try again."
	for _, tt := range []struct {
		name    string
		answers []amAnswer
		status  int
		asked   int
	}{
		{"refused", []amAnswer{{status: 400, body: `{"code":"INVALID_TOKEN"}`}}, 502, 1},
		{"session ended at Auth Manager", []amAnswer{{status: 401}}, 502, 1},
		{"never answers", []amAnswer{{}, {status: 500}, {status: 200, body: "<html>"}}, 502, 3},
		{"another account", []amAnswer{{status: 200, body: `{"userId":"someone","status":"deleted"}`}}, 502, 1},
		{"still pending", []amAnswer{{status: 200, body: `{"userId":"USER","status":"pending"}`}}, 502, 1},
		{"answer lost once", []amAnswer{{deletes: true}}, 204, 2},
		{"refused after no answer", []amAnswer{{}, {status: 400, body: `{"code":"INVALID_TOKEN"}`}}, 502, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := testStore(t)
			am := &accounts{}
			user := fmt.Sprintf("confirm-%d", time.Now().UnixNano())
			c := as(t, New(store, "", signInWith(t, am)), user)
			upload(c, "a", pdf.Sample(false))
			for i := range tt.answers {
				tt.answers[i].body = strings.ReplaceAll(tt.answers[i].body, "USER", user)
			}
			am.fail("finish", tt.answers...)

			body := remove(c, "del-"+user, tt.status)
			if tt.status == http.StatusBadGateway {
				mentions(t, body, unconfirmed)
				mentions(t, body, `"unconfirmed":true`)
			}
			if got := am.asked("finish"); got != tt.asked {
				t.Fatalf("finish asked %d times, want %d", got, tt.asked)
			}
		})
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

// removal is a request to delete the account, sent in process so that its
// context can be ended.
func removal(ctx context.Context, user string) *http.Request {
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/me/delete-account",
		strings.NewReader(`{"token":"del-`+user+`"}`))
	r.Header.Set("Authorization", "Bearer "+user)
	return r
}

func TestAClosedPageDoesNotStopTheRemovalHalfway(t *testing.T) {
	store := testStore(t)
	am := &accounts{}
	user := fmt.Sprintf("leaving-%d", time.Now().UnixNano())
	leave := context.CancelFunc(func() {})
	s := New(leftStore{store, &leave}, "", signInWith(t, am))
	c := as(t, s, user)
	upload(c, "a", pdf.Sample(false))
	upload(c, "b", pdf.Sample(false))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	leave = cancel
	s.ServeHTTP(httptest.NewRecorder(), removal(ctx, user))

	if left := kept(t, store, user); len(left) != 0 || !am.gone(user) {
		t.Fatalf("left %v, account gone: %v", left, am.gone(user))
	}
}

func TestDeletingMyAccountWaitsForMyOtherChanges(t *testing.T) {
	store := testStore(t)
	am := &accounts{}
	user := fmt.Sprintf("busy-%d", time.Now().UnixNano())
	s := New(store, "", signInWith(t, am))
	upload(as(t, s, user), "a", pdf.Sample(false))
	before := len(kept(t, store, user))

	done, ok := s.edits.take(context.Background(), user)
	if !ok {
		t.Fatal("no turn")
	}
	defer done()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, removal(ctx, user))

	if w.Code != http.StatusServiceUnavailable || len(kept(t, store, user)) != before || am.asked("check") != 0 {
		t.Fatalf("answered %d while a change was running", w.Code)
	}
}

// A session is remembered for a minute, which must not outlive the account.
func TestADeletedAccountStoresNothingMore(t *testing.T) {
	store := testStore(t)
	user := fmt.Sprintf("gone-%d", time.Now().UnixNano())
	s := New(store, "", signIn(t))
	c := as(t, s, user)
	upload(c, "a", pdf.Sample(false))
	// A tool that was already running when the account was deleted.
	tool := &inTurn{Storage: s.store, turns: &s.edits, owner: user}
	defer tool.release()

	remove(c, "del-"+user, http.StatusNoContent)

	c.call(http.MethodGet, "/api/pdfs", nil, http.StatusUnauthorized)
	c.call(http.MethodPost, "/api/pdfs?name=b.pdf", pdf.Sample(false), http.StatusUnauthorized)
	owned := storage.WithOwner(context.Background(), user)
	if err := tool.Put(owned, "1-late.pdf", []byte("%PDF-")); err == nil {
		t.Fatal("a running tool stored a file")
	}
	if left := kept(t, store, user); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

// heldStore keeps the first deletion waiting until it is let go.
type heldStore struct {
	storage.Storage
	reached, free chan struct{}
	once          *sync.Once
}

func (s heldStore) Delete(ctx context.Context, key string) error {
	s.once.Do(func() { close(s.reached); <-s.free })
	return s.Storage.Delete(ctx, key)
}

func TestAChangeThatWasWaitingStoresNothing(t *testing.T) {
	store := testStore(t)
	user := fmt.Sprintf("waiting-%d", time.Now().UnixNano())
	held := heldStore{store, make(chan struct{}), make(chan struct{}), &sync.Once{}}
	s := New(held, "", signIn(t))
	c := as(t, s, user)
	upload(c, "a", pdf.Sample(false))

	var running sync.WaitGroup
	running.Add(2)
	removed, uploaded := httptest.NewRecorder(), httptest.NewRecorder()
	go func() {
		defer running.Done()
		s.ServeHTTP(removed, removal(context.Background(), user))
	}()
	<-held.reached
	go func() {
		defer running.Done()
		r := httptest.NewRequest(http.MethodPost, "/api/pdfs?name=b.pdf", bytes.NewReader(pdf.Sample(false)))
		r.Header.Set("Authorization", "Bearer "+user)
		s.ServeHTTP(uploaded, r)
	}()
	for waiting := 0; waiting < 2; time.Sleep(time.Millisecond) {
		s.edits.mu.Lock()
		waiting = s.edits.keys[user].waiting
		s.edits.mu.Unlock()
	}
	close(held.free)
	running.Wait()

	if removed.Code != http.StatusNoContent || uploaded.Code != http.StatusServiceUnavailable {
		t.Fatalf("removal = %d, upload = %d", removed.Code, uploaded.Code)
	}
	if left := kept(t, store, user); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

// When the account turns out to be there still, it works as before.
func TestAnAccountThatSurvivedWorksAgain(t *testing.T) {
	am := &accounts{}
	user := fmt.Sprintf("survived-%d", time.Now().UnixNano())
	c := as(t, New(testStore(t), "", signInWith(t, am)), user)
	am.fail("finish", amAnswer{status: 400, body: `{"code":"INVALID_TOKEN"}`})
	remove(c, "del-"+user, http.StatusBadGateway)

	upload(c, "a", pdf.Sample(false))
}

// A request may only undo the closing it saw, not one made while it was asking.
func TestAnOlderClosingDoesNotReopenANewerOne(t *testing.T) {
	var edits turns
	edits.close("u")
	seen := edits.closing("u")
	edits.close("u")
	edits.reopen("u", seen)
	if _, ok := edits.take(context.Background(), "u"); ok {
		t.Fatal("the newer closing was undone")
	}
}

// slowVerifier holds back the answer of one fresh session check until let go.
type slowVerifier struct {
	auth.Verifier
	hold            *atomic.Bool
	answered, letGo chan struct{}
}

func (v slowVerifier) VerifyFresh(ctx context.Context, token string) (*auth.Session, error) {
	s, err := v.Verifier.VerifyFresh(ctx, token)
	if v.hold.CompareAndSwap(true, false) {
		close(v.answered)
		<-v.letGo
	}
	return s, err
}

// A session check answered before the deletion, and read after it, must not
// open the account again.
func TestALateSessionCheckDoesNotReopenADeletedAccount(t *testing.T) {
	store := testStore(t)
	user := fmt.Sprintf("late-%d", time.Now().UnixNano())
	v := slowVerifier{signIn(t), &atomic.Bool{}, make(chan struct{}), make(chan struct{})}
	s := New(store, "", v)
	c := as(t, s, user)
	upload(c, "a", pdf.Sample(false)) // the session is remembered from here on

	v.hold.Store(true)
	late := httptest.NewRecorder()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		r := httptest.NewRequest(http.MethodPost, "/api/me/delete-account", strings.NewReader(`{"token":"made-up"}`))
		r.Header.Set("Authorization", "Bearer "+user)
		s.ServeHTTP(late, r)
	}()
	<-v.answered
	remove(c, "del-"+user, http.StatusNoContent)
	close(v.letGo)
	<-finished

	if late.Code != http.StatusUnauthorized {
		t.Fatalf("the late request = %d, want 401", late.Code)
	}
	c.call(http.MethodPost, "/api/pdfs?name=b.pdf", pdf.Sample(false), http.StatusUnauthorized)
	if left := kept(t, store, user); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}
