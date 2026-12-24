// Command builddate prints the current UTC timestamp in RFC3339 for the
// Taskfile's -ldflags -X ...BuildDate=... value. It replaces the former
// PowerShell-only `Get-Date -Format o` so `task build` works on every OS.
package main

import (
	"fmt"
	"time"
)

func main() {
	fmt.Print(time.Now().UTC().Format(time.RFC3339))
}
