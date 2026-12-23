package redact

import (
	"bytes"
	"strings"
	"testing"
)

func TestMaskDSN(t *testing.T) {
	cases := []struct {
		in   string
		want []string
		bad  []string
	}{
		{"root:S3cret@tcp(10.0.0.5:3306)/orders", []string{"root:***@tcp(10.0.0.5:3306)/orders"}, []string{"S3cret"}},
		{"mysql://root:S3cret@10.0.0.5:3306/orders", []string{"mysql://root:***@10.0.0.5:3306/orders"}, []string{"S3cret"}},
		{"postgres://admin:Secret@1.2.3.4:5432/db?sslmode=disable", []string{"postgres://admin:***@1.2.3.4:5432/db"}, []string{"Secret"}},
		{"sqlserver://sa:LeakMe99@1.2.3.4:1433?database=app", []string{"sqlserver://sa:***@1.2.3.4:1433?database=app"}, []string{"LeakMe99"}},
		{"oracle://scott:tiger@db:1521/xe", []string{"oracle://scott:***@db:1521/xe"}, []string{"tiger"}},
		{"scott/tiger@db:1521/xe", []string{"scott/***@db:1521/xe"}, []string{"tiger"}},
		{"root:S3cret@unix(/tmp/mysql.sock)/db", []string{"root:***@unix(/tmp/mysql.sock)/db"}, []string{"S3cret"}},
		{"host=db user=app password=topsecret dbname=prod", []string{"password=***"}, []string{"topsecret"}},
		{"postgres://user:noPass@host/db", []string{"postgres://user:***@host/db"}, []string{"noPass"}},
	}
	for _, c := range cases {
		got := MaskDSN(c.in)
		if got == "" {
			t.Fatalf("MaskDSN(%q) empty", c.in)
		}
		for _, s := range c.want {
			if !strings.Contains(got, s) {
				t.Errorf("MaskDSN(%q)=%q missing %q", c.in, got, s)
			}
		}
		for _, s := range c.bad {
			if strings.Contains(got, s) {
				t.Errorf("MaskDSN(%q)=%q leaked %q", c.in, got, s)
			}
		}
	}
}

func TestMaskDSN_Unrecognized(t *testing.T) {
	for _, in := range []string{"", "not-a-dsn", "plain-text"} {
		got := MaskDSN(in)
		if got == "" || strings.Contains(got, "topsecret") {
			t.Fatalf("MaskDSN(%q)=%q", in, got)
		}
	}
}

func TestRedactingWriter(t *testing.T) {
	var out bytes.Buffer
	rw := NewRedactingWriter(&out)
	lines := []string{
		"connect root:LeakMe99@tcp(10.0.0.5:3306)/orders\n",
		"dsn postgres://u:LeakMe99@host:5432/db?sslmode=disable\n",
		"password=LeakMe99 ok\n",
	}
	for _, l := range lines {
		if _, err := rw.Write([]byte(l)); err != nil {
			t.Fatal(err)
		}
	}
	if err := rw.Flush(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "LeakMe99") {
		t.Fatalf("secret leaked: %q", out.String())
	}
	if !strings.Contains(out.String(), "***") {
		t.Fatalf("expected masked output, got %q", out.String())
	}
}
