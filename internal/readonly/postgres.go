package readonly

// PostgreSQL deny list. References (official docs):
// - COPY TO file/PROGRAM: https://www.postgresql.org/docs/current/sql-copy.html
// - lo_* large object functions: https://www.postgresql.org/docs/current/lo-functions.html
// - pg_read_file / pg_ls_dir / pg_stat_file: https://www.postgresql.org/docs/current/functions-admin.html
// - pg_sleep*: https://www.postgresql.org/docs/current/functions-datetime.html#FUNCTIONS-DATETIME-DELAY
// - nextval/setval: https://www.postgresql.org/docs/current/functions-sequence.html
// - txid_current: https://www.postgresql.org/docs/current/functions-info.html
// - advisory locks: https://www.postgresql.org/docs/current/functions-admin.html#FUNCTIONS-ADVISORY-LOCKS
// - set_config: https://www.postgresql.org/docs/current/functions-admin.html#FUNCTIONS-SYSTEM-ADMIN
// - dblink: https://www.postgresql.org/docs/current/contrib-dblink-function.html
// - FOR UPDATE/SHARE: https://www.postgresql.org/docs/current/sql-select.html#SQL-FOR-UPDATE-SHARE
func checkPostgres(toks []token) error {
	denied := map[string]string{
		"COPY":      "COPY TO/FROM file or PROGRAM executes I/O/RCE",
		"LOAD_FILE": "server file read", "PG_READ_FILE": "server file read", "PG_READ_BINARY_FILE": "server file read",
		"PG_LS_DIR": "server directory read", "PG_STAT_FILE": "server file stat",
		"LO_EXPORT": "large object export to file", "LO_IMPORT": "large object import from file",
		"LO_CREATE": "large object write", "LO_FROM_BYTEA": "large object write", "LO_UNLINK": "large object delete",
		"LO_PUT": "large object write", "PG_SLEEP": "DoS via sleep", "PG_SLEEP_FOR": "DoS via sleep",
		"PG_SLEEP_UNTIL": "DoS via sleep", "NEXTVAL": "sequence side effect (write)", "SETVAL": "sequence side effect (write)",
		"TXID_CURRENT": "allocates transaction id", "TXID_CURRENT_IF_ASSIGNED": "transaction id side effect",
		"PG_ADVISORY_LOCK": "advisory lock", "PG_ADVISORY_LOCK_SHARED": "advisory lock",
		"PG_TRY_ADVISORY_LOCK": "advisory lock", "PG_TRY_ADVISORY_LOCK_SHARED": "advisory lock",
		"SET_CONFIG": "mutates session config", "DBLINK": "remote SQL/SSRF", "DBLINK_EXEC": "remote SQL/write",
		"DBLINK_CONNECT": "remote connection", "DBLINK_SEND_QUERY": "remote SQL", "PG_TERMINATE_BACKEND": "terminates sessions",
		"PG_CANCEL_BACKEND": "cancels sessions", "PG_RELOAD_CONF": "server config side effect",
		"PG_ROTATE_LOGFILE": "server file side effect", "PG_NOTIFY": "notification side effect",
		"RANDOM": "volatile/random function", "GEN_RANDOM_UUID": "volatile function",
	}
	if err := deniedAny(toks, denied); err != nil {
		return err
	}
	return nil
}
