package reader

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// urlTimeout bounds a whole download.
const urlTimeout = 60 * time.Second

// maxURLBytes caps how much a URL download may spool to disk before failing.
// It matches the default --max-bytes load ceiling so an unbounded response
// cannot exhaust the temp disk; Content-Length is checked before creating the
// spool file and the body is bounded in case the header is absent or wrong.
var maxURLBytes int64 = 1 << 30 // 1 GiB

// SetMaxURLBytes overrides the URL download cap (0 restores the default).
// Exposed for tests that need to exercise the size guard without a 1 GiB body.
func SetMaxURLBytes(n int64) {
	if n <= 0 {
		maxURLBytes = 1 << 30
		return
	}
	maxURLBytes = n
}

// IsURL reports whether s looks like an http(s) URL.
func IsURL(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// FromURL downloads an http(s) URL to a temporary file and wraps it in a
// Source. Redirects are followed; the request carries a plain user agent.
func FromURL(rawurl string) (*Source, error) {
	client := &http.Client{Timeout: urlTimeout}
	req, err := http.NewRequest(http.MethodGet, rawurl, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "sqltui")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", rawurl, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download %s: %s", rawurl, resp.Status)
	}
	if resp.ContentLength > maxURLBytes {
		return nil, fmt.Errorf("download %s: response too large (%d bytes > %d)", rawurl, resp.ContentLength, maxURLBytes)
	}

	tmp, err := os.CreateTemp("", "sqltui-url-*")
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, maxURLBytes+1))
	if err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return nil, fmt.Errorf("download %s: %w", rawurl, err)
	}
	if n > maxURLBytes {
		tmp.Close()
		os.Remove(tmp.Name())
		return nil, fmt.Errorf("download %s: response too large (> %d bytes)", rawurl, maxURLBytes)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	return &Source{Path: rawurl, LocalPath: tmp.Name(), URL: true}, nil
}
