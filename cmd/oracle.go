package cmd

import (
	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/ui/dbmode"
)

var oracleCmd = &cobra.Command{
	Use:   "oracle",
	Short: "Connect to an Oracle database",
	Long: `Connect to a live Oracle database.

A connection form opens first, asking for host, port, user, password and
database/service name. It is prefilled from the saved config
(~/.config/sqltui/config.yaml) and ctrl+s stores the values back for next time.

After connecting, the schema browser lists the server's schemas and tables:
selecting a table loads its rows into a tab, and :query runs any SQL statement
against the live connection (non-query statements report rows affected).`,
	Example: `  # open the connection form, prefilled from the saved config
  sqltui oracle`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireTTY("sqltui query --driver oracle --sql \"SELECT 1\""); err != nil {
			return err
		}
		return dbmode.Run(dbmode.KindOracle)
	},
}

func init() {
	rootCmd.AddCommand(oracleCmd)
}
