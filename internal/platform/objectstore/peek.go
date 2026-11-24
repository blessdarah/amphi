package objectstore

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Sniff is the content type of an object's first bytes: what the file is, not what the uploader
// said it was. False when there is no such object.
func (s *S3) Sniff(ctx context.Context, key string) (string, bool, error) {
	u, err := s.presign(http.MethodGet, key, time.Minute, nil)
	if err != nil {
		return "", false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Range", "bytes=0-511")
	res, err := s.client.Do(req)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK, http.StatusPartialContent:
	case http.StatusNotFound:
		return "", false, nil
	default:
		return "", false, fmt.Errorf("objectstore: get answered %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 512))
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(strings.SplitN(http.DetectContentType(b), ";", 2)[0]), true, nil
}
