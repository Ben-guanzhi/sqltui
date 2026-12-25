package readonly

// MySQL/MariaDB deny list. References (official docs):
// - SELECT ... INTO OUTFILE/DUMPFILE writes server files: https://dev.mysql.com/doc/refman/8.0/en/select-into.html
// - LOAD_FILE reads server files: https://dev.mysql.com/doc/refman/8.0/en/string-functions.html#function_load_file
// - SLEEP/BENCHMARK cause DoS: https://dev.mysql.com/doc/refman/8.0/en/miscellaneous-functions.html
// - GET_LOCK family takes locks: https://dev.mysql.com/doc/refman/8.0/en/locking-functions.html
// - CALL executes stored procedures: https://dev.mysql.com/doc/refman/8.0/en/call.html
// Rank 0 = forbidden under every policy; rank 1 = needs --allow-write.
func checkMySQL(toks []token, policy Policy) error {
	denied := map[string]denyRule{
		"OUTFILE": rule("writes server file (SELECT INTO OUTFILE)"), "DUMPFILE": rule("writes server file (SELECT INTO DUMPFILE)"),
		"LOAD_FILE": rule("reads server file"),
		"SLEEP":     rule("DoS via sleep"), "BENCHMARK": rule("CPU DoS"),
		"GET_LOCK": rule("session lock"), "RELEASE_LOCK": rule("session lock"), "IS_FREE_LOCK": rule("session lock"),
		"IS_USED_LOCK": rule("session lock"), "MASTER_POS_WAIT": rule("replication side effect"),
		"WAIT_FOR_EXECUTED_GTID_SET": rule("replication wait"),
		"SYS_EXEC":                   writeRule("command execution"), "SYS_EVAL": writeRule("expression execution"),
		"CALL": rule("stored procedure execution"),
		"RAND": rule("volatile/random side-effect function"), "RANDOM": rule("volatile/random side-effect function"),
	}
	return deniedAny(toks, denied, policy)
}
