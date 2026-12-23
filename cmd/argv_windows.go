//go:build windows

package cmd

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var procGetCommandLineW = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCommandLineW")

// scrubProcessArgv overwrites occurrences of secret in the Windows process
// command-line buffer so process listings no longer expose it.
func scrubProcessArgv(secret string) {
	if len(secret) < 4 {
		return
	}
	r, _, _ := procGetCommandLineW.Call()
	if r == 0 {
		return
	}
	ptr := (*uint16)(unsafe.Pointer(r))
	const max = 32768
	units := unsafe.Slice(ptr, max)
	n := 0
	for n < max && units[n] != 0 {
		n++
	}
	needle := utf16.Encode([]rune(secret))
	if len(needle) == 0 {
		return
	}
	for i := 0; i+len(needle) <= n; i++ {
		match := true
		for j := range needle {
			if units[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			for j := range needle {
				units[i+j] = '*'
			}
			i += len(needle) - 1
		}
	}
}
