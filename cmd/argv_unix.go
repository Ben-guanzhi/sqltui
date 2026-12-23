//go:build !windows

package cmd

import (
	"os"
	"strings"
	"unsafe"
)

// scrubProcessArgv overwrites occurrences of secret in os.Args memory so
// /proc/<pid>/cmdline no longer exposes it on Unix-like systems.
func scrubProcessArgv(secret string) {
	if len(secret) < 4 {
		return
	}
	for i, arg := range os.Args {
		if !strings.Contains(arg, secret) {
			continue
		}
		data := unsafe.Slice(unsafe.StringData(arg), len(arg))
		idx := 0
		for {
			pos := strings.Index(string(data[idx:]), secret)
			if pos < 0 {
				break
			}
			start := idx + pos
			for j := 0; j < len(secret); j++ {
				data[start+j] = '*'
			}
			idx = start + len(secret)
			if idx >= len(data) {
				break
			}
		}
		os.Args[i] = arg
	}
}
