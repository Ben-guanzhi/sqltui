package db

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

// DSNEnvName returns the credential environment variable for engine, e.g.
// SQLTUI_DSN_MYSQL. Credentials are accepted only from this variable: command
// line flags and generic SQLTUI_DSN fallbacks are intentionally unsupported so
// passwords never enter argv, shell history or process listings.
func DSNEnvName(engine string) string {
	return "SQLTUI_DSN_" + envEngineName(engine)
}

// ResolveDSN resolves the effective connection string from the engine-specific
// environment variable only. The legacy flag argument is ignored on purpose
// (it remains in the signature only for source compatibility); builtin is
// returned when the environment variable is absent.
func ResolveDSN(engine, _ string, builtin string) string {
	if s := strings.TrimSpace(os.Getenv(DSNEnvName(engine))); s != "" {
		return s
	}
	if s := readDSNFileEnv(); s != "" {
		return s
	}
	return builtin
}

// ReadDSNFile reads a DSN from path. On Unix-like systems the file must not
// be accessible to group/others (0600 expected); otherwise an error is
// returned without revealing file contents.
func ReadDSNFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("DSN 文件不可读: %w", err)
	}
	if err := checkFilePerm(path, info); err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("DSN 文件读取失败: %w", err)
	}
	return strings.TrimSpace(string(raw)), nil
}

// CheckFilePerm validates the platform-specific permission policy for a
// credential/DSN file.
func CheckFilePerm(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return checkFilePerm(path, info)
}

func readDSNFileEnv() string {
	p := strings.TrimSpace(os.Getenv("SQLTUI_DSN_FILE"))
	if p == "" {
		return ""
	}
	s, err := ReadDSNFile(p)
	if err != nil {
		return ""
	}
	return s
}

func envEngineName(engine string) string {
	e := strings.ToUpper(strings.TrimSpace(engine))
	switch e {
	case "PGX", "PG", "POSTGRESQL":
		return "POSTGRES"
	case "MSSQL", "SQL-SERVER":
		return "SQLSERVER"
	case "ORA":
		return "ORACLE"
	}
	return e
}

// MaskDSN returns a display-safe form of dsn with the password replaced by
// "***". The host, port, database and username stay visible so error messages
// can still identify the target. Unrecognised input yields a constant
// redacted marker instead of echoing a possible secret.
func MaskDSN(dsn string) string {
	if strings.TrimSpace(dsn) == "" {
		return "<dsn redacted>"
	}
	at := strings.LastIndex(dsn, "@")
	if at <= 0 {
		return "<dsn redacted>"
	}
	userinfoStart := 0
	if i := strings.Index(dsn, "://"); i >= 0 && i < at {
		userinfoStart = i + 3
	}
	userinfo := dsn[userinfoStart:at]
	if userinfo == "" {
		return "<dsn redacted>"
	}
	colon := strings.Index(userinfo, ":")
	if colon < 0 {
		// No password component to mask.
		return dsn
	}
	return dsn[:userinfoStart+colon+1] + "***" + dsn[at:]
}

// DSNParts is the parsed structured form of a connection string.
type DSNParts struct {
	User     string
	Password string
	Host     string
	Port     string
	Database string
	SSLMode  string
}

// ParseDSN parses the DSN forms documented for each built-in engine:
//
//	mysql:     <user>:<pass>@tcp(host:port)/db[?params]
//	postgres:  postgres://<user>:<pass>@host:port/db?sslmode=disable
//	sqlserver: sqlserver://<user>:<pass>@host:port?database=db
//	oracle:    oracle://<user>:<pass>@host:port/service
//
// Parse errors never embed the raw DSN, so a malformed string cannot leak a
// password through the error message.
func ParseDSN(engine, dsn string) (DSNParts, error) {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "mysql":
		return parseMySQLDSN(strings.TrimSpace(dsn))
	case "postgres", "pgx", "postgresql", "pg":
		return parseURLDSN("postgres", strings.TrimSpace(dsn))
	case "sqlserver", "mssql", "sql-server":
		return parseURLDSN("sqlserver", strings.TrimSpace(dsn))
	case "oracle", "ora":
		return parseURLDSN("oracle", strings.TrimSpace(dsn))
	default:
		return DSNParts{}, fmt.Errorf("engine %q does not support DSN overrides", engine)
	}
}

