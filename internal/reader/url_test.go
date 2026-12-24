package reader_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LinPr/sqltui/internal/reader"
)

func TestIsURL(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"http://example.com/a.csv", true},
		{"https://example.com/a.csv", true},
		{"HTTPS://EXAMPLE.COM/A.CSV", true},
		{"ftp://example.com/a.csv", false},
		{"/tmp/a.csv", false},
		{"a.csv", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := reader.IsURL(tt.in); got != tt.want {
			t.Errorf("IsURL(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestFromURL(t *testing.T) {
	const body = "a,b\n1,2\n"
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.UserAgent()
		w.Write([]byte(body))
	}))
	defer srv.Close()

	src, err := reader.FromURL(srv.URL + "/data.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(src.LocalPath)

	if gotUA != "sqltui" {
		t.Errorf("user agent = %q, want %q", gotUA, "sqltui")
	}
	if !src.URL || src.Stdin {
		t.Errorf("source flags = %+v, want URL=true Stdin=false", src)
	}
	if src.Path != srv.URL+"/data.csv" {
		t.Errorf("Path = %q", src.Path)
	}
	b, err := src.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != body {
		t.Errorf("downloaded = %q, want %q", b, body)
	}
	if src.Name() != "data" {
		t.Errorf("Name() = %q, want %q", src.Name(), "data")
	}
}

func TestFromURLHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	if _, err := reader.FromURL(srv.URL + "/missing.csv"); err == nil {
		t.Fatal("want error on 404")
	}
}

// TestFromURLSizeLimit verifies both the Content-Length fast path and the
// streamed-body guard (when the header lies or is absent).
func TestFromURLSizeLimit(t *testing.T) {
	reader.SetMaxURLBytes(16)
	t.Cleanup(func() { reader.SetMaxURLBytes(0) })

	cases := []struct {
		name     string
		declared int64
		body     string
	}{
		{"content-length", 64, "a,b\n1,2\n3,4\n"},
		{"body-exceeds", -1, "a,b\n1,2\n3,4\n5,6\n7,8\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.declared >= 0 {
					w.Header().Set("Content-Length", "64")
					w.WriteHeader(http.StatusOK)
				} else {
					// Force chunked framing: no Content-Length header.
					w.(http.Flusher).Flush()
				}
				w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			src, err := reader.FromURL(srv.URL + "/big.csv")
			if err == nil {
				src.Cleanup()
				t.Fatal("want error for oversized response")
			}
			if !strings.Contains(err.Error(), "too large") {
				t.Fatalf("error = %q, want size-limit error", err)
			}
		})
	}

	// A response exactly at the limit still succeeds.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("1234567890123456"))
	}))
	defer srv.Close()
	src, err := reader.FromURL(srv.URL + "/ok.csv")
	if err != nil {
		t.Fatalf("exact-limit response rejected: %v", err)
	}
	defer src.Cleanup()
	b, err := src.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "1234567890123456" {
		t.Errorf("downloaded = %q", b)
	}
}
func TestFromURLFollowsRedirect(t *testing.T) {
	const body = "x\n1\n"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, srv.URL+"/final", http.StatusFound)
			return
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()

	src, err := reader.FromURL(srv.URL + "/start")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(src.LocalPath)
	b, _ := src.Bytes()
	if string(b) != body {
		t.Errorf("downloaded = %q, want %q", b, body)
	}
}

func TestDetectURLWithQuery(t *testing.T) {
	tests := []struct {
		path string
		want reader.Format
	}{
		{"https://example.com/data.csv?token=abc", reader.FormatCSV},
		{"https://example.com/data.parquet?a=1&b=2", reader.FormatParquet},
		{"https://example.com/data.json#frag", reader.FormatJSON},
		{"https://example.com/data", ""},
		{"local.csv?token=x", ""}, // local names keep their '?' verbatim
		{"plain.csv", reader.FormatCSV},
	}
	for _, tt := range tests {
		if got := reader.Detect(tt.path); got != tt.want {
			t.Errorf("Detect(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}

func TestSourceCleanup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("x\n1\n"))
	}))
	defer srv.Close()

	src, err := reader.FromURL(srv.URL + "/data.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src.LocalPath); err != nil {
		t.Fatalf("spool file missing before cleanup: %v", err)
	}
	src.Cleanup()
	if _, err := os.Stat(src.LocalPath); !os.IsNotExist(err) {
		t.Errorf("spool file still present after cleanup: %v", err)
	}

	// Cleanup on a plain file source must not delete the file.
	local := fixtureFileForCleanup(t)
	fsrc, err := reader.FromFile(local)
	if err != nil {
		t.Fatal(err)
	}
	fsrc.Cleanup()
	if _, err := os.Stat(local); err != nil {
		t.Errorf("local file removed by cleanup: %v", err)
	}
}

func fixtureFileForCleanup(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "keep.csv")
	if err := os.WriteFile(p, []byte("a\n1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
