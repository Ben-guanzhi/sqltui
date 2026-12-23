package cmd

import (
	"errors"
	"strings"
	"testing"
)

type failWriter struct{ n int }

func (w failWriter) Write(p []byte) (int, error) {
	if w.n > 0 {
		return minInt(w.n, len(p)), nil
	}
	return 0, errors.New("closed pipe")
}

func TestWriteOutputFailure(t *testing.T) {
	if err := writeOutput(failWriter{0}, []byte(`{"x":1}`)); err == nil || !strings.Contains(err.Error(), "WRITE_FAILED") {
		t.Fatalf("write error not classified: %v", err)
	}
	if err := writeOutput(failWriter{2}, []byte(`{"x":1}`)); err == nil || !strings.Contains(err.Error(), "WRITE_FAILED") {
		t.Fatalf("partial write not rejected: %v", err)
	}
	if err := writeOutput(&strings.Builder{}, []byte(`{"x":1}`)); err != nil {
		t.Fatalf("normal write failed: %v", err)
	}
}
