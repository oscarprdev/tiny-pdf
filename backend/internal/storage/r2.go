package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// R2Config holds Cloudflare R2 credentials. R2 speaks the S3 API, so requests
// are signed with AWS Signature V4 (region "auto").
type R2Config struct {
	AccountID       string
	AccessKeyID     string
	SecretAccessKey string
	Bucket          string
	Endpoint        string // optional, defaults to https://<account>.r2.cloudflarestorage.com
}

// R2 stores files in a Cloudflare R2 bucket using only net/http.
type R2 struct {
	cfg    R2Config
	client *http.Client
	region string
	now    func() time.Time
}

// NewR2 builds an R2 store. The HTTP client is injected so tests can stub it.
func NewR2(cfg R2Config, client *http.Client) *R2 {
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://" + cfg.AccountID + ".r2.cloudflarestorage.com"
	}
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	return &R2{cfg: cfg, client: client, region: "auto", now: time.Now}
}

func (r *R2) Name() string { return "r2:" + r.cfg.Bucket }

func (r *R2) List(ctx context.Context, prefix string) ([]Object, error) {
	var out []Object
	token := ""
	for {
		q := url.Values{"list-type": {"2"}}
		if prefix != "" {
			q.Set("prefix", prefix)
		}
		if token != "" {
			q.Set("continuation-token", token)
		}
		body, err := r.do(ctx, http.MethodGet, "", q, nil)
		if err != nil {
			return nil, err
		}
		var res struct {
			Contents []struct {
				Key          string
				Size         int64
				LastModified time.Time
			}
			IsTruncated           bool
			NextContinuationToken string
		}
		if err := xml.Unmarshal(body, &res); err != nil {
			return nil, fmt.Errorf("r2 list: %w", err)
		}
		for _, c := range res.Contents {
			out = append(out, Object{Key: c.Key, Size: c.Size, Updated: c.LastModified})
		}
		if !res.IsTruncated || res.NextContinuationToken == "" {
			break
		}
		token = res.NextContinuationToken
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (r *R2) Get(ctx context.Context, key string) ([]byte, error) {
	return r.do(ctx, http.MethodGet, key, nil, nil)
}

func (r *R2) Put(ctx context.Context, key string, data []byte) error {
	_, err := r.do(ctx, http.MethodPut, key, nil, data)
	return err
}

func (r *R2) Delete(ctx context.Context, key string) error {
	_, err := r.do(ctx, http.MethodDelete, key, nil, nil)
	return err
}

func (r *R2) do(ctx context.Context, method, key string, q url.Values, body []byte) ([]byte, error) {
	path := "/" + r.cfg.Bucket
	if key != "" {
		path += "/" + key
	}
	u, err := url.Parse(r.cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	rawQuery := canonicalQuery(q)
	full := u.Scheme + "://" + u.Host + uriEncode(path, false)
	if rawQuery != "" {
		full += "?" + rawQuery
	}
	req, err := http.NewRequestWithContext(ctx, method, full, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/pdf")
	}
	r.sign(req, path, rawQuery, body)

	res, err := r.client.Do(req)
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
		return nil, fmt.Errorf("r2 %s %s: %s: %s", method, key, res.Status, strings.TrimSpace(string(data)))
	}
	return data, nil
}

// sign adds AWS SigV4 headers (host, x-amz-content-sha256, x-amz-date).
func (r *R2) sign(req *http.Request, path, rawQuery string, body []byte) {
	t := r.now().UTC()
	amzDate := t.Format("20060102T150405Z")
	day := amzDate[:8]
	payloadHash := sha256Hex(body)
	host := req.URL.Host

	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	signed := "host;x-amz-content-sha256;x-amz-date"
	canonical := strings.Join([]string{
		req.Method,
		uriEncode(path, false),
		rawQuery,
		"host:" + host,
		"x-amz-content-sha256:" + payloadHash,
		"x-amz-date:" + amzDate,
		"",
		signed,
		payloadHash,
	}, "\n")
	scope := day + "/" + r.region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonical))

	key := hmacSHA256([]byte("AWS4"+r.cfg.SecretAccessKey), day)
	key = hmacSHA256(key, r.region)
	key = hmacSHA256(key, "s3")
	key = hmacSHA256(key, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(key, toSign))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		r.cfg.AccessKeyID, scope, signed, sig))
}

func canonicalQuery(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		for _, v := range q[k] {
			parts = append(parts, uriEncode(k, true)+"="+uriEncode(v, true))
		}
	}
	return strings.Join(parts, "&")
}

// uriEncode implements the RFC 3986 encoding SigV4 expects.
func uriEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}
