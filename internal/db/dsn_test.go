package db

import (
	"os"
	"strings"
	"testing"
)

func TestDSNEnvName(t *testing.T) {
	if got := DSNEnvName("mysql"); got != "SQLTUI_DSN_MYSQL" {
		t.Fatalf("got %q", got)
	}
	if got := DSNEnvName(DriverPostgres); got != "SQLTUI_DSN_POSTGRES" {
		t.Fatalf("DriverPostgres alias got %q", got)
	}
}

func TestResolveDSN_FlagIgnored(t *testing.T) {
	t.Setenv("SQLTUI_DSN_MYSQL", "engine")
	got := ResolveDSN("mysql", "flag-with-secret", "builtin")
	if got != "engine" {
		t.Fatalf("got %q, want env value (flag must be ignored)", got)
	}
}

func TestResolveDSN_GenericEnvIgnored(t *testing.T) {
	t.Setenv("SQLTUI_DSN", "generic")
	t.Setenv("SQLTUI_DSN_MYSQL", "")
	if got := ResolveDSN("mysql", "", "builtin"); got != "builtin" {
		t.Fatalf("got %q, want builtin (generic SQLTUI_DSN must be ignored)", got)
	}
}

func TestResolveDSN_EnvBeatsBuiltin(t *testing.T) {
	t.Setenv("SQLTUI_DSN_MYSQL", "")
	if got := ResolveDSN("mysql", "", "builtin"); got != "builtin" {
		t.Fatalf("got %q, want builtin", got)
	}
	t.Setenv("SQLTUI_DSN_MYSQL", "engine")
	if got := ResolveDSN("mysql", "", "builtin"); got != "engine" {
		t.Fatalf("got %q, want engine", got)
	}
}

func TestResolveDSN_EngineSpecific(t *testing.T) {
	t.Setenv("SQLTUI_DSN_POSTGRES", "pg")
	if got := ResolveDSN("postgres", "", "builtin"); got != "pg" {
		t.Fatalf("got %q, want pg", got)
	}
	if got := ResolveDSN(DriverPostgres, "", "builtin"); got != "pg" {
		t.Fatalf("DriverPostgres alias got %q, want pg", got)
	}
}

func TestResolveDSN_FromFile(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/dsn.txt"
	if err := os.WriteFile(path, []byte("root:FilePw@tcp(10.0.0.9:3306)/filedb\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SQLTUI_DSN_MYSQL", "")
	t.Setenv("SQLTUI_DSN_FILE", path)
	got := ResolveDSN("mysql", "", "builtin")
	if got != "root:FilePw@tcp(10.0.0.9:3306)/filedb" {
		t.Fatalf("got %q", got)
	}
}

func TestMaskDSN(t *testing.T) {
	cases := []struct {
		in       string
		contains []string
		not      []string
	}{
		{"root:S3cret@tcp(10.0.0.5:3306)/orders", []string{"root:***@tcp(10.0.0.5:3306)/orders"}, []string{"S3cret"}},
		{"postgres://admin:Secret@1.2.3.4:5432/db?sslmode=disable", []string{"admin:***@1.2.3.4:5432/db"}, []string{"Secret"}},
		{"sqlserver://sa:LeakMe99@1.2.3.4:1433?database=app", []string{"sa:***@1.2.3.4:1433?database=app"}, []string{"LeakMe99"}},
	}
	for _, c := range cases {
		got := MaskDSN(c.in)
		if got == "" {
			t.Fatalf("MaskDSN(%q) returned empty", c.in)
		}
		for _, s := range c.contains {
			if !strings.Contains(got, s) {
				t.Errorf("MaskDSN(%q)=%q missing %q", c.in, got, s)
			}
		}
		for _, s := range c.not {
			if strings.Contains(got, s) {
				t.Errorf("MaskDSN(%q)=%q leaked %q", c.in, got, s)
			}
		}
	}
}

func TestMaskDSN_NoLeak(t *testing.T) {
	for _, in := range []string{"", "not-a-dsn", "postgres://user:topsecret@host/db"} {
		got := MaskDSN(in)
		if got == "" {
			t.Fatalf("MaskDSN(%q) returned empty", in)
		}
		if strings.Contains(got, "topsecret") {
			t.Fatalf("MaskDSN(%q)=%q leaked password", in, got)
		}
	}
}

func TestParseDSN(t *testing.T) {
	p, err := ParseDSN("mysql", "root:pass@tcp(10.0.0.5:3307)/orders")
	if err != nil {
		t.Fatal(err)
	}
	if p.User != "root" || p.Password != "pass" || p.Host != "10.0.0.5" || p.Port != "3307" || p.Database != "orders" {
		t.Fatalf("unexpected mysql parts: %+v", p)
	}
	p, err = ParseDSN("postgres", "postgres://u:p@db.local/demo?sslmode=require")
	if err != nil {
		t.Fatal(err)
	}
	if p.Host != "db.local" || p.Port != "5432" || p.Database != "demo" || p.SSLMode != "require" {
		t.Fatalf("unexpected postgres parts: %+v", p)
	}
	p, err = ParseDSN("sqlserver", "sqlserver://sa:pw@1.2.3.4:1433?database=app")
	if err != nil {
		t.Fatal(err)
	}
	if p.Host != "1.2.3.4" || p.Port != "1433" || p.Database != "app" {
		t.Fatalf("unexpected sqlserver parts: %+v", p)
	}
}
