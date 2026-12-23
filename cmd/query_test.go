package cmd

import "testing"

func TestValidateReadOnlySQL(t *testing.T) {
	allowed := []string{
		"SELECT id, amount FROM orders WHERE status = 'paid'",
		"WITH t AS (SELECT 1 AS x) SELECT x FROM t",
		"EXPLAIN SELECT * FROM orders",
		"SHOW TABLES",
		"DESCRIBE orders",
		"SELECT 'delete; drop' AS txt",
		"SELECT id FROM orders -- comment; delete\n",
	}
	for _, s := range allowed {
		if err := validateReadOnlySQL(s); err != nil {
			t.Errorf("expected allowed: %q, got %v", s, err)
		}
	}
	rejected := []string{
		"",
		"DELETE FROM orders",
		"UPDATE orders SET status = 'paid'",
		"INSERT INTO orders VALUES (1)",
		"SELECT * FROM orders RETURNING id",
		"SELECT * FROM orders; SELECT 1",
		"SELECT * FROM orders;",
		"SELECT * FROM information_schema.tables",
		"SELECT * FROM mysql.user",
		"SELECT * FROM pg_catalog.pg_tables",
		"SELECT * FROM sqlite_master",
		"SELECT * INTO OUTFILE '/tmp/x' FROM orders",
		"WITH x AS (DELETE FROM orders RETURNING id) SELECT * FROM x",
	}
	for _, s := range rejected {
		if err := validateReadOnlySQL(s); err == nil {
			t.Errorf("expected rejected: %q", s)
		}
	}
}
