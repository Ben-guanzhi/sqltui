// Package history records a redacted, opt-out local query history.
package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/LinPr/sqltui/internal/redact"
)

type Entry struct {
	Time      string `json:"time"`
	Driver    string `json:"driver"`
	SQL       string `json:"sql"`
	RowCount  int    `json:"row_count"`
	Truncated bool   `json:"truncated"`
	ElapsedMs int64  `json:"elapsed_ms"`
	OK        bool   `json:"ok"`
}

// Disabled reports whether history recording is disabled. History is off by
// default; it must be explicitly enabled with SQLTUI_HISTORY=on.
func Disabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("SQLTUI_HISTORY")))
	if v == "on" || v == "1" || v == "true" || v == "yes" {
		return false
	}
	return true
}

// DefaultPath returns the per-user history file path.
func DefaultPath() (string, error) {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "sqltui", "history.ndjson"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "sqltui", "history.ndjson"), nil
}

// Append writes one redacted entry to path. It creates the directory with 0700
// and the file with 0600 permissions.
func Append(path string, e Entry) error {
	if Disabled() {
		return nil
	}
	e.Time = time.Now().UTC().Format(time.RFC3339)
	e.SQL = redact.RedactText(e.SQL)
	if len(e.SQL) > 2000 {
		e.SQL = e.SQL[:2000]
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(raw, '\n'))
	return err
}
