package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"tinypdf/internal/auth"
	"tinypdf/internal/storage"
)

// Deleting an account takes the files kept here and the sign-in account at Auth
// Manager, which all the apps share. The page confirms the password with Auth
// Manager and sends the deletion token it got, which is the proof: a session
// alone deletes nothing. The files go first, as without the account nobody
// could sign in to try again. Copies saved to the bucket stay.

const deleteAccountPath = "/api/me/delete-account"

// deleteAccount is POST /api/me/delete-account {"token"}. The session says who,
// and the token must be for the same account.
func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request) {
	owner, _ := storage.Owner(r.Context())
	// Without an owner, the files in reach are the whole store.
	if s.auth.Config() == nil || owner == "" {
		fail(w, http.StatusForbidden, "There is no account to delete without sign-in.")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDeletionBody)).Decode(&body)
	if err != nil || body.Token == "" || len(body.Token) > maxDeletionToken {
		fail(w, http.StatusBadRequest, "Enter your password again to delete your account. Nothing was deleted.")
		return
	}
	done, ok := s.edits.take(r.Context(), owner)
	if !ok {
		fail(w, http.StatusServiceUnavailable, busy)
		return
	}
	defer done()

	userID, err := s.auth.CheckDeletion(r.Context(), body.Token)
	if err != nil {
		proofFail(w, err)
		return
	}
	if userID != owner {
		fail(w, http.StatusForbidden, "That confirmation is for another account. Nothing was deleted.")
		return
	}
	// Once started it is not left halfway, even if the page is closed.
	ctx := context.WithoutCancel(r.Context())
	if !s.deleteFiles(ctx, w, owner) {
		return
	}
	err = s.finishDeletion(ctx, body.Token, owner)
	// Whatever came of it the account may be gone, and what was stored for it
	// from now on nobody could reach. Closed before the turn is handed on; a
	// request with a session that is still alive opens it again, see route.
	s.edits.close(owner)
	if err != nil {
		// A refusal after an attempt with no answer proves nothing, so every
		// failure says the same.
		failUnconfirmed(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// proofFail answers for a deletion token that could not be checked.
func proofFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrBadProof):
		fail(w, http.StatusForbidden, "Your confirmation has expired. Enter your password again. Nothing was deleted.")
	case errors.Is(err, auth.ErrProtected):
		fail(w, http.StatusForbidden, "This account is protected and can’t be deleted here. Nothing was deleted.")
	case errors.Is(err, auth.ErrRateLimited):
		fail(w, http.StatusTooManyRequests, "Too many tries. Wait a minute and try again. Nothing was deleted.")
	case errors.Is(err, auth.ErrNotSupported):
		failCause(w, http.StatusServiceUnavailable, "Accounts can’t be deleted yet. Nothing was deleted.", err)
	default:
		failCause(w, http.StatusBadGateway, "We couldn’t reach Auth Manager. Nothing was deleted.", err)
	}
}

// deleteFiles deletes every file of owner, who is the one of ctx. It answers
// and reports false when some may be left.
func (s *Server) deleteFiles(ctx context.Context, w http.ResponseWriter, owner string) bool {
	objs, err := s.store.List(ctx, "")
	if err != nil {
		storeFail(w, err)
		return false
	}
	failed := 0
	var cause error
	for _, o := range objs {
		if err := s.store.Delete(ctx, o.Key); err != nil && !errors.Is(err, storage.ErrNotFound) {
			failed, cause = failed+1, err
		}
	}
	s.upMu.Lock()
	for k, u := range s.recent {
		if u.owner == owner {
			delete(s.recent, k) // sending the same file again is a new file
		}
	}
	s.upMu.Unlock()
	if failed > 0 {
		failCause(w, http.StatusBadGateway, "Some of your files couldn’t be deleted, so your account is still there. Try again.",
			fmt.Errorf("%d of %d files not deleted, the last: %w", failed, len(objs), cause))
		return false
	}
	return true
}

// finishDeletion deletes the account, asking again while the outcome is unknown.
func (s *Server) finishDeletion(ctx context.Context, token, owner string) error {
	for attempt := 1; ; attempt++ {
		userID, err := s.auth.FinishDeletion(ctx, token)
		switch {
		case err == nil && userID != owner:
			return errors.New("auth manager: another account was named")
		case err == nil, errors.Is(err, auth.ErrRefused), attempt == finishAttempts:
			return err
		}
		time.Sleep(finishPause)
	}
}

// failUnconfirmed tells the page that the account may or may not be gone.
func failUnconfirmed(w http.ResponseWriter, err error) {
	log.Printf("cause: %v", err)
	reply(w, http.StatusBadGateway, map[string]any{
		"error":       "Your files were deleted, but we couldn’t confirm that your account was. Try again.",
		"unconfirmed": true,
	})
}
