package db

// 驱动注册名必须与 sql.Open 的第一个参数完全一致。
// 不一致会导致 driverRegistered 误判，产生 false negative。
// 已按 dbcore 各驱动包确认：
//
//	mysql   -> go-sql-driver/mysql 注册 "mysql"
//	postgres-> jackc/pgx/v5/stdlib 注册 "pgx"
//	sqlserver -> microsoft/go-mssqldb 注册 "sqlserver"
//	oracle  -> sijms/go-ora/v2 注册 "oracle"
//	sqlite  -> modernc.org/sqlite 注册 "sqlite"
const (
	DriverMySQL     = "mysql"
	DriverPostgres  = "pgx"
	DriverSQLServer = "sqlserver"
	DriverOracle    = "oracle"
	DriverSQLite    = "sqlite"
)
