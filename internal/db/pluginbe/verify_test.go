package pluginbe

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyPluginHash(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "sqltui-plugin-demo.exe")
	if err := os.WriteFile(exe, []byte("trusted-plugin-bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("trusted-plugin-bytes"))
	manifest := filepath.Join(dir, "sqltui-plugins.sha256")
	if err := os.WriteFile(manifest, []byte(hex.EncodeToString(sum[:])+"  sqltui-plugin-demo.exe\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPluginHash(exe, manifest); err != nil {
		t.Fatalf("expected trusted plugin: %v", err)
	}
	if err := os.WriteFile(exe, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPluginHash(exe, manifest); err == nil || !strings.Contains(err.Error(), "PLUGIN_UNTRUSTED") {
		t.Fatalf("expected PLUGIN_UNTRUSTED, got %v", err)
	}
}
