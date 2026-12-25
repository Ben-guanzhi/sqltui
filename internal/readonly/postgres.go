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
// - dblink: https://www.postgresql.org/docs/current/dblink-connect.html
// - FOR UPDATE/SHARE: https://www.postgresql.org/docs/current/sql-select.html#SQL-FOR-UPDATE-SHARE
// Rank 0 = forbidden under every policy; rank 1 = needs --allow-write.
func checkPostgres(toks []token, policy Policy) error {
	denied := map[string]denyRule{
		"COPY":      rule("COPY TO/FROM file or PROGRAM executes I/O/RCE"),
		"LOAD_FILE": rule("server file read"), "PG_READ_FILE": rule("server file read"), "PG_READ_BINARY_FILE": rule("server file read"),
		"PG_LS_DIR": rule("server directory read"), "PG_STAT_FILE": rule("server file stat"),
		"LO_EXPORT": rule("large object export to file"), "LO_IMPORT": rule("large object import from file"),
		"LO_CREATE": rule("large object write"), "LO_FROM_BYTEA": rule("large object write"), "LO_UNLINK": rule("large object delete"),
		"LO_PUT": rule("large object write"), "PG_SLEEP": rule("DoS via sleep"), "PG_SLEEP_FOR": rule("DoS via sleep"),
		"PG_SLEEP_UNTIL": rule("DoS via sleep"),
		"NEXTVAL":        rule("sequence side effect (write)"), "SETVAL": writeRule("sequence side effect (write)"),
		"TXID_CURRENT": rule("allocates transaction id"), "TXID_CURRENT_IF_ASSIGNED": rule("transaction id side effect"),
		"PG_ADVISORY_LOCK": rule("advisory lock"), "PG_ADVISORY_LOCK_SHARED": rule("advisory lock"),
		"PG_TRY_ADVISORY_LOCK": rule("advisory lock"), "PG_TRY_ADVISORY_LOCK_SHARED": rule("advisory lock"),
		"SET_CONFIG": writeRule("mutates session config"),
		"DBLINK":     rule("remote SQL/SSRF"), "DBLINK_EXEC": rule("remote SQL/write"),
		"DBLINK_CONNECT": rule("remote connection"), "DBLINK_SEND_QUERY": rule("remote SQL"),
		"PG_TERMINATE_BACKEND": rule("terminates sessions"),
		"PG_CANCEL_BACKEND":    rule("cancels sessions"), "PG_RELOAD_CONF": rule("server config side effect"),
		"PG_ROTATE_LOGFILE": rule("server file side effect"), "PG_NOTIFY": rule("notification side effect"),
		"RANDOM": rule("volatile/random function"), "GEN_RANDOM_UUID": rule("volatile function"),
	}
	return deniedAny(toks, denied, policy)
}
