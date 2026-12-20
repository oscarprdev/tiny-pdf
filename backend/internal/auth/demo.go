package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// ErrNoDemo means this deployment has no demo account.
var ErrNoDemo = errors.New("no demo account")

// Demo is the shared demo account: a normal Auth Manager user with a limited
// role. Its password never leaves the server. The page asks the backend to
// sign in and gets a token back.
type Demo interface {
	Available() bool
	// SignIn returns a bearer token for the demo user. origin is the browser's
	// Origin header, passed on so Auth Manager sees where the sign-in comes from.
	SignIn(ctx context.Context, origin string) (string, error)
}

// NoDemo is the strategy for deployments without a demo account.
type NoDemo struct{}

// Available reports that there is no demo account.
func (NoDemo) Available() bool { return false }

// SignIn always fails.
func (NoDemo) SignIn(context.Context, string) (string, error) { return "", ErrNoDemo }

// DemoAccount signs in the demo user through Auth Manager.
type DemoAccount struct {
	manager  *Manager
	email    string
	password string
}

// NewDemoAccount uses the manager's Auth Manager URL, app slug and HTTP client.
func NewDemoAccount(m *Manager, email, password string) *DemoAccount {
	return &DemoAccount{manager: m, email: email, password: password}
}

// Available reports that the demo account is configured.
func (*DemoAccount) Available() bool { return true }

// SignIn posts the demo credentials to Auth Manager and returns the session token.
func (d *DemoAccount) SignIn(ctx context.Context, origin string) (string, error) {
	body, err := json.Marshal(map[string]string{"email": d.email, "password": d.password})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.manager.cfg.URL+"/api/auth/sign-in/email", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-App-Id", d.manager.cfg.AppID)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := d.manager.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("auth manager: %w", err)
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("auth manager: demo sign-in answered %s", res.Status)
	}
	token := res.Header.Get("set-auth-token")
	if token == "" {
		return "", errors.New("auth manager: demo sign-in sent no token")
	}
	return token, nil
}
