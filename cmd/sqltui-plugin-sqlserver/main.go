// sqltui-plugin-sqlserver: SQL Server support as a process plugin.
// The TUI's default build ships MySQL + SQLite; this executable is discovered
// beside it and spawned per connection.
//
// The whole driver logic is the existing sqlserverbe package — the plugin is
// just a thin process shell over it.

package main

import (
	"context"
	"time"

	"github.com/LinPr/sqltui/internal/db/pluginbe"
	"github.com/LinPr/sqltui/internal/db/pluginsdk"
	"github.com/LinPr/sqltui/internal/db/sqlserverbe"
)

const pluginKind = "sqlserver"
const pluginName = "SQL Server (plugin)"

type source struct {
	*sqlserverbe.Backend
}

func (s *source) Open(spec pluginbe.ConnSpec) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	be, err := sqlserverbe.Connect(ctx, sqlserverbe.Config{
		UserName: spec.User,
		Password: spec.Password,
		Host:     spec.Host,
		Port:     spec.Port,
		DbName:   spec.Database,
	})
	if err != nil {
		return err
	}
	s.Backend = be
	return nil
}

func main() {
	pluginsdk.Main(func() pluginsdk.Source { return &source{} }, pluginKind, pluginName)
}
