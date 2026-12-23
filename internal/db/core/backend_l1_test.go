package core

import (
	"context"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
	_ "github.com/Ben-guanzhi/dbcore/sqlite"
)

func TestBackendCloseIsIdempotentAndCounted(t *testing.T) {
	before := LiveBackends()
	drv, err := dbcore.Open(context.Background(), dbcore.ConnSpec{Kind: dbcore.KindSQLite, File: ":memory:"}, dbcore.DefaultPoolConfig())
	if err != nil {
		t.Fatal(err)
	}
	sqlDrv, ok := drv.AsSQL()
	if !ok {
		t.Fatal("not sql")
	}
	b := New(sqlDrv, Options{Kind: "sqlite"})
	if LiveBackends() != before+1 {
		t.Fatalf("live count = %d, want %d", LiveBackends(), before+1)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if LiveBackends() != before {
		t.Fatalf("after close count = %d, want %d", LiveBackends(), before)
	}
}
