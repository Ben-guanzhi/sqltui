package cmd

import (
	"context"
	"strings"
	"time"

	"github.com/LinPr/sqltui/internal/config"
)

type accountProbe struct {
	Engine   string `json:"engine"`
	Checked  bool   `json:"checked"`
	ReadOnly bool   `json:"read_only"`
	Detail   string `json:"detail"`
}

var readOnlyPrivilegeWords = []string{"INSERT", "UPDATE", "DELETE", "CREATE", "DROP", "ALTER", "ALL PRIVILEGES", "GRANT OPTION", "SUPER", "FILE", "PROCESS", "EXECUTE"}

// probeReadOnlyAccount checks whether the configured account itself is
// read-only. SQLite is checked via PRAGMA query_only after session setup.
func probeReadOnlyAccount(ctx context.Context, engine string) accountProbe {
	res := accountProbe{Engine: engine}
	conn := cliConnection{engine: engine}
	if engine == "sqlite" {
		// Use default sqlite config path if present.
		if p := defaultSQLitePath(); p != "" {
			conn.sqlite = p
		}
	}
	be, _, closeFn, err := conn.connect()
	if err != nil {
		res.Detail = "skip: " + err.Error()
		return res
	}
	defer closeFn()
	var q string
	switch engine {
	case "mysql":
		q = "SHOW GRANTS"
	case "postgres":
		q = "SELECT has_table_privilege(current_user, 'pg_catalog.pg_class', 'INSERT') OR has_table_privilege(current_user, 'pg_catalog.pg_class', 'UPDATE') OR has_table_privilege(current_user, 'pg_catalog.pg_class', 'DELETE') OR has_database_privilege(current_database(), 'CREATE')"
	case "sqlserver":
		q = "SELECT CASE WHEN IS_MEMBER('db_datareader')=1 AND HAS_PERMS_BY_NAME(DB_NAME(),'DATABASE','CREATE TABLE')=0 THEN 0 ELSE 1 END"
	case "oracle":
		q = "SELECT privilege FROM session_privs"
	case "sqlite":
		q = "PRAGMA query_only"
	default:
		res.Detail = "unsupported"
		return res
	}
	r, err := be.Run(q)
	if err != nil {
		res.Detail = "probe error: " + err.Error()
		return res
	}
	res.Checked = true
	if r.Frame == nil {
		res.Detail = "no result"
		return res
	}
	var vals []string
	for row := 0; row < r.Frame.NumRows(); row++ {
		for col := 0; col < r.Frame.NumCols(); col++ {
			vals = append(vals, strings.ToUpper(r.Frame.CellString(row, col)))
		}
	}
	joined := strings.Join(vals, " ")
	if engine == "sqlite" {
		res.ReadOnly = strings.TrimSpace(joined) == "1"
		res.Detail = "PRAGMA query_only=" + strings.TrimSpace(joined)
		return res
	}
	if engine == "postgres" || engine == "sqlserver" {
		// Query returns 0/1 or t/f: 0/f means no write privilege.
		w := strings.TrimSpace(joined)
		res.ReadOnly = w == "0" || w == "F" || w == "FALSE"
		res.Detail = "write_privilege=" + w
		return res
	}
	for _, word := range readOnlyPrivilegeWords {
		if strings.Contains(joined, word) {
			res.ReadOnly = false
			res.Detail = "账户包含写/管理权限: " + word
			return res
		}
	}
	res.ReadOnly = true
	res.Detail = "未发现写权限关键字"
	return res
}

func defaultSQLitePath() string {
	cfg, err := config.ReadSqliteConfig()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cfg.FilePath)
}

func probeTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}
