// Package auth tells who is calling the API. Accounts live in Auth Manager
// (https://tiny-auth-manager.vercel.app), the Better Auth server shared by all
// the apps: the frontend signs in there, keeps the bearer token it gets back
// and sends it with every request. A Verifier turns that token into a Session.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Config is what the frontend needs to sign users in. It is published by
// /api/health so the UI needs no build-time settings.
type Config struct {
	URL   string `json:"url"`
	AppID string `json:"appId"`
}

// Session is who a bearer token belongs to.
type Session struct {
	UserID      string
	Email       string
	Name        string
	Role        string // role in this app, "" when the user is not a member yet
	Permissions []string

	expires time.Time // when Auth Manager ends it, zero when it doesn't say
}

// ErrUnauthorized means the token is missing, unknown or expired.
var ErrUnauthorized = errors.New("not signed in")

// Verifier is the strategy that checks tokens: Manager asks Auth Manager,
// Open lets everyone in (local development without an Auth Manager).
type Verifier interface {
	// Config is nil when no sign-in is needed.
	Config() *Config
	Verify(ctx context.Context, token string) (*Session, error)
	// VerifyFresh is Verify without anything remembered, for what can't be undone.
	VerifyFresh(ctx context.Context, token string) (*Session, error)
	// CheckDeletion and FinishDeletion delete accounts, see deletion.go.
	CheckDeletion(ctx context.Context, token string) (userID string, err error)
	FinishDeletion(ctx context.Context, token string) (userID string, err error)
}

// Open needs no sign-in.
type Open struct{}

// Config reports that no sign-in is needed.
func (Open) Config() *Config { return nil }

// Verify accepts anyone.
func (Open) Verify(context.Context, string) (*Session, error) { return &Session{Name: "anyone"}, nil }

// Manager checks tokens against Auth Manager's get-session endpoint and
// remembers the answers for a short while, so a busy editor doesn't call it
// on every keystroke.
type Manager struct {
	cfg    Config
	client *http.Client
	now    func() time.Time

	mu    sync.Mutex
	cache map[[sha256.Size]byte]entry
}

type entry struct {
	session *Session
	err     error
	until   time.Time
}

const (
	cacheOK  = time.Minute      // how long a live session is trusted without asking again
	cacheBad = 10 * time.Second // how long a rejected token stays rejected
	maxCache = 1000             // entries kept before the cache is emptied
)

// NewManager points at Auth Manager (no trailing slash) and this app's slug
// there, which goes out as the x-app-id header. A nil client gets a timeout.
func NewManager(url, appID string, client *http.Client) *Manager {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &Manager{
		cfg:    Config{URL: strings.TrimRight(url, "/"), AppID: appID},
		client: client,
		now:    time.Now,
		cache:  map[[sha256.Size]byte]entry{},
	}
}

// Config is what the frontend needs to sign in against this Auth Manager.
func (m *Manager) Config() *Config {
	cfg := m.cfg
	return &cfg
}

// Verify asks Auth Manager who the token belongs to.
func (m *Manager) Verify(ctx context.Context, token string) (*Session, error) {
	key := sha256.Sum256([]byte(token))
	if s, err, ok := m.cached(key); ok {
		return s, err
	}
	return m.VerifyFresh(ctx, token)
}

// VerifyFresh asks Auth Manager again and remembers the new answer.
func (m *Manager) VerifyFresh(ctx context.Context, token string) (*Session, error) {
	key := sha256.Sum256([]byte(token))
	s, err := m.lookup(ctx, token)
	// Only definite answers are remembered: an outage shouldn't lock anyone out.
	switch {
	case err == nil:
		// Never trusted past its own end.
		ttl := cacheOK
		if !s.expires.IsZero() {
			ttl = min(ttl, s.expires.Sub(m.now()))
		}
		m.remember(key, s, nil, ttl)
	case errors.Is(err, ErrUnauthorized):
		m.remember(key, nil, err, cacheBad)
	}
	return s, err
}

func (m *Manager) lookup(ctx context.Context, token string) (*Session, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.cfg.URL+"/api/auth/get-session", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-App-Id", m.cfg.AppID)
	req.Header.Set("Accept", "application/json")
	res, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth manager: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, ErrUnauthorized
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("auth manager: %s", res.Status)
	}

	// A signed-out token answers with a JSON null, which decodes to an empty body.
	var body struct {
		User *struct {
			ID    string `json:"id"`
			Email string `json:"email"`
			Name  string `json:"name"`
		} `json:"user"`
		Session *struct {
			ExpiresAt string `json:"expiresAt"`
		} `json:"session"`
		App *struct {
			Role        string   `json:"role"`
			Permissions []string `json:"permissions"`
		} `json:"app"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("auth manager: %w", err)
	}
	if body.User == nil || body.User.ID == "" {
		return nil, ErrUnauthorized
	}
	s := &Session{UserID: body.User.ID, Email: body.User.Email, Name: body.User.Name}
	if body.App != nil {
		s.Role, s.Permissions = body.App.Role, body.App.Permissions
	}
	// A date that can't be read is as if there were none: the minute still holds.
	if body.Session != nil {
		if at, err := time.Parse(time.RFC3339, body.Session.ExpiresAt); err == nil {
			if !m.now().Before(at) {
				return nil, ErrUnauthorized
			}
			s.expires = at
		}
	}
	return s, nil
}

func (m *Manager) cached(key [sha256.Size]byte) (*Session, error, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.cache[key]
	if !ok || !m.now().Before(e.until) {
		delete(m.cache, key)
		return nil, nil, false
	}
	return e.session, e.err, true
}

func (m *Manager) remember(key [sha256.Size]byte, s *Session, err error, ttl time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.cache) >= maxCache {
		m.cache = map[[sha256.Size]byte]entry{}
	}
	m.cache[key] = entry{session: s, err: err, until: m.now().Add(ttl)}
}

// Authenticate reads the bearer token of r and checks it. It returns the
// session, or the HTTP status and message to answer with.
func Authenticate(v Verifier, r *http.Request) (*Session, int, string) {
	return authenticate(v, r, v.Verify)
}

// AuthenticateFresh is Authenticate asking about the session again.
func AuthenticateFresh(v Verifier, r *http.Request) (*Session, int, string) {
	return authenticate(v, r, v.VerifyFresh)
}

func authenticate(v Verifier, r *http.Request, verify func(context.Context, string) (*Session, error)) (*Session, int, string) {
	if v.Config() == nil {
		s, _ := v.Verify(r.Context(), "")
		return s, 0, ""
	}
	token := BearerToken(r)
	if token == "" {
		return nil, http.StatusUnauthorized, "Sign in to use tiny-pdf."
	}
	s, err := verify(r.Context(), token)
	switch {
	case err == nil:
		return s, 0, ""
	case errors.Is(err, ErrUnauthorized):
		return nil, http.StatusUnauthorized, "Your session has ended. Sign in again."
	default:
		log.Print(err) // the cause stays here
		return nil, http.StatusBadGateway, "We couldn’t check your sign-in. Try again in a moment."
	}
}

// BearerToken takes the token from the Authorization header. It is never read
// from the address, which ends up in logs and in the browser's history.
func BearerToken(r *http.Request) string {
	if h := r.Header.Get("Authorization"); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}
