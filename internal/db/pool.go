package db

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

// PoolConfig returns bounded pool defaults, optionally overridden by env:
// SQLTUI_DB_MAX_OPEN, SQLTUI_DB_MAX_IDLE, SQLTUI_DB_MAX_LIFETIME, SQLTUI_DB_MAX_IDLE_TIME.
func PoolConfig() dbcore.PoolConfig {
	cfg := dbcore.DefaultPoolConfig()
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("SQLTUI_DB_MAX_OPEN"))); err == nil && n > 0 {
		cfg.MaxOpen = n
	}
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("SQLTUI_DB_MAX_IDLE"))); err == nil && n >= 0 {
		cfg.MaxIdle = n
	}
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("SQLTUI_DB_MAX_LIFETIME"))); err == nil && d > 0 {
		cfg.MaxLifetime = d
	}
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("SQLTUI_DB_MAX_IDLE_TIME"))); err == nil && d >= 0 {
		cfg.MaxIdleTime = d
	}
	return cfg
}
