package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/LinPr/sqltui/internal/ui/dbmode"
)

func enginesByID(t *testing.T) map[string]EngineInfo {
	t.Helper()
	byID := make(map[string]EngineInfo)
	for _, e := range discoverEngines() {
		byID[e.ID] = e
	}
	return byID
}

// Without a plugin, oracle/redis are fixable by installing sqltui-plugin-<kind>,
// so `engines` must say plugin_missing rather than the "never retry"
// driver_missing.
func TestEnginesPluginMissing(t *testing.T) {
	t.Setenv("SQLTUI_PLUGIN_DIR", t.TempDir())
	byID := enginesByID(t)
	for _, id := range []string{"oracle", "redis"} {
		e, ok := byID[id]
		if !ok {
			t.Fatalf("%s engine missing from discoverEngines", id)
		}
		if e.Available || e.Reason != "plugin_missing" {
			t.Fatalf("%s = %+v, want Available=false Reason=plugin_missing", id, e)
		}
	}
	for _, id := range []string{"mysql", "postgres", "sqlserver", "sqlite"} {
		e, ok := byID[id]
		if !ok {
			t.Fatalf("%s engine missing from discoverEngines", id)
		}
		if !e.Available || e.Reason != "" {
			t.Fatalf("%s = %+v, want Available=true with empty reason", id, e)
		}
	}
}

// Availability must follow the route `query` actually dials: a plugin found in
// SQLTUI_PLUGIN_DIR makes the engine usable.
func TestEnginesReflectPluginDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, dbmode.ExtraPluginName("oracle")), []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SQLTUI_PLUGIN_DIR", dir)
	oracle, ok := enginesByID(t)["oracle"]
	if !ok {
		t.Fatal("oracle engine missing from discoverEngines")
	}
	if !oracle.Available || oracle.Reason != "" {
		t.Fatalf("oracle = %+v, want Available=true with empty reason", oracle)
	}
}
