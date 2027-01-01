package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"tinypdf/internal/storage"
)

// removeMyData deletes every file the caller keeps here: DELETE /api/me. The
// session alone says whose files. The sign-in account belongs to Auth Manager
// and stays, as do the copies saved to the bucket.
func (s *Server) removeMyData(w http.ResponseWriter, r *http.Request) {
	owner, _ := storage.Owner(r.Context())
	// Without an owner, the files in reach are the whole store.
	if s.auth.Config() == nil || owner == "" {
		fail(w, http.StatusForbidden, "There is no account to remove without sign-in.")
		return
	}
	done, ok := s.edits.take(r.Context(), owner)
	if !ok {
		fail(w, http.StatusServiceUnavailable, busy)
		return
	}
	defer done()
	// Once started it is not left halfway, even if the page is closed.
	ctx := context.WithoutCancel(r.Context())
	objs, err := s.store.List(ctx, "")
	if err != nil {
		storeFail(w, err)
		return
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
		failCause(w, http.StatusBadGateway, "Some of your files couldn’t be deleted. Try again.",
			fmt.Errorf("%d of %d files not deleted, the last: %w", failed, len(objs), cause))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
