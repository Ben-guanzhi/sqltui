// Command specgen regenerates the error-code tables in AGENTS.md, SKILL.md
// and docs/errors.md from internal/errcode.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/LinPr/sqltui/internal/errcode"
)

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	changed, err := errcode.Sync(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "specgen:", err)
		os.Exit(1)
	}
	if len(changed) == 0 {
		fmt.Println("docs already in sync")
		return
	}
	for _, path := range changed {
		fmt.Println("updated", path)
	}
}
