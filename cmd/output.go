package cmd

import (
	"fmt"
	"io"
)

// writeOutput writes the complete byte buffer in one logical operation. The
// caller must marshal/validate before calling; on any write error no retry is
// attempted and a structured WRITE_FAILED error is returned.
func writeOutput(w io.Writer, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	n, err := w.Write(data)
	if err != nil {
		return cliError(exitFailed, "[WRITE_FAILED] 输出写入失败（可能输出被截断，请勿使用该输出）: %v", err)
	}
	if n != len(data) {
		return cliError(exitFailed, "[WRITE_FAILED] 输出仅写入 %d/%d 字节（已拒绝视为有效 JSON）", n, len(data))
	}
	return nil
}

func writeOutputString(w io.Writer, s string) error {
	if s == "" {
		return nil
	}
	return writeOutput(w, []byte(s))
}

func fmtWriteOutput(w io.Writer, format string, args ...any) error {
	return writeOutputString(w, fmt.Sprintf(format, args...))
}
