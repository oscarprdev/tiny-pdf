package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// BucketConfig points at a my-r2-bucket service
// (github.com/oscarprdev/my-r2-bucket), an HTTP API in front of an R2 bucket.
type BucketConfig struct {
	URL    string // e.g. https://my-r2-bucket-production.up.railway.app
	APIKey string // one of the service's API_KEYS
	Folder string // every key is stored under this folder, so the bucket can be shared
}

// Bucket stores files through a my-r2-bucket service, so tiny-pdf needs an
// API key instead of R2 credentials.
type Bucket struct {
	base   string
	key    string
	folder string // "" or ending in "/"
	client *http.Client
}

// NewBucket builds a Bucket store. The HTTP client is injected so tests can stub it.
func NewBucket(cfg BucketConfig, client *http.Client) *Bucket {
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	folder := strings.Trim(cfg.Folder, "/")
	if folder != "" {
		folder += "/"
	}
	return &Bucket{base: strings.TrimRight(cfg.URL, "/"), key: cfg.APIKey, folder: folder, client: client}
}

func (b *Bucket) Name() string {
	host := b.base
	if u, err := url.Parse(b.base); err == nil && u.Host != "" {
		host = u.Host
	}
	return "bucket:" + host + "/" + b.folder
}

// List asks the service for the folder the prefix sits in, recursively,
// and keeps the keys that start with the prefix.
func (b *Bucket) List(ctx context.Context, prefix string) ([]Object, error) {
	full := b.folder + prefix
	q := url.Values{"recursive": {"true"}, "limit": {"1000"}}
	if dir := full[:strings.LastIndex(full, "/")+1]; dir != "" {
		q.Set("folder", dir)
	}
	var out []Object
	for {
		body, err := b.do(ctx, http.MethodGet, "/v1/objects?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		var res struct {
			Files []struct {
				Key          string    `json:"key"`
				Size         int64     `json:"size"`
				LastModified time.Time `json:"last_modified"`
			} `json:"files"`
			NextCursor string `json:"next_cursor"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return nil, fmt.Errorf("bucket list: %w", err)
		}
		for _, f := range res.Files {
			if strings.HasPrefix(f.Key, full) {
				out = append(out, Object{Key: strings.TrimPrefix(f.Key, b.folder), Size: f.Size, Updated: f.LastModified})
			}
		}
		if res.NextCursor == "" {
			break
		}
		q.Set("cursor", res.NextCursor)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (b *Bucket) Get(ctx context.Context, key string) ([]byte, error) {
	return b.do(ctx, http.MethodGet, b.objectPath(key), nil)
}

func (b *Bucket) Put(ctx context.Context, key string, data []byte) error {
	_, err := b.do(ctx, http.MethodPut, b.objectPath(key), data)
	return err
}

func (b *Bucket) Delete(ctx context.Context, key string) error {
	_, err := b.do(ctx, http.MethodDelete, b.objectPath(key), nil)
	return err
}

// objectPath escapes each segment of the key and keeps the slashes, which
// the service reads as folders.
func (b *Bucket) objectPath(key string) string {
	parts := strings.Split(b.folder+key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/v1/objects/" + strings.Join(parts, "/")
}

func (b *Bucket) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, b.base+path, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+b.key)
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/pdf")
	}
	res, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		msg := strings.TrimSpace(string(data))
		if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
			msg = e.Error.Code + ": " + e.Error.Message
		}
		return nil, fmt.Errorf("bucket %s %s: %s: %s", method, path, res.Status, msg)
	}
	return data, nil
}
