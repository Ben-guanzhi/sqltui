package readonly

// Oracle deny list. References (official docs):
// - UTL_FILE file access: https://docs.oracle.com/en/database/oracle/oracle-database/19/arpls/UTL_FILE.html
// - DBMS_XMLGEN dynamic SQL: https://docs.oracle.com/en/database/oracle/oracle-database/19/arpls/DBMS_XMLGEN.html
// - DBMS_LOCK locks: https://docs.oracle.com/en/database/oracle/oracle-database/19/arpls/DBMS_LOCK.html
// - Sequence NEXTVAL advances sequence: https://docs.oracle.com/en/database/oracle/oracle-database/19/sqlrf/CURRVAL-and-NEXTVAL.html
// - SELECT FOR UPDATE locks rows: https://docs.oracle.com/en/database/oracle/oracle-database/19/sqlrf/SELECT.html
func checkOracle(toks []token) error {
	if err := deniedAny(toks, map[string]string{
		"UTL_FILE": "server file read/write", "UTL_HTTP": "network request/SSRF", "UTL_INADDR": "network/DNS SSRF",
		"UTL_SMTP": "network/mail side effect", "UTL_TCP": "network socket side effect",
		"DBMS_XMLGEN": "dynamic SQL execution", "DBMS_LOCK": "lock side effect",
		"DBMS_SCHEDULER": "job scheduling side effect", "DBMS_JOB": "job scheduling side effect",
		"DBMS_PIPE": "IPC side effect", "DBMS_ALERT": "alert side effect", "DBMS_AQ": "queue write",
		"DBMS_JAVA": "JVM/OS side effect", "DBMS_SQL": "dynamic SQL", "DBMS_LDAP": "directory/network side effect",
		"NEXTVAL": "sequence advance (write)",
	}); err != nil {
		return err
	}
	return nil
}
