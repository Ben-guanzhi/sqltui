package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LinPr/sqltui/internal/config"
)

func TestCapabilitiesCompleteAndHelpMatch(t *testing.T) {
	bin := v6TestBinary(t)
	out, err := exec.Command(bin, "capabilities", "--format", "json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var caps struct {
		Commands []struct {
			Name  string `json:"name"`
			Flags []struct {
				Name string `json:"name"`
			} `json:"flags"`
		} `json:"commands"`
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
		Limits map[string]int `json:"limits"`
	}
	if err := json.Unmarshal(out, &caps); err != nil {
		t.Fatal(err)
	}
	if len(caps.Commands) == 0 || len(caps.Errors) == 0 || caps.Limits["max_rows_max"] != 1000 {
		t.Fatalf("capabilities incomplete: %s", out)
	}
	// Every capability command/flag must appear in the real --help output.
	for _, c := range caps.Commands {
		hout, err := exec.Command(bin, c.Name, "--help").CombinedOutput()
		if err != nil {
			t.Fatalf("%s --help: %v", c.Name, err)
		}
		for _, f := range c.Flags {
			if !strings.Contains(string(hout), f.Name) {
				t.Errorf("%s --help missing capability flag %s", c.Name, f.Name)
			}
		}
	}
}

func TestErrorMessageShape(t *testing.T) {
	bin := v6TestBinary(t)
	cmd := exec.Command(bin, "query", "--driver", "mysql", "--sql", "SELECT 1", "--format", "json")
	out, _ := cmd.CombinedOutput()
	var e struct {
		Code      string `json:"code"`
		ExitCode  int    `json:"exit_code"`
		Hint      string `json:"hint"`
		Retryable bool   `json:"retryable"`
		Message   string `json:"message"`
	}
	if err := json.Unmarshal(out, &e); err != nil {
		t.Fatalf("not structured error: %s", out)
	}
	if e.Code == "" || e.Hint == "" || !strings.Contains(e.Message, "下一步:") || !strings.Contains(e.Message, "docs: docs/errors.md#") {
		t.Fatalf("error lacks three-part guidance: %+v", e)
	}
}

func TestConfigMigrationAndDowngradeSafety(t *testing.T) {
	raw := []byte("theme: dark\nunknown_future_field: keep-me\n")
	migrated, changed, err := config.MigrateConfig(raw)
	if err != nil || !changed {
		t.Fatalf("migrate: %v changed=%v", err, changed)
	}
	if !strings.Contains(string(migrated), "unknown_future_field: keep-me") || !strings.Contains(string(migrated), "config_version") {
		t.Fatalf("migration lost field: %s", migrated)
	}
	safe, warns, err := config.DowngradeSafe([]byte("config_version: \"99\"\nfoo: bar\n"))
	if err != nil || len(warns) == 0 || !strings.Contains(string(safe), "foo: bar") {
		t.Fatalf("downgrade unsafe: %v warns=%v raw=%s", err, warns, safe)
	}
	// Corrupt config must fail explicitly and repair from backup.
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path+".bak", []byte("theme: light\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{ this is : not valid yaml : ["), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.ValidateConfigFile(path); err == nil {
		t.Fatal("corrupt config not detected")
	}
	if _, err := config.RepairConfig(path); err != nil {
		t.Fatal(err)
	}
	if err := config.ValidateConfigFile(path); err != nil {
		t.Fatalf("repair failed: %v", err)
	}
}

func TestChaos_KillMidQuery(t *testing.T) {
	bin := v6TestBinary(t)
	db := v7DB(t)
	outPath := filepath.Join(t.TempDir(), "kill.json")
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--allow-expensive", "--sql", "SELECT count(*) FROM big")
	cmd.Stdout = f
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	_ = f.Close()
	raw, _ := os.ReadFile(outPath)
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return // killed before output: empty is acceptable
	}
	var v any
	if err := json.Unmarshal(trimmed, &v); err != nil {
		t.Fatalf("partial JSON after kill: %q", trimmed)
	}
}

func TestChaos_DiskFull(t *testing.T) {
	t.Skip("真实磁盘写满无法在无配额的本机可靠模拟；不伪造通过（[WRITE_FAILED] 路径由代码与输出完整性测试覆盖）")
}

func TestChaos_ConfigCorrupted(t *testing.T) {
	bin := v6TestBinary(t)
	dir := t.TempDir()
	// Doctor uses config.ConfigFile; invoke config repair against a temp path and verify CLI exit.
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("{ not : yaml : ["), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "config", "repair", "--path", path).CombinedOutput()
	if err != nil {
		t.Fatalf("config repair failed: %v %s", err, out)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "config_version") && !strings.Contains(string(raw), "theme") {
		t.Fatalf("repaired config is not a template: %s", raw)
	}
	// Corrupt config with no backup -> repair writes password-free template.
	if err := os.WriteFile(path, []byte("{ broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "config", "repair", "--path", path).CombinedOutput(); err != nil {
		t.Fatalf("template repair failed: %v %s", err, out)
	}
}

func TestChaos_PluginPanic(t *testing.T) {
	err := classifyConnectErrorScoped(errors.New("plugin panic: boom"), "", "", "")
	if err == nil || !strings.Contains(err.Error(), "PLUGIN_CRASH") {
		t.Fatalf("plugin crash not classified: %v", err)
	}
}

func TestChaos_TerminalResize(t *testing.T) {
	t.Skip("真实终端 resize 需要伪终端/PTY 驱动；当前测试环境无稳定 PTY 模拟，按规范标注 SKIP")
}
