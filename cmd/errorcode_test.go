package cmd

import (
	"errors"
	"strings"
	"testing"
)

func TestErrorCodePrefixIsASCII(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"usage", cliError(exitUsage, "用法错误: x"), "[USAGE]"},
		{"rejected", cliError(exitRejected, "SQL 被拒绝: x"), "[SQL_REJECTED]"},
		{"driver", cliError(exitFailed, "[DRIVER_MISSING] x"), "[DRIVER_MISSING]"},
		{"connect", classifyConnectErrorScoped(errors.New("dial tcp 10.0.0.5:3306: refused"),
			"root:LeakMe99@tcp(10.0.0.5:3306)/db", "LeakMe99", "root:***@tcp(10.0.0.5:3306)/db"), "[CONNECT_REFUSED]"},
		{"auth", classifyConnectErrorScoped(errors.New("Access denied for user"), "", "", ""), "[AUTH_FAILED]"},
		{"timeout", classifyQueryError(errors.New("context deadline exceeded")), "[TIMEOUT]"},
		{"unknown_table", classifyQueryError(errors.New(`relation "foo" does not exist`)), "[UNKNOWN_TABLE]"},
	}
	for _, c := range cases {
		msg := c.err.Error()
		if !strings.HasPrefix(msg, c.want) {
			t.Errorf("%s: got %q, want prefix %q", c.name, msg, c.want)
		}
		if !hasErrorCodePrefix(msg) {
			t.Errorf("%s: %q does not start with a pure-ASCII code", c.name, msg)
		}
	}
}

func TestConnectErrorNeverLeaksPassword(t *testing.T) {
	raw := "root:LeakMe99@tcp(10.0.0.5:3306)/orders"
	masked := "root:***@tcp(10.0.0.5:3306)/orders"
	err := classifyConnectErrorScoped(errors.New("dial failed for "+raw), raw, "LeakMe99", masked)
	if strings.Contains(err.Error(), "LeakMe99") {
		t.Fatalf("password leaked: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "10.0.0.5:3306") {
		t.Fatalf("masked host missing: %q", err.Error())
	}
}
