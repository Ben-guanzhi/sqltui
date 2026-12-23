package cmd

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/LinPr/sqltui/internal/db"
)

// enforceCostGuard is an execution-time precheck. SQLite has no planner cost,
// so it falls back to EXPLAIN QUERY PLAN + actual row count for full scans.
// Engines without a calibrated threshold are left to their own timeout.
// costThresholds are per-engine internal planner units. They are never
// compared across engines. Values were calibrated conservatively against the
// WSL test containers (PostgreSQL 16 / MySQL 8.4) on 2026-12-23.
var costThresholds = map[string]float64{
	"postgres": 100000,
	"mysql":    100000,
}

func enforceCostGuard(be db.Backend, engine, sqlText string, maxScanRows int, allow bool) error {
	switch engine {
	case "postgres", "mysql":
		return guardPlannerCost(be, engine, sqlText, allow)
	case "sqlite":
		if maxScanRows <= 0 {
			maxScanRows = 10000
		}
		return guardSQLiteFullScan(be, sqlText, maxScanRows, allow)
	}
	return nil
}

// guardPlannerCost blocks statements whose planner estimate exceeds the
// engine's calibrated threshold. No estimate means no block.
func guardPlannerCost(be db.Backend, engine, sqlText string, allow bool) error {
	var ex explainOutput
	switch engine {
	case "postgres":
		ex = runPostgresExplain(be, sqlText)
	case "mysql":
		ex = runMySQLExplain(be, sqlText)
	default:
		return nil
	}
	if !ex.Estimated {
		return nil // never fabricate a cost
	}
	limit := costThresholds[engine]
	if limit <= 0 || ex.Cost <= limit {
		return nil
	}
	if allow {
		fmt.Fprintf(os.Stderr, "[EXPENSIVE_QUERY_ALLOWED] engine=%s cost=%.2f threshold=%.2f cost_unit=%s\n", engine, ex.Cost, limit, ex.CostUnit)
		return nil
	}
	return cliError(exitRejected, "[COST_EXCEEDED] engine=%s cost=%.2f threshold=%.2f cost_unit=%s；请增加过滤/索引，或显式 --allow-expensive 放行", engine, ex.Cost, limit, ex.CostUnit)
}

// guardSQLiteFullScan blocks SQLite statements that scan a whole table larger
// than maxScanRows. SQLite has no planner cost, so the row count is measured.
func guardSQLiteFullScan(be db.Backend, sqlText string, maxScanRows int, allow bool) error {
	if !sqliteFullScan(be, sqlText) {
		return nil
	}
	tbl := tableFromSQL(sqlText)
	if tbl == "" {
		return nil
	}
	rows, ok := sqliteTableRows(be, tbl)
	if !ok || rows <= int64(maxScanRows) {
		return nil
	}
	if allow {
		fmt.Fprintf(os.Stderr, "[EXPENSIVE_QUERY_ALLOWED] engine=sqlite estimated_rows=%d threshold=%d sql=%s\n", rows, maxScanRows, sqlText)
		return nil
	}
	return cliError(exitRejected, "[COST_EXCEEDED] 全表扫描代价过高: engine=sqlite estimated_rows=%d threshold=%d；请增加过滤/索引，或显式 --allow-expensive 放行", rows, maxScanRows)
}

func sqliteFullScan(be db.Backend, sqlText string) bool {
	res, err := be.Run("EXPLAIN QUERY PLAN " + sqlText)
	if err != nil || res.Frame == nil {
		return false
	}
	for r := range res.Frame.NumRows() {
		detail := ""
		if res.Frame.NumCols() > 0 {
			detail = strings.ToUpper(fmt.Sprint(res.Frame.Cell(r, res.Frame.NumCols()-1)))
		}
		if strings.Contains(detail, "SCAN") && !strings.Contains(detail, "USING INDEX") && !strings.Contains(detail, "SEARCH") {
			return true
		}
	}
	return false
}

func sqliteTableRows(be db.Backend, tbl string) (int64, bool) {
	cres, err := be.Run(`SELECT COUNT(*) FROM "` + strings.ReplaceAll(tbl, `"`, `""`) + `"`)
	if err != nil || cres.Frame == nil || cres.Frame.NumRows() == 0 || cres.Frame.NumCols() == 0 {
		return 0, false
	}
	switch v := cres.Frame.Cell(0, 0).(type) {
	case int64:
		return v, true
	case float64:
		return int64(v), true
	case string:
		n, perr := strconv.ParseInt(v, 10, 64)
		return n, perr == nil
	}
	return 0, false
}
