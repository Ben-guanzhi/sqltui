package readonly

import "fmt"

// SQL Server deny list. References (official docs):
// - SELECT INTO creates a table: https://learn.microsoft.com/sql/t-sql/queries/select-into-clause-transact-sql
// - OPENROWSET / OPENQUERY / OPENDATASOURCE external access: https://learn.microsoft.com/sql/t-sql/functions/openrowset-transact-sql
// - Table hints TABLOCKX/HOLDLOCK/UPDLOCK/XLOCK take locks: https://learn.microsoft.com/sql/t-sql/queries/hints-transact-sql-table
// - xp_cmdshell / sp_OACreate: https://learn.microsoft.com/sql/relational-databases/system-stored-procedures/xp-cmdshell-transact-sql
// - WAITFOR / DBCC / BACKUP / RESTORE / SHUTDOWN / KILL: https://learn.microsoft.com/sql/t-sql/language-reference
// Rank 0 = forbidden under every policy; rank 1 = needs --allow-write.
func checkSQLServer(toks []token, policy Policy) error {
	denied := map[string]denyRule{
		"OPENROWSET": rule("external/BULK file access"), "OPENQUERY": rule("linked-server write/read"),
		"OPENDATASOURCE": rule("external data source"), "OPENXML": rule("external/XML side effect"),
		"XP_CMDSHELL":   rule("OS command execution"),
		"SP_EXECUTESQL": writeRule("dynamic SQL execution"),
		"SP_OACREATE":   rule("COM object creation"), "SP_OAMETHOD": rule("COM method call"), "SP_OADESTROY": rule("COM object destruction"),
		"WAITFOR": rule("delay/lock DoS"), "DBCC": rule("database console command side effects"),
		"BACKUP": rule("database backup I/O"), "RESTORE": rule("database restore/write"), "SHUTDOWN": rule("server shutdown"),
		"KILL":     rule("session termination"),
		"TABLOCKX": rule("exclusive table lock"), "TABLOCK": rule("table lock"),
		"HOLDLOCK": rule("lock hint"), "UPDLOCK": rule("update lock hint"), "XLOCK": rule("exclusive lock hint"),
		"NEWID": rule("volatile/random function"),
	}
	if err := deniedAny(toks, denied, policy); err != nil {
		return err
	}
	// System catalog/DMV access (e.g. sys.dm_exec_requests) can leak session
	// and query information: https://learn.microsoft.com/sql/relational-databases/system-dynamic-management-views/system-dynamic-management-views
	// This is a data-exfiltration gate, so no policy relaxes it.
	for i, t := range toks {
		if !t.quoted && t.upper == "SYS" && i+1 < len(toks) && toks[i+1].upper == "." {
			return fmt.Errorf("forbidden system catalog access (sys.*)")
		}
	}
	return nil
}
