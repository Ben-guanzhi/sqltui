package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LinPr/sqltui/internal/db/sqlitebe"
)

func openSQLiteBackendForTest(t *testing.T) *sqlitebe.Backend {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("create sqlite file: %v", err)
	}
	be, err := sqlitebe.Connect(sqlitebe.Config{FilePath: path})
	if err != nil {
		t.Fatalf("connect sqlite: %v", err)
	}
	t.Cleanup(func() { _ = be.Close() })
	return be
}

func TestSessionReadOnlySwitchAndWarnings(t *testing.T) {
	t.Run("default enforced leaves query warnings empty", func(t *testing.T) {
		t.Setenv(SessionReadOnlyEnv, "")
		be := openSQLiteBackendForTest(t)
		if err := applySessionReadOnly("sqlite", be); err != nil {
			t.Fatalf("applySessionReadOnly: %v", err)
		}
		if got := sessionReadOnlyFor(be); got != sessionReadOnlyEnforced {
			t.Fatalf("state = %q, want enforced", got)
		}
		if w := sessionReadOnlyWarnings(be); len(w) != 0 {
			t.Fatalf("unexpected warnings: %v", w)
		}
	})

	t.Run("off disables and warns", func(t *testing.T) {
		for _, v := range []string{"off", "OFF", "0", "false"} {
			t.Setenv(SessionReadOnlyEnv, v)
			if !sessionReadOnlyDisabledByEnv() {
				t.Fatalf("%s=%q should disable", SessionReadOnlyEnv, v)
			}
			be := openSQLiteBackendForTest(t)
			if err := applySessionReadOnly("sqlite", be); err != nil {
				t.Fatalf("applySessionReadOnly with %s=%q: %v", SessionReadOnlyEnv, v, err)
			}
			if got := sessionReadOnlyFor(be); got != sessionReadOnlyDisabled {
				t.Fatalf("%s=%q state = %q, want disabled", SessionReadOnlyEnv, v, got)
			}
			w := sessionReadOnlyWarnings(be)
			if len(w) != 1 || !strings.Contains(w[0], "[READONLY_SESSION_DISABLED]") {
				t.Fatalf("%s=%q warnings = %v", SessionReadOnlyEnv, v, w)
			}
		}
	})

	t.Run("unsupported engine warns unless disabled", func(t *testing.T) {
		t.Setenv(SessionReadOnlyEnv, "")
		be := openSQLiteBackendForTest(t)
		if err := applySessionReadOnly("sqlserver", be); err != nil {
			t.Fatalf("applySessionReadOnly: %v", err)
		}
		if got := sessionReadOnlyFor(be); got != sessionReadOnlyUnsupported {
			t.Fatalf("state = %q, want unsupported", got)
		}
		w := sessionReadOnlyWarnings(be)
		if len(w) != 1 || !strings.Contains(w[0], "[READONLY_SESSION_UNSUPPORTED]") {
			t.Fatalf("warnings = %v", w)
		}

		t.Setenv(SessionReadOnlyEnv, "off")
		be2 := openSQLiteBackendForTest(t)
		if err := applySessionReadOnly("sqlserver", be2); err != nil {
			t.Fatalf("applySessionReadOnly with off: %v", err)
		}
		if got := sessionReadOnlyFor(be2); got != sessionReadOnlyDisabled {
			t.Fatalf("state with off = %q, want disabled", got)
		}
	})

	t.Run("invalid value keeps fail-closed default", func(t *testing.T) {
		for _, v := range []string{"yes", "1", "on", "garbage"} {
			t.Setenv(SessionReadOnlyEnv, v)
			if sessionReadOnlyDisabledByEnv() {
				t.Fatalf("%s=%q must not disable enforcement", SessionReadOnlyEnv, v)
			}
		}
	})
}

func TestSessionReadOnlyMode(t *testing.T) {
	t.Setenv(SessionReadOnlyEnv, "")
	if got := sessionReadOnlyMode(); got != "on" {
		t.Fatalf("mode = %q, want on", got)
	}
	t.Setenv(SessionReadOnlyEnv, "off")
	if got := sessionReadOnlyMode(); got != "off" {
		t.Fatalf("mode = %q, want off", got)
	}
}
