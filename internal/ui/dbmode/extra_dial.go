package dbmode

// 波 100 续（sqltui 进程插件化）：非内置引擎改为「exe 旁的进程插件」——
// 每个连接起一个 sqltui-plugin-<kind> 进程，spec 走 stdin 首行（不经 argv，
// 密码不进进程列表），Close 时进程回收。默认构建不再需要 -tags extra_engines
// 就能扩展引擎；插件不存在或握手失败时给出可操作提示（怎么放、放哪里）。
//
// 这是 §49 的 build-tag 版之上的运行时化：dialHook 先查插件目录，命中就
// 用 pluginbe.Dial 起进程；未命中再回落 extra_engines 的内置 dial（若该
// tag 编入），两者都没有才报错——给迁移留了兼容窗口。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/db/pluginbe"
)

// pluginPrefix / pluginExt name a sqltui driver plugin.
const pluginPrefix = "sqltui-plugin-"

// PluginDir is the single directory scanned for sqltui-plugin-* executables:
// SQLTUI_PLUGIN_DIR when set, otherwise the directory of the running binary.
// The override exists so discovery, doctor/engines reporting and golden
// generation do not depend on whichever plugins a machine happens to have.
// It returns "" when neither the override nor the executable is resolvable.
func PluginDir() string {
	if dir := strings.TrimSpace(os.Getenv("SQLTUI_PLUGIN_DIR")); dir != "" {
		return dir
	}
	return binaryDir()
}

// PluginManifestPath is the trust manifest that lives beside the plugins.
func PluginManifestPath() string {
	dir := PluginDir()
	if dir == "" {
		return "sqltui-plugins.sha256"
	}
	return filepath.Join(dir, "sqltui-plugins.sha256")
}

func pluginExe(exeDir, kind string) string {
	name := pluginPrefix + kind
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(exeDir, name)
}

// extraDialer dials one non-builtin engine: first try a process plugin beside
// the executable; fall back to an in-process dial registered by the
// extra_engines build tag; otherwise report how to obtain the engine.
var extraDialers = map[string]func(ctx context.Context, v map[string]string) (db.Backend, db.KVBackend, error){}

// extraLabels holds the note shown when a kind has no provider at all.
var extraLabels = map[string]string{}

// binaryDir is the directory the running executable lives in; "" when unknown.
func binaryDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

// dialHook routes a non-builtin engine's dial.
func dialHook(kind string, ctx context.Context, v map[string]string) (db.Backend, db.KVBackend, error) {
	// 1) Process plugin in the plugin dir — the runtime path.
	if dir := PluginDir(); dir != "" {
		exePath := pluginExe(dir, kind)
		if _, err := os.Stat(exePath); err == nil {
			if err := verifyPluginIfManifest(exePath, dir != binaryDir()); err != nil {
				return nil, nil, err
			}
			spec := pluginbe.ConnSpec{
				Kind:     kind,
				Host:     v[fkHost],
				Port:     v[fkPort],
				User:     v[fkUser],
				Password: v[fkPassword],
				Database: v[fkDatabase],
				SSLMode:  v[fkSslMode],
				Org:      v[fkOrg],
			}
			be, err := pluginbe.Dial(ctx, exePath, spec)
			if err != nil {
				return nil, nil, fmt.Errorf("plugin %s: %w", filepath.Base(exePath), err)
			}
			return be, nil, nil
		}
	}
	// 2) In-process dial (the -tags extra_engines build, kept for compatibility).
	if d, ok := extraDialers[kind]; ok {
		return d(ctx, v)
	}
	// 3) Neither: tell the user exactly what to put where.
	note := extraMissing(kind)
	if note == "" {
		note = fmt.Sprintf(
			"put %s beside the executable to add %s (or rebuild with -tags extra_engines)",
			pluginPrefix+kind+pluginSuffix(), kind)
	}
	return nil, nil, fmt.Errorf("%s is not available — %s", kind, note)
}

var warnedUnpinned sync.Map

func warnUnpinnedOnce(exePath string) {
	if _, loaded := warnedUnpinned.LoadOrStore(exePath, true); !loaded {
		fmt.Fprintf(os.Stderr, "[UNPINNED_PLUGIN] 插件未登记哈希，继续加载但建议登记到 sqltui-plugins.sha256: %s\n", filepath.Base(exePath))
	}
}

// verifyPluginIfManifest pins plugins when sqltui-plugins.sha256 is deployed.
// Unpinned plugins next to the executable get a first-use warning and still
// load; strict is set when SQLTUI_PLUGIN_DIR points elsewhere, because an
// env-selected directory is not write-protected by the install location, so
// only hash-registered plugins may run from it.
func verifyPluginIfManifest(exePath string, strict bool) error {
	manifest := filepath.Join(filepath.Dir(exePath), "sqltui-plugins.sha256")
	unpinned := func() error {
		if strict {
			return fmt.Errorf("PLUGIN_UNTRUSTED: %s 未登记在 %s 中；SQLTUI_PLUGIN_DIR 指定的目录只加载已登记哈希的插件",
				filepath.Base(exePath), filepath.Base(manifest))
		}
		warnUnpinnedOnce(exePath)
		return nil
	}
	if _, err := os.Stat(manifest); err != nil {
		return unpinned()
	}
	m, err := pluginbe.LoadPluginManifest(manifest)
	if err != nil {
		return unpinned()
	}
	if _, ok := m[filepath.Base(exePath)]; !ok {
		return unpinned()
	}
	before, err := os.Stat(exePath)
	if err != nil {
		return err
	}
	if err := pluginbe.VerifyPluginHash(exePath, manifest); err != nil {
		return err
	}
	after, err := os.Stat(exePath)
	if err != nil {
		return fmt.Errorf("PLUGIN_UNTRUSTED: 插件校验后不可访问: %w", err)
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf("PLUGIN_UNTRUSTED: 插件在校验期间发生变化")
	}
	return nil
}

func pluginSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// extraMissing reports the note for kind, for the form to show before dialing.
func extraMissing(kind string) string { return extraLabels[kind] }

// ExtraEngineAvailable reports whether a non-built-in engine has a dialer:
// either a process plugin beside the executable or an in-process dialer from
// the extra_engines build. It returns a machine-readable reason when absent.
func ExtraEngineAvailable(kind string) (bool, string) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if dir := PluginDir(); dir != "" {
		if _, err := os.Stat(pluginExe(dir, kind)); err == nil {
			return true, ""
		}
	}
	if _, ok := extraDialers[kind]; ok {
		return true, ""
	}
	return false, "plugin_missing"
}

// DialExtraEngine dials a non-built-in engine using the same routing as the
// interactive connection form (process plugin first, then in-process dialer).
func DialExtraEngine(ctx context.Context, kind string, v map[string]string) (db.Backend, db.KVBackend, error) {
	return dialHook(strings.ToLower(strings.TrimSpace(kind)), ctx, v)
}

// ExtraPluginName returns the plugin executable filename for kind.
func ExtraPluginName(kind string) string {
	return pluginPrefix + strings.ToLower(strings.TrimSpace(kind)) + pluginSuffix()
}

// PluginKinds lists the plugin engine kinds found beside the executable, so
// the form can offer them without hard-coding a list (波 100: discovery).
func PluginKinds() []string {
	dir := PluginDir()
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if !strings.HasPrefix(base, pluginPrefix) {
			continue
		}
		kind := strings.ToLower(strings.TrimPrefix(base, pluginPrefix))
		if kind != "" {
			out = append(out, kind)
		}
	}
	return out
}
