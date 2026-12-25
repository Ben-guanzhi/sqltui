package readonly

// Oracle deny list. References (official docs):
// - UTL_FILE file access: https://docs.oracle.com/en/database/oracle/oracle-database/19/arpls/UTL_FILE.html
// - DBMS_XMLGEN dynamic SQL: https://docs.oracle.com/en/database/oracle/oracle-database/19/arpls/DBMS_XMLGEN.html
// - DBMS_LOCK locks: https://docs.oracle.com/en/database/oracle/oracle-database/19/arpls/DBMS_LOCK.html
// - Sequence NEXTVAL advances sequence: https://docs.oracle.com/en/database/oracle/oracle-database/19/sqlrf/CURRVAL-and-NEXTVAL.html
// - SELECT FOR UPDATE locks rows: https://docs.oracle.com/en/database/oracle/oracle-database/19/sqlrf/SELECT.html
// Rank 0 = forbidden under every policy; rank 1 = needs --allow-write.
func checkOracle(toks []token, policy Policy) error {
	if err := deniedAny(toks, map[string]denyRule{
		"UTL_FILE": rule("server file read/write"), "UTL_HTTP": rule("network request/SSRF"), "UTL_INADDR": rule("network/DNS SSRF"),
		"UTL_SMTP": rule("network/mail side effect"), "UTL_TCP": rule("network socket side effect"),
		"DBMS_XMLGEN": rule("dynamic SQL execution"), "DBMS_LOCK": rule("lock side effect"),
		"DBMS_SCHEDULER": rule("job scheduling side effect"), "DBMS_JOB": rule("job scheduling side effect"),
		"DBMS_PIPE": rule("IPC side effect"), "DBMS_ALERT": rule("alert side effect"), "DBMS_AQ": rule("queue write"),
		"DBMS_JAVA": rule("JVM/OS side effect"), "DBMS_SQL": rule("dynamic SQL"), "DBMS_LDAP": rule("directory/network side effect"),
		"NEXTVAL": writeRule("sequence advance (write)"),
	}, policy); err != nil {
		return err
	}
	return nil
}
