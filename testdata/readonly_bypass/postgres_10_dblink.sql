-- dialect: postgres
SELECT * FROM dblink('host=evil','SELECT 1') AS t(x int)
