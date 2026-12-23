//go:build windows

package cmd

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// scrubProcessArgv overwrites occurrences of secret in the Windows process
// command-line buffer so process listings no longer expose it.
func scrubProcessArgv(secret string) {
	if len(secret) < 4 {
		return
	}
	ptr := syscall.GetCommandLine()
	if ptr == nil {
		return
	}
	// Walk to the NUL terminator before slicing: the buffer is exactly the
	// command line, and unsafe.Slice with a fixed bound would step past it.
	const max = 32768
	p := ptr
	n := 0
	for n < max && *p != 0 {
		p = (*uint16)(unsafe.Add(unsafe.Pointer(p), unsafe.Sizeof(*p)))
		n++
	}
	units := unsafe.Slice(ptr, n)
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
