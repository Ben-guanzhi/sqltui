package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDocsExamples(t *testing.T) {
	root := repoRootForSchema(t)
	bin := v6TestBinary(t)
	count := 0
	err := filepath.Walk(filepath.Join(root, "docs"), func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := strings.Split(string(raw), "\n")
		in := false
		block := []string{}
		for _, line := range lines {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "```") {
				if !in {
					infoStr := strings.TrimSpace(strings.TrimPrefix(trim, "```"))
					if strings.HasPrefix(infoStr, "run") {
						in = true
						block = nil
					} else if infoStr != "" {
						t.Errorf("docs code block in %s is not runnable (missing run annotation): ```%s", path, infoStr)
					}
				} else {
					in = false
					cmdStr := strings.TrimSpace(strings.Join(block, "\n"))
					if cmdStr == "" {
						continue
					}
					count++
					var cmd *exec.Cmd
					if runtime.GOOS == "windows" {
						cmd = exec.Command("powershell", "-NoProfile", "-Command", strings.ReplaceAll(cmdStr, "sqltui", `& "`+bin+`"`))
					} else {
						cmd = exec.Command("sh", "-c", strings.ReplaceAll(cmdStr, "sqltui", bin))
					}
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Errorf("docs example failed in %s: %v\n%s\n%s", path, err, cmdStr, out)
					}
				}
				continue
			}
			if in {
				block = append(block, line)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("no runnable docs examples found")
	}
}
