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

// Deleting an account takes a deletion token, which the page gets from Auth
// Manager with the current password. The server acts on it with the two calls
// below and never sees the password.

// ErrRefused matches every failure that says the request was not carried out.
// Any other failure leaves the outcome unknown.
var ErrRefused = errors.New("refused")

var (
	ErrBadProof     = fmt.Errorf("%w: the deletion token is not valid", ErrRefused)
	ErrProtected    = fmt.Errorf("%w: the account is protected", ErrRefused)
	ErrRateLimited  = fmt.Errorf("%w: too many tries", ErrRefused)
	ErrNotSupported = fmt.Errorf("%w: accounts can't be deleted", ErrRefused)
)

// CheckDeletion says which account a deletion token is for. It changes nothing.
// The account may be gone already.
func (m *Manager) CheckDeletion(ctx context.Context, token string) (string, error) {
	userID, status, err := m.deletion(ctx, "check", token)
	if err == nil && status != "pending" && status != "deleted" {
		err = fmt.Errorf("%w: auth manager: unknown deletion status", ErrRefused)
	}
	if err != nil {
		return "", err
	}
	return userID, nil
}

// FinishDeletion deletes the account of a deletion token. It succeeds only when
// Auth Manager confirms the account is gone, and may be repeated.
func (m *Manager) FinishDeletion(ctx context.Context, token string) (string, error) {
	userID, status, err := m.deletion(ctx, "finish", token)
	if err == nil && status != "deleted" {
		err = fmt.Errorf("%w: auth manager: the account was not deleted", ErrRefused)
	}
	if err != nil {
		return "", err
	}
	return userID, nil
}

// deletion calls one of the account-deletion endpoints. Neither the token nor
// what is answered ever goes into an error, as errors are logged.
func (m *Manager) deletion(ctx context.Context, step, token string) (userID, status string, err error) {
	sent, err := json.Marshal(map[string]string{"token": token})
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.cfg.URL+"/api/auth/account-deletion/"+step, bytes.NewReader(sent))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-App-Id", m.cfg.AppID)
	res, err := m.client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("auth manager: %w", err)
	}
	defer res.Body.Close()

	var body struct {
		UserID string `json:"userId"`
		Status string `json:"status"`
		Code   string `json:"code"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(res.Body, 4<<10)).Decode(&body)
	switch code := res.StatusCode; {
	case code == http.StatusOK && decodeErr == nil && body.UserID != "":
		return body.UserID, body.Status, nil
	case code == http.StatusBadRequest && body.Code == "INVALID_TOKEN":
		return "", "", ErrBadProof
	case code == http.StatusForbidden && body.Code == "ACCOUNT_PROTECTED":
		return "", "", ErrProtected
	case code == http.StatusTooManyRequests:
		return "", "", ErrRateLimited
	case code == http.StatusNotFound || code == http.StatusMethodNotAllowed:
		return "", "", ErrNotSupported
	case code >= 400 && code < 500:
		return "", "", fmt.Errorf("%w: auth manager: %s", ErrRefused, res.Status)
	default:
		return "", "", fmt.Errorf("auth manager: no usable answer, %s", res.Status)
	}
}

// Without sign-in there are no accounts.

// VerifyFresh is Verify: nothing is remembered.
func (o Open) VerifyFresh(ctx context.Context, token string) (*Session, error) {
	return o.Verify(ctx, token)
}

// CheckDeletion fails: there is no account.
func (Open) CheckDeletion(context.Context, string) (string, error) { return "", ErrNotSupported }

// FinishDeletion fails: there is no account.
func (Open) FinishDeletion(context.Context, string) (string, error) { return "", ErrNotSupported }
