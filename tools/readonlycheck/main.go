package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	_ "github.com/Ben-guanzhi/dbcore/mssql"
	_ "github.com/Ben-guanzhi/dbcore/mysql"
	_ "github.com/Ben-guanzhi/dbcore/oracle"
	_ "github.com/Ben-guanzhi/dbcore/postgres"
	_ "github.com/Ben-guanzhi/dbcore/sqlite"

	"github.com/LinPr/sqltui/internal/db"
)

// readonlycheck bypasses sqltui's SQL parser: it connects directly, enables
// the database's own session read-only mode, then attempts a write. A rejected
// write exits 0 (defense works); a successful write exits 1 (security defect).
func main() {
	driver := flag.String("driver", "sqlite", "sqlite|mysql|postgres|sqlserver|oracle")
	dsn := flag.String("dsn", "", "DSN (for sqlite: file path or file:path)")
	flag.Parse()
	if strings.TrimSpace(*dsn) == "" {
		fmt.Fprintln(os.Stderr, "missing -dsn")
		os.Exit(2)
	}
	kind := strings.ToLower(strings.TrimSpace(*driver))
	if kind == "pg" {
		kind = "postgres"
	}
	var spec dbcore.ConnSpec
	switch kind {
	case "sqlite":
		path := strings.TrimPrefix(*dsn, "file:")
		spec = dbcore.ConnSpec{Kind: dbcore.KindSQLite, File: path}
	case "mysql", "postgres", "sqlserver", "oracle":
		parts, err := db.ParseDSN(kind, *dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "parse dsn failed: %v\n", err)
			os.Exit(2)
		}
		port, _ := strconv.Atoi(parts.Port)
		k := dbcore.KindMySQL
		switch kind {
		case "postgres":
			k = dbcore.KindPostgres
		case "sqlserver":
			k = dbcore.KindMSSQL
		case "oracle":
			k = dbcore.KindOracle
		}
		spec = dbcore.ConnSpec{Kind: k, Host: parts.Host, Port: port, User: parts.User, Password: parts.Password, Database: parts.Database, SSLMode: parts.SSLMode}
	default:
		fmt.Fprintf(os.Stderr, "unsupported driver %q\n", *driver)
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	drv, err := dbcore.Open(ctx, spec, dbcore.DefaultPoolConfig())
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect failed: %v\n", err)
		os.Exit(2)
	}
	defer drv.Close()
	sqlDrv, ok := drv.AsSQL()
	if !ok {
		fmt.Fprintln(os.Stderr, "driver is not an SQL driver")
		os.Exit(2)
	}
	var readOnlyStmt, writeStmt string
	probeTable := fmt.Sprintf("ro_probe_%d", time.Now().UnixNano())
	switch kind {
	case "sqlite":
		readOnlyStmt = "PRAGMA query_only = 1"
		writeStmt = fmt.Sprintf("CREATE TABLE %s (x INTEGER)", probeTable)
	case "mysql":
		readOnlyStmt = "SET SESSION TRANSACTION READ ONLY"
		writeStmt = fmt.Sprintf("CREATE TABLE %s (x INT)", probeTable)
	case "postgres":
		readOnlyStmt = "SET default_transaction_read_only = on"
		writeStmt = fmt.Sprintf("CREATE TABLE %s (x INT)", probeTable)
	case "oracle":
		readOnlyStmt = "SET TRANSACTION READ ONLY"
		writeStmt = fmt.Sprintf("CREATE TABLE %s (x NUMBER)", probeTable)
	case "sqlserver":
		fmt.Println("sqlserver: no general session read-only mode (documented not applicable)")
		os.Exit(0)
	}
	if kind == "oracle" {
		txd, ok := drv.(dbcore.SQLTxDriver)
		if !ok {
			fmt.Fprintln(os.Stderr, "oracle driver does not implement SQLTxDriver")
			os.Exit(2)
		}
		// Prepare a table outside the read-only transaction, then attempt DML
		// inside it (Oracle DDL implicitly commits and is not a valid probe).
		if _, err := sqlDrv.Execute(ctx, fmt.Sprintf("CREATE TABLE %s (x NUMBER)", probeTable)); err != nil {
			fmt.Fprintf(os.Stderr, "prepare table failed: %v\n", err)
			os.Exit(2)
		}
		defer func() { _, _ = sqlDrv.Execute(ctx, "DROP TABLE "+probeTable) }()
		tx, err := txd.Begin(ctx, dbcore.TxMode{})
		if err != nil {
			fmt.Fprintf(os.Stderr, "[READONLY_SETUP_FAILED] oracle Begin: %v\n", err)
			os.Exit(2)
		}
		if _, err := txd.ExecuteIn(tx, ctx, readOnlyStmt); err != nil {
			_ = tx.Rollback()
			fmt.Fprintf(os.Stderr, "[READONLY_SETUP_FAILED] oracle: %v\n", err)
			os.Exit(2)
		}
		_, err = txd.ExecuteIn(tx, ctx, fmt.Sprintf("INSERT INTO %s (x) VALUES (1)", probeTable))
		_ = tx.Rollback()
		if err == nil {
			fmt.Fprintf(os.Stderr, "SECURITY DEFECT: write succeeded after read-only setup on oracle\n")
			os.Exit(1)
		}
		fmt.Printf("OK oracle: write rejected in READ ONLY transaction: %v\n", err)
		return
	}
	if _, err := sqlDrv.Execute(ctx, readOnlyStmt); err != nil {
		fmt.Fprintf(os.Stderr, "[READONLY_SETUP_FAILED] %s: %v\n", kind, err)
		os.Exit(2)
	}
	_, err = sqlDrv.Execute(ctx, writeStmt)
	if err == nil {
		fmt.Fprintf(os.Stderr, "SECURITY DEFECT: write succeeded after read-only setup on %s\n", kind)
		os.Exit(1)
	}
	fmt.Printf("OK %s: write rejected: %v\n", kind, err)
}
