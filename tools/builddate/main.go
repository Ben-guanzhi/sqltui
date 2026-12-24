// Command builddate prints the build timestamp in RFC3339 for the Taskfile's
// -ldflags -X ...BuildDate=... value. It replaces the former PowerShell-only
// `Get-Date -Format o` so `task build` works on every OS, and honors
// SOURCE_DATE_EPOCH for reproducible builds (the same contract as
// scripts/build_repro.ps1).
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	if raw := strings.TrimSpace(os.Getenv("SOURCE_DATE_EPOCH")); raw != "" {
		if secs, err := strconv.ParseInt(raw, 10, 64); err == nil {
			fmt.Print(time.Unix(secs, 0).UTC().Format(time.RFC3339))
			return
		}
	}
	fmt.Print(time.Now().UTC().Format(time.RFC3339))
}
