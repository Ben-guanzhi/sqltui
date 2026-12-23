//go:build windows

package cmd

import "syscall"

var procSetConsoleOutputCP = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleOutputCP")

// initConsoleUTF8 asks the Windows console to decode UTF-8 output. Failure
// (for example when stdout is a pipe) is harmless and ignored.
func initConsoleUTF8() {
	_, _, _ = procSetConsoleOutputCP.Call(65001)
}
