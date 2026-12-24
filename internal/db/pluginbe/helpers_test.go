package pluginbe

import (
	"strings"
	"testing"

	"github.com/LinPr/sqltui/internal/db/pluginwire"
)

// compareSemver compares dotted numeric versions; non-numeric prefixes sort as 0.
func TestCompareSemver(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.2", "1.2.0", 0},
		{"1", "1.0.0", 0},
		{"v1.2.3", "1.2.3", 0},
		{" 1.2.3 ", "1.2.3", 0},
		{"1.2.9", "1.2.10", -1},
		{"1.10", "1.2", 1},
		{"1.2.0", "1.2.1", -1},
		{"1.2.1", "1.2.0", 1},
		// Non-numeric prefix yields 0, so "1.x2" is [1,0] < [1,2].
		{"1.x2", "1.2", -1},
		{"1.x2", "1.0", 0},
		// Empty string parses as [0].
		{"", "1", -1},
		{"1", "", 1},
		{"", "", 0},
	}
	for _, tt := range tests {
		if got := compareSemver(tt.a, tt.b); got != tt.want {
			t.Errorf("compareSemver(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestValidateBannerKindMismatch(t *testing.T) {
	ban := pluginwire.Banner{
		Proto:      pluginwire.ProtocolName,
		Version:    pluginwire.ProtocolVersion,
		APIVersion: pluginwire.PluginAPIVersion,
		Kind:       "fake",
		Name:       "plugin",
	}
	err := validateBanner(ban, "plugin.exe", "postgres", HostVersion)
	if err == nil || !strings.Contains(err.Error(), "not ") {
		t.Fatalf("kind mismatch should fail, got %v", err)
	}
}

func TestValidateBannerUnknownProtocol(t *testing.T) {
	ban := pluginwire.Banner{
		Proto:          "other",
		Version:        pluginwire.ProtocolVersion,
		APIVersion:     pluginwire.PluginAPIVersion,
		Kind:           "fake",
		Name:           "plugin",
		MinHostVersion: "",
	}
	err := validateBanner(ban, "plugin.exe", "fake", HostVersion)
	if err == nil || !strings.Contains(err.Error(), "PLUGIN_API_MISMATCH") {
		t.Fatalf("unknown protocol should fail with PLUGIN_API_MISMATCH, got %v", err)
	}
}

func TestFlattenStderr(t *testing.T) {
	if got := flattenStderr(""); got != "" {
		t.Fatalf("empty = %q", got)
	}
	// \r becomes a space and \n becomes " | ", so CRLF leaves two spaces.
	if got := flattenStderr("line1\r\nline2"); got != "line1  | line2" {
		t.Fatalf("newlines/crlf = %q", got)
	}
	if got := flattenStderr("a\nb"); got != "a | b" {
		t.Fatalf("newline = %q", got)
	}
	long := strings.Repeat("x", 900)
	got := flattenStderr(long)
	// Truncated to 800 chars, then "..." appended: 803 total.
	if len(got) != 803 {
		t.Fatalf("truncated length = %d, want 803", len(got))
	}
	if !strings.HasSuffix(got, "...") {
		t.Fatalf("truncation ellipsis missing: %q", got)
	}
}

func TestStderrDetail(t *testing.T) {
	if got := stderrDetail(""); got != "" {
		t.Fatalf("empty detail = %q", got)
	}
	if got := stderrDetail("  "); got != "" {
		t.Fatalf("whitespace detail = %q", got)
	}
	got := stderrDetail("boom\ncrash")
	if !strings.Contains(got, " — plugin stderr: boom | crash") {
		t.Fatalf("detail format wrong: %q", got)
	}
}
