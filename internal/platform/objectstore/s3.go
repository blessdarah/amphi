// Package objectstore is private S3-compatible storage (ADR-011): presigned PUT and GET, and a
// size check. Signed with AWS Signature V4 using only the standard library.
package objectstore

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Config is where the bucket is.
type Config struct {
	Endpoint, Region, Bucket, AccessKey, SecretKey string
}

// S3 signs requests for one bucket, addressed by path.
type S3 struct {
	cfg    Config
	client *http.Client
	now    func() time.Time
}

func New(cfg Config) *S3 {
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	return &S3{cfg: cfg, client: &http.Client{Timeout: 10 * time.Second}, now: time.Now}
}

// PresignPut is a URL the client uploads to directly. The Content-Type must match.
func (s *S3) PresignPut(key, contentType string, ttl time.Duration) (string, error) {
	return s.presign(http.MethodPut, key, ttl, map[string]string{"content-type": contentType})
}

// PresignGet is a short-lived read link.
func (s *S3) PresignGet(key string, ttl time.Duration) (string, error) {
	return s.presign(http.MethodGet, key, ttl, nil)
}

// UploadTimeout bounds one Put: generous, since a month's archive can be large, but finite, so a
// bucket that accepts the connection and never answers fails the upload (logged, retried on the
// next run) instead of stalling the audit jobs forever.
const UploadTimeout = 30 * time.Minute

// Put uploads an object of a known size (the audit archive), within UploadTimeout.
func (s *S3) Put(ctx context.Context, key, contentType string, body io.Reader, size int64) error {
	ctx, cancel := context.WithTimeout(ctx, UploadTimeout)
	defer cancel()
	u, err := s.presign(http.MethodPut, key, UploadTimeout, map[string]string{"content-type": contentType})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, body)
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", contentType)
	res, err := (&http.Client{Timeout: UploadTimeout}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("objectstore: put answered %d", res.StatusCode)
	}
	return nil
}

// Get streams an object (audit-prune reads an archive back to check its hash); false when there
// is no such object. The caller closes the body. ctx bounds it.
func (s *S3) Get(ctx context.Context, key string) (io.ReadCloser, bool, error) {
	u, err := s.presign(http.MethodGet, key, UploadTimeout, nil)
	if err != nil {
		return nil, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, false, err
	}
	res, err := (&http.Client{Timeout: UploadTimeout}).Do(req)
	if err != nil {
		return nil, false, err
	}
	switch res.StatusCode {
	case http.StatusOK:
		return res.Body, true, nil
	case http.StatusNotFound:
		_ = res.Body.Close()
		return nil, false, nil
	}
	_ = res.Body.Close()
	return nil, false, fmt.Errorf("objectstore: get answered %d", res.StatusCode)
}

// Size reports an object's size; false when there is no such object.
func (s *S3) Size(ctx context.Context, key string) (int64, bool, error) {
	u, err := s.presign(http.MethodHead, key, time.Minute, nil)
	if err != nil {
		return 0, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return 0, false, err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK:
		return res.ContentLength, true, nil
	case http.StatusNotFound:
		return 0, false, nil
	}
	return 0, false, fmt.Errorf("objectstore: head answered %d", res.StatusCode)
}

func (s *S3) presign(method, key string, ttl time.Duration, headers map[string]string) (string, error) {
	if s.cfg.Endpoint == "" || s.cfg.AccessKey == "" || s.cfg.SecretKey == "" {
		return "", errors.New("objectstore: not configured")
	}
	base, err := url.Parse(s.cfg.Endpoint)
	if err != nil {
		return "", err
	}
	now := s.now().UTC()
	stamp, day := now.Format("20060102T150405Z"), now.Format("20060102")
	scope := day + "/" + s.cfg.Region + "/s3/aws4_request"

	all := map[string]string{"host": base.Host}
	for k, v := range headers {
		all[k] = v
	}
	names := make([]string, 0, len(all))
	for k := range all {
		names = append(names, k)
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, k := range names {
		canonHeaders.WriteString(k + ":" + strings.TrimSpace(all[k]) + "\n")
	}
	signed := strings.Join(names, ";")

	path := "/" + encode(s.cfg.Bucket, false) + "/" + encode(key, true)
	q := map[string]string{
		"X-Amz-Algorithm":     "AWS4-HMAC-SHA256",
		"X-Amz-Credential":    s.cfg.AccessKey + "/" + scope,
		"X-Amz-Date":          stamp,
		"X-Amz-Expires":       fmt.Sprint(int(ttl.Seconds())),
		"X-Amz-SignedHeaders": signed,
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, encode(k, false)+"="+encode(q[k], false))
	}
	query := strings.Join(parts, "&")

	request := strings.Join([]string{method, path, query, canonHeaders.String(), signed, "UNSIGNED-PAYLOAD"}, "\n")
	digest := sha256.Sum256([]byte(request))
	toSign := strings.Join([]string{"AWS4-HMAC-SHA256", stamp, scope, hex.EncodeToString(digest[:])}, "\n")

	k := mac([]byte("AWS4"+s.cfg.SecretKey), day)
	k = mac(k, s.cfg.Region)
	k = mac(k, "s3")
	k = mac(k, "aws4_request")
	return s.cfg.Endpoint + path + "?" + query + "&X-Amz-Signature=" + hex.EncodeToString(mac(k, toSign)), nil
}

func mac(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

// encode is SigV4's URI encoding; keepSlash leaves path separators alone.
func encode(s string, keepSlash bool) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '.', c == '_', c == '~':
			b.WriteByte(c)
		case c == '/' && keepSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
