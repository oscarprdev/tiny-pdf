package api

import (
	"context"
	"net/http"

	"tinypdf/internal/auth"
)

// Who may do what. Every signed-in user works with their own files; only an
// admin, the app role given in Auth Manager, may also save one to the bucket.

const adminRole = "admin"

type adminKey struct{}

// withSession marks the request with what its session is allowed to do.
func withSession(ctx context.Context, sess *auth.Session) context.Context {
	return context.WithValue(ctx, adminKey{}, sess.Role == adminRole)
}

func isAdmin(r *http.Request) bool {
	admin, _ := r.Context().Value(adminKey{}).(bool)
	return admin
}

// adminOnly answers 403 unless the caller is an admin.
func adminOnly(w http.ResponseWriter, r *http.Request) bool {
	if isAdmin(r) {
		return true
	}
	fail(w, http.StatusForbidden, "Only an admin can save to the bucket.")
	return false
}

// me is about the caller: GET /api/me tells the UI what to offer them, and
// POST /api/me/delete-account deletes them, see account.go.
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == deleteAccountPath {
		if r.Method != http.MethodPost {
			fail(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		s.deleteAccount(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodDelete:
		// A page of an older version, which asks without any proof.
		fail(w, http.StatusGone, "Reload the page to delete your account.")
		return
	default:
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	admin := isAdmin(r)
	reply(w, http.StatusOK, map[string]bool{"admin": admin, "save": admin && s.saver.Available()})
}
