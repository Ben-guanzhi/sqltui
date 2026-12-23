package pluginbe

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// LoadPluginManifest reads a sha256sum-style manifest: `<hex>  <filename>`.
func LoadPluginManifest(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[1], "*")
		if len(sum) == 64 {
			out[filepath.Base(name)] = sum
		}
	}
	return out, nil
}

// VerifyPluginHash checks exePath against the manifest entry for its basename.
// It returns an error prefixed with PLUGIN_UNTRUSTED when the plugin is
// missing from the manifest or its digest does not match.
func VerifyPluginHash(exePath, manifestPath string) error {
	manifest, err := LoadPluginManifest(manifestPath)
	if err != nil {
		return fmt.Errorf("PLUGIN_UNTRUSTED: 无法读取插件清单: %w", err)
	}
	want, ok := manifest[filepath.Base(exePath)]
	if !ok {
		return fmt.Errorf("PLUGIN_UNTRUSTED: 插件不在受信清单中: %s", filepath.Base(exePath))
	}
	f, err := os.Open(exePath)
	if err != nil {
		return fmt.Errorf("PLUGIN_UNTRUSTED: 无法读取插件: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("PLUGIN_UNTRUSTED: 计算插件哈希失败: %w", err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("PLUGIN_UNTRUSTED: 插件哈希不匹配: %s", filepath.Base(exePath))
	}
	return nil
}
