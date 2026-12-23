//go:build !windows

package db

import (
	"fmt"
	"os"
)

func checkFilePerm(path string, info os.FileInfo) error {
	if info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("DSN 文件权限过宽（需要 0600）: %s", path)
	}
	return nil
}
