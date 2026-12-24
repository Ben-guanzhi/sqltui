// Package redact masks passwords and credentials in DSN strings, log lines
// and error messages. It never logs or returns the original secret.
package redact

import (
	"bytes"
	"io"
	"regexp"
	"strings"
	"sync"
)

var (
	reURLPass    = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^:/@\s]+):([^@\s]+)@`)
	reMyPass     = regexp.MustCompile(`([^\s:@/]+):([^@\s]+)@(tcp|unix)\(`)
	reOraclePass = regexp.MustCompile(`^([^/\s@]+)/([^@\s]+)@(.+)$`)
	reKeyPass    = regexp.MustCompile(`(?i)(password|passwd|pwd|pass)\s*=\s*([^\s;&]+)`)
)

// MaskDSN masks a DSN password while keeping user/host/port/db visible.
// Recognised forms include MySQL classic/URL, PostgreSQL/SQL Server/Oracle
// URLs and libpq-style key=value strings. Unknown input yields a constant
// redacted marker rather than echoing a possible secret.
func MaskDSN(dsn string) string {
	s := strings.TrimSpace(dsn)
	if s == "" {
		return "<dsn redacted>"
	}
	// URL forms: scheme://<user>:<pass>@host...
	if m := reURLPass.FindStringSubmatch(s); m != nil {
		return reURLPass.ReplaceAllString(s, "${1}${2}:***@")
	}
	// MySQL classic: <user>:<pass>@tcp(host:port)/db or @unix(/path)/db
	if strings.Contains(s, "@tcp(") || strings.Contains(s, "@unix(") {
		if m := reMyPass.FindStringSubmatch(s); m != nil {
			return reMyPass.ReplaceAllString(s, "${1}:***@${3}(")
		}
	}
	// Oracle easy connect: user/pass@host:port/service
	if strings.Contains(s, "/") && !strings.Contains(s, "://") && !strings.Contains(s, "=") {
		if m := reOraclePass.FindStringSubmatch(s); m != nil {
			return m[1] + "/***@" + m[3]
		}
	}
	// key=value form: host=... user=... password=... dbname=...
	if strings.Contains(s, "=") && reKeyPass.MatchString(s) {
		return reKeyPass.ReplaceAllString(s, "${1}=***")
	}
	// Bare <user>:<pass>@host (no scheme/tcp) fallback.
	if at := strings.LastIndex(s, "@"); at > 0 {
		head := s[:at]
		if colon := strings.Index(head, ":"); colon > 0 {
			return s[:colon+1] + "***" + s[at:]
		}
	}
	return "<dsn redacted>"
}

// RedactText masks DSN-looking secrets in arbitrary text.
func RedactText(s string) string {
	s = reURLPass.ReplaceAllString(s, "${1}${2}:***@")
	s = reMyPass.ReplaceAllString(s, "${1}:***@${3}(")
	s = reKeyPass.ReplaceAllString(s, "${1}=***")
	return s
}

// RedactingWriter wraps an io.Writer and masks credentials in every chunk.
type RedactingWriter struct {
	mu  sync.Mutex
	w   io.Writer
	buf bytes.Buffer
}

func NewRedactingWriter(w io.Writer) *RedactingWriter { return &RedactingWriter{w: w} }

func (r *RedactingWriter) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf.Write(p)
	for {
		data := r.buf.Bytes()
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		line := append([]byte(nil), data[:i]...)
		line = append(line, '\n')
		if _, err := r.w.Write([]byte(RedactText(string(line)))); err != nil {
			return 0, err
		}
		r.buf.Next(i + 1)
	}
	return len(p), nil
}

// Flush writes any buffered partial line through the redactor.
func (r *RedactingWriter) Flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.buf.Len() == 0 {
		return nil
	}
	_, err := r.w.Write([]byte(RedactText(r.buf.String())))
	r.buf.Reset()
	return err
}
