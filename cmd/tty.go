package cmd

import "os"

func isTerminalFile(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// requireTTY makes TUI entries fail fast when stdin/stdout is a pipe or CI
// environment. Without this guard Bubble Tea can block forever waiting for
// terminal input.
func requireTTY(alternative string) error {
	if !isTerminalFile(os.Stdin) || !isTerminalFile(os.Stdout) {
		return cliError(exitUsage,
			"[NO_TTY] 当前不是交互式终端（无 TTY），TUI 入口已禁用；请改用 %s", alternative)
	}
	return nil
}
