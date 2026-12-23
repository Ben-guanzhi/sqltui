package readonly

// MySQL/MariaDB deny list. References (official docs):
// - SELECT ... INTO OUTFILE/DUMPFILE writes server files: https://dev.mysql.com/doc/refman/8.0/en/select-into.html
// - LOAD_FILE reads server files: https://dev.mysql.com/doc/refman/8.0/en/string-functions.html#function_load-file
// - SLEEP/BENCHMARK cause DoS: https://dev.mysql.com/doc/refman/8.0/en/miscellaneous-functions.html
// - GET_LOCK family takes locks: https://dev.mysql.com/doc/refman/8.0/en/locking-functions.html
// - CALL executes stored procedures: https://dev.mysql.com/doc/refman/8.0/en/call.html
func checkMySQL(toks []token) error {
	denied := map[string]string{
		"OUTFILE": "writes server file (SELECT INTO OUTFILE)", "DUMPFILE": "writes server file (SELECT INTO DUMPFILE)",
		"LOAD_FILE": "reads server file", "SLEEP": "DoS via sleep", "BENCHMARK": "CPU DoS",
		"GET_LOCK": "session lock", "RELEASE_LOCK": "session lock", "IS_FREE_LOCK": "session lock",
		"IS_USED_LOCK": "session lock", "MASTER_POS_WAIT": "replication side effect",
		"WAIT_FOR_EXECUTED_GTID_SET": "replication wait", "SYS_EXEC": "command execution",
		"SYS_EVAL": "expression execution", "CALL": "stored procedure execution",
		"RAND": "volatile/random side-effect function", "RANDOM": "volatile/random side-effect function",
	}
	if err := deniedAny(toks, denied); err != nil {
		return err
	}
	return nil
}
