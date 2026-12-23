package cmd

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/db/pluginbe"
	"github.com/LinPr/sqltui/internal/ui/dbmode"
)

var pluginInstallFlags struct {
	source   string
	from     string
	manifest string
	force    bool
}

var pluginCmd = &cobra.Command{
	Use:   "plugin",
	Short: "插件管理",
	RunE: func(cmd *cobra.Command, args []string) error {
		return cliError(exitUsage, "用法错误: 请使用 sqltui plugin install <engine> 或 sqltui plugin list")
	},
}

var pluginInstallCmd = &cobra.Command{
	Use:           "install <engine>",
	Short:         "从本地受信目录安装插件（需 sha256 清单校验）",
	Args:          cobra.ExactArgs(1),
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		engine := normalizeDriverName(args[0])
		if engine == "" {
			engine = strings.ToLower(strings.TrimSpace(args[0]))
		}
		name := dbmode.ExtraPluginName(engine)
		from := pluginInstallFlags.from
		if from == "" {
			from = pluginInstallFlags.source
		}
		src, err := resolvePluginSource(from, name)
		if err != nil {
			return cliError(exitUsage, "[USAGE] 用法错误: %v", err)
		}
		if _, err := os.Stat(src); err != nil {
			return cliError(exitFailed, "[DRIVER_MISSING] 未找到插件文件: %s", src)
		}
		manifest := pluginInstallFlags.manifest
		if manifest == "" {
			manifest = filepath.Join(filepath.Dir(src), "sqltui-plugins.sha256")
		}
		if _, err := os.Stat(manifest); err != nil {
			return cliError(exitFailed, "[PLUGIN_UNTRUSTED] 缺少受信清单 sqltui-plugins.sha256，拒绝安装")
		}
		if err := pluginbe.VerifyPluginHash(src, manifest); err != nil {
			return cliError(exitFailed, "[PLUGIN_UNTRUSTED] %v", err)
		}
		exe, err := os.Executable()
		if err != nil {
			return cliError(exitFailed, "无法定位 sqltui 可执行文件: %v", err)
		}
		dest := filepath.Join(filepath.Dir(exe), name)
		if _, err := os.Stat(dest); err == nil && !pluginInstallFlags.force {
			return cliError(exitUsage, "目标插件已存在: %s（如需覆盖请加 --force）", dest)
		}
		if err := copyFileAtomic(src, dest, 0755); err != nil {
			return cliError(exitFailed, "安装插件失败: %v", err)
		}
		fmt.Fprintln(cmd.OutOrStdout(), dest)
		return nil
	},
}

var pluginListCmd = &cobra.Command{
	Use:           "list",
	Short:         "列出可执行文件旁的插件",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		exe, err := os.Executable()
		if err != nil {
			return cliError(exitFailed, "无法定位 sqltui 可执行文件: %v", err)
		}
		entries, err := os.ReadDir(filepath.Dir(exe))
		if err != nil {
			return cliError(exitFailed, "读取插件目录失败: %v", err)
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), "sqltui-plugin-") {
				fmt.Fprintln(cmd.OutOrStdout(), e.Name())
			}
		}
		return nil
	},
}

// resolvePluginSource rejects path traversal, wrong plugin filenames, and
// symlink escapes outside the selected source directory.
func resolvePluginSource(from, expectedName string) (string, error) {
	if from == "" {
		from = "."
	}
	if strings.HasPrefix(strings.ToLower(from), "file://") {
		u, err := url.Parse(from)
		if err != nil {
			return "", fmt.Errorf("无效的 file:// URL")
		}
		from = u.Path
	}
	for _, part := range strings.FieldsFunc(from, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return "", fmt.Errorf("插件来源路径不允许包含 '..': %s", from)
		}
	}
	absFrom, err := filepath.Abs(from)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absFrom)
	if err != nil {
		return "", fmt.Errorf("插件来源不存在: %s", absFrom)
	}
	src := absFrom
	if info.IsDir() {
		src = filepath.Join(absFrom, expectedName)
	}
	if filepath.Base(src) != expectedName {
		return "", fmt.Errorf("插件文件名必须为 %s", expectedName)
	}
	realSrc, err := filepath.EvalSymlinks(src)
	if err != nil {
		return "", fmt.Errorf("无法解析插件路径: %w", err)
	}
	if info.IsDir() {
		realDir, err := filepath.EvalSymlinks(absFrom)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(realDir, realSrc)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("插件符号链接逃逸出源目录")
		}
	}
	return src, nil
}

func copyFileAtomic(src, dest string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".sqltui-plugin-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	deferred := true
	defer func() {
		if deferred {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	deferred = false
	return nil
}

func init() {
	pluginInstallCmd.Flags().StringVar(&pluginInstallFlags.from, "from", "", "local directory/file or file:// URL containing the plugin and sqltui-plugins.sha256")
	pluginInstallCmd.Flags().StringVar(&pluginInstallFlags.source, "source", ".", "directory containing the plugin and sqltui-plugins.sha256")
	pluginInstallCmd.Flags().StringVar(&pluginInstallFlags.manifest, "manifest", "", "path to sqltui-plugins.sha256")
	pluginInstallCmd.Flags().BoolVar(&pluginInstallFlags.force, "force", false, "overwrite existing plugin")
	pluginCmd.AddCommand(pluginInstallCmd, pluginListCmd)
	rootCmd.AddCommand(pluginCmd)
}
