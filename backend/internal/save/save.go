// Package save puts a copy of a file where the user keeps their own files,
// under the file's own name. It is separate from storage, which holds
// tiny-pdf's working files under its own keys and formats. Each place a copy
// can go implements Target, and the server receives one through WithSaver.
package save

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrExists is returned when a file with the name is already there and replace is off.
	ErrExists = errors.New("save: a file with that name is already there")
	// ErrOff is returned when no place to save to is set up.
	ErrOff = errors.New("save: saving is not set up")
)

// Target is a place a copy of a file can be saved to.
type Target interface {
	// Save stores data as name. Without replace, a name that is taken gives ErrExists.
	Save(ctx context.Context, name, contentType string, data []byte, replace bool) error
	// Available tells whether saving works at all, so the UI can say so up front.
	Available() bool
}

// Off is the Target when nothing is set up: every save fails with ErrOff.
type Off struct{}

func (Off) Save(context.Context, string, string, []byte, bool) error { return ErrOff }
func (Off) Available() bool                                          { return false }

// Bucket saves to the root of a my-r2-bucket service
// (github.com/oscarprdev/my-r2-bucket), next to the files the user keeps
// there, so the copy shows in their bucket under its own name.
type Bucket struct {
	base   string
	key    string
	client *http.Client
}

// NewBucket builds a Bucket target. The HTTP client is injected so tests can stub it.
func NewBucket(serviceURL, apiKey string, client *http.Client) *Bucket {
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	return &Bucket{base: strings.TrimRight(serviceURL, "/"), key: apiKey, client: client}
}

func (b *Bucket) Available() bool { return true }

// Save uploads data to /v1/objects/{name}. The service refuses to overwrite
// with 409 when asked not to, which is how a taken name is found out.
func (b *Bucket) Save(ctx context.Context, name, contentType string, data []byte, replace bool) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("save: invalid name %q", name)
	}
	u := b.base + "/v1/objects/" + url.PathEscape(name) + "?overwrite=" + strconv.FormatBool(replace)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+b.key)
	req.Header.Set("Content-Type", contentType)
	res, err := b.client.Do(req)
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	switch {
	case res.StatusCode == http.StatusConflict:
		return ErrExists
	case res.StatusCode >= 300:
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		msg := strings.TrimSpace(string(body))
		if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
			msg = e.Error.Code + ": " + e.Error.Message
		}
		return fmt.Errorf("save: bucket %s: %s", res.Status, msg)
	}
	return nil
}
