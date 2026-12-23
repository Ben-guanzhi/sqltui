package db

import (
	"testing"
	"time"
)

func TestPoolConfigEnvOverride(t *testing.T) {
	t.Setenv("SQLTUI_DB_MAX_OPEN", "7")
	t.Setenv("SQLTUI_DB_MAX_IDLE", "3")
	t.Setenv("SQLTUI_DB_MAX_LIFETIME", "90s")
	t.Setenv("SQLTUI_DB_MAX_IDLE_TIME", "30s")
	cfg := PoolConfig()
	if cfg.MaxOpen != 7 || cfg.MaxIdle != 3 || cfg.MaxLifetime != 90*time.Second || cfg.MaxIdleTime != 30*time.Second {
		t.Fatalf("unexpected pool config: %+v", cfg)
	}
}
