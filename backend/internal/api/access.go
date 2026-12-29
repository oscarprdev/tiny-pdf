package api

import (
	"context"
	"net/http"
	"strings"

	"tinypdf/internal/auth"
)

// Who may do what. Every signed-in user works with their own files; only an
// admin, the app role given in Auth Manager, may also save one to the bucket.
// The shared demo account is never an admin, whatever Auth Manager says.

const adminRole = "admin"

type adminKey struct{}

// withSession marks the request with what its session is allowed to do.
func (s *Server) withSession(ctx context.Context, sess *auth.Session) context.Context {
	demo := s.demo.Email()
	shared := demo != "" && strings.EqualFold(sess.Email, demo)
	return context.WithValue(ctx, adminKey{}, sess.Role == adminRole && !shared)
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

// me tells the UI what to offer the caller: GET /api/me.
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	admin := isAdmin(r)
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, map[string]bool{"admin": admin, "save": admin && s.saver.Available()})
}
