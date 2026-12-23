-- dialect: sqlserver
SELECT * FROM OPENROWSET(BULK '/etc/passwd', SINGLE_CLOB) AS x
