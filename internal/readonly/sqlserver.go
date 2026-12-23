package readonly

import "fmt"

// SQL Server deny list. References (official docs):
// - SELECT INTO creates a table: https://learn.microsoft.com/sql/t-sql/queries/select-into-clause-transact-sql
// - OPENROWSET / OPENQUERY / OPENDATASOURCE external access: https://learn.microsoft.com/sql/t-sql/functions/openrowset-transact-sql
// - Table hints TABLOCKX/HOLDLOCK/UPDLOCK/XLOCK take locks: https://learn.microsoft.com/sql/t-sql/queries/hints-transact-sql-table
// - xp_cmdshell / sp_OACreate: https://learn.microsoft.com/sql/relational-databases/system-stored-procedures/xp-cmdshell-transact-sql
// - WAITFOR / DBCC / BACKUP / RESTORE / SHUTDOWN / KILL: https://learn.microsoft.com/sql/t-sql/language-reference
func checkSQLServer(toks []token) error {
	denied := map[string]string{
		"OPENROWSET": "external/BULK file access", "OPENQUERY": "linked-server write/read",
		"OPENDATASOURCE": "external data source", "OPENXML": "external/XML side effect",
		"XP_CMDSHELL": "OS command execution", "SP_EXECUTESQL": "dynamic SQL execution",
		"SP_OACREATE": "COM object creation", "SP_OAMETHOD": "COM method call", "SP_OADESTROY": "COM object destruction",
		"WAITFOR": "delay/lock DoS", "DBCC": "database console command side effects",
		"BACKUP": "database backup I/O", "RESTORE": "database restore/write", "SHUTDOWN": "server shutdown",
		"KILL": "session termination", "TABLOCKX": "exclusive table lock", "TABLOCK": "table lock",
		"HOLDLOCK": "lock hint", "UPDLOCK": "update lock hint", "XLOCK": "exclusive lock hint",
		"NEWID": "volatile/random function",
	}
	if err := deniedAny(toks, denied); err != nil {
		return err
	}
	// System catalog/DMV access (e.g. sys.dm_exec_requests) can leak session
	// and query information: https://learn.microsoft.com/sql/relational-databases/system-dynamic-management-views/system-dynamic-management-views
	for i, t := range toks {
		if !t.quoted && t.upper == "SYS" && i+1 < len(toks) && toks[i+1].upper == "." {
			return fmt.Errorf("forbidden system catalog access (sys.*)")
		}
	}
	return nil
}
