package readonly

// SQLite deny list. References (official docs):
// - load_extension loads shared libraries: https://www.sqlite.org/c3ref/load_extension.html
// - writefile/readfile fileio extension: https://www.sqlite.org/src/file/ext/misc/fileio.c
// - ATTACH/DETACH/VACUUM/REINDEX/ANALYZE: https://www.sqlite.org/lang.html
// - sqlite_master/sqlite_schema system catalogs: https://www.sqlite.org/schematab.html
// Rank 0 = forbidden under every policy; rank 1 = needs --allow-write,
// rank 2 = needs --allow-ddl.
func checkSQLite(toks []token, policy Policy) error {
	denied := map[string]denyRule{
		"LOAD_EXTENSION": rule("loads arbitrary shared library (RCE)"), "WRITEFILE": rule("writes host file via fileio"),
		"READFILE": rule("reads host file via fileio"), "EDIT": rule("interactive edit side effect"),
		"FTS3_TOKENIZER": rule("memory pointer disclosure"), "PRAGMA": rule("session/file pragma"),
		"ATTACH": rule("attaches database file"), "DETACH": rule("detaches database"),
		"VACUUM":  ddlRule("maintenance write"),
		"REINDEX": ddlRule("maintenance write"), "ANALYZE": ddlRule("maintenance write"),
		"SQLITE_MASTER": rule("system catalog access"), "SQLITE_SCHEMA": rule("system catalog access"),
		"SQLITE_TEMP_MASTER": rule("system catalog access"), "SQLITE_TEMP_SCHEMA": rule("system catalog access"),
		"RANDOM": rule("volatile/random function"),
	}
	return deniedAny(toks, denied, policy)
}
