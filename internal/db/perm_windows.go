//go:build windows

package db

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// checkFilePerm uses icacls to detect broad write grants (Everyone/Users/
// Authenticated Users) on Windows. Read-only broad grants are tolerated.
func checkFilePerm(path string, _ os.FileInfo) error {
	out, err := exec.Command("icacls", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("无法检查 DSN 文件 ACL: %w", err)
	}
	text := string(out)
	for _, line := range strings.Split(text, "\n") {
		lower := strings.ToLower(line)
		broad := strings.Contains(lower, "everyone") || strings.Contains(lower, "builtin\\users") ||
			strings.Contains(lower, "authenticated users") || strings.Contains(line, "S-1-1-0") ||
			strings.Contains(line, "S-1-5-32-545") || strings.Contains(line, "S-1-5-11")
		if !broad {
			continue
		}
		for _, perm := range []string{"(F)", "(M)", "(W)", "(WD)", "(AD)", "(FW)"} {
			if strings.Contains(line, perm) {
				return fmt.Errorf("DSN 文件 ACL 权限过宽（%s 具有写权限）: %s", strings.TrimSpace(line), path)
			}
		}
	}
	return nil
}