func parseMySQLDSN(s string) (DSNParts, error) {
	if s == "" {
		return DSNParts{}, fmt.Errorf("empty DSN")
	}
	if strings.HasPrefix(strings.ToLower(s), "mysql://") {
		return parseURLDSN("mysql", s)
	}
	idx := strings.LastIndex(s, "@tcp(")
	if idx < 0 {
		return DSNParts{}, fmt.Errorf("expected mysql DSN like <user>:<pass>@tcp(host:port)/db")
	}
	userinfo := s[:idx]
	rest := s[idx+len("@tcp("):]
	end := strings.Index(rest, ")")
	if end < 0 {
		return DSNParts{}, fmt.Errorf("missing ')' after tcp address")
	}
	addr := rest[:end]
	after := rest[end+1:]
	if !strings.HasPrefix(after, "/") {
		return DSNParts{}, fmt.Errorf("missing database after tcp(...)")
	}
	dbPart := after[1:]
	if q := strings.Index(dbPart, "?"); q >= 0 {
		dbPart = dbPart[:q]
	}
	user, pass := userinfo, ""
	if c := strings.Index(userinfo, ":"); c >= 0 {
		user = userinfo[:c]
		pass = userinfo[c+1:]
	}
	host, port := addr, "3306"
	if h, p, err := net.SplitHostPort(addr); err == nil {
		host, port = h, p
	} else if strings.Contains(addr, ":") && !strings.HasPrefix(addr, "[") {
		return DSNParts{}, fmt.Errorf("invalid mysql host:port")
	}
	if host == "" {
		return DSNParts{}, fmt.Errorf("missing host")
	}
	if port == "" {
		port = "3306"
	}
	return DSNParts{User: user, Password: pass, Host: host, Port: port, Database: dbPart}, nil
}

func parseURLDSN(engine, raw string) (DSNParts, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return DSNParts{}, fmt.Errorf("expected URL-style DSN like scheme://<user>:<pass>@host:port/db")
	}
	scheme := strings.ToLower(u.Scheme)
	defPort, defDB, defSSL := "", "", ""
	switch engine {
	case "mysql":
		if scheme != "mysql" {
			return DSNParts{}, fmt.Errorf("expected mysql:// scheme")
		}
		defPort = "3306"
	case "postgres":
		if scheme != "postgres" && scheme != "postgresql" && scheme != "pgx" {
			return DSNParts{}, fmt.Errorf("expected postgres:// or postgresql:// scheme")
		}
		defPort, defSSL = "5432", "disable"
	case "sqlserver":
		if scheme != "sqlserver" && scheme != "mssql" {
			return DSNParts{}, fmt.Errorf("expected sqlserver:// scheme")
		}
		defPort, defDB, defSSL = "1433", "master", "disable"
	case "oracle":
		if scheme != "oracle" {
			return DSNParts{}, fmt.Errorf("expected oracle:// scheme")
		}
		defPort = "1521"
	default:
		return DSNParts{}, fmt.Errorf("engine %q does not support DSN overrides", engine)
	}
	host := u.Hostname()
	if host == "" {
		return DSNParts{}, fmt.Errorf("missing host")
	}
	port := u.Port()
	if port == "" {
		port = defPort
	}
	user, pass := "", ""
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	q := u.Query()
	if engine == "sqlserver" {
		if d := q.Get("database"); d != "" {
			dbName = d
		} else if dbName == "" {
			dbName = defDB
		}
	} else if engine == "oracle" {
		if d := q.Get("database"); d != "" {
			dbName = d
		}
	}
	ssl := ""
	if engine == "postgres" {
		ssl = q.Get("sslmode")
		if ssl == "" {
			ssl = defSSL
		}
	} else if engine == "sqlserver" {
		ssl = q.Get("encrypt")
		if ssl == "" || ssl == "false" {
			ssl = "disable"
		} else if ssl == "true" {
			ssl = "require"
		}
	}
	return DSNParts{
		User: user, Password: pass, Host: host, Port: port,
		Database: dbName, SSLMode: ssl,
	}, nil
}
