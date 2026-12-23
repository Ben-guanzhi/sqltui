package readonly

// SQLite deny list. References (official docs):
// - load_extension loads shared libraries: https://www.sqlite.org/c3ref/load_extension.html
// - writefile/readfile fileio extension: https://www.sqlite.org/src/file/ext/misc/fileio.c
// - ATTACH/DETACH/PRAGMA/VACUUM/REINDEX/ANALYZE: https://www.sqlite.org/lang.html
// - sqlite_master/sqlite_schema system catalogs: https://www.sqlite.org/schematab.html
func checkSQLite(toks []token) error {
	denied := map[string]string{
		"LOAD_EXTENSION": "loads arbitrary shared library (RCE)", "WRITEFILE": "writes host file via fileio",
		"READFILE": "reads host file via fileio", "EDIT": "interactive edit side effect",
		"FTS3_TOKENIZER": "memory pointer disclosure", "PRAGMA": "session/file pragma",
		"ATTACH": "attaches database file", "DETACH": "detaches database", "VACUUM": "maintenance write",
		"REINDEX": "maintenance write", "ANALYZE": "maintenance write",
		"SQLITE_MASTER": "system catalog access", "SQLITE_SCHEMA": "system catalog access",
		"SQLITE_TEMP_MASTER": "system catalog access", "SQLITE_TEMP_SCHEMA": "system catalog access",
		"RANDOM": "volatile/random function",
	}
	if err := deniedAny(toks, denied); err != nil {
		return err
	}
	return nil
}
