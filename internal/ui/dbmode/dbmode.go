// Package dbmode wires the live-database mode into the UI: the mysql /
// postgres / redis subcommands start an empty workspace with a connection
// form overlay on top, then browse schemas, tables and keys through the
// shared overlay system.
package dbmode

import (
	"fmt"
	"strings"
	"sync"

	"github.com/Ben-guanzhi/dbcore/usability"
	"github.com/LinPr/sqltui/internal/config"
	"github.com/LinPr/sqltui/internal/ui"
	"github.com/LinPr/sqltui/internal/ui/popup" // register the base overlay factories
)

// Engine kinds accepted by Run.
const (
	KindMysql       = "mysql"
	KindPostgres    = "postgres"
	KindRedis       = "redis"
	KindOpenObserve = "openobserve"
	KindSqlServer   = "sqlserver"
	KindOracle      = "oracle"
)

// Run starts the UI in database mode for one engine kind. 波 100 进程插件化：
// the built-in kinds are MySQL / Redis / OpenObserve (and SQLite in file mode);
// anything else found beside the executable as sqltui-plugin-<kind> is also
// accepted — the form's dial spawns that plugin per connection. Unknown kinds
// get a clear list of what IS available instead of a bare rejection.
func Run(kind string) error {
	switch kind {
	case KindMysql, KindPostgres, KindRedis, KindOpenObserve, KindSqlServer, KindOracle:
	default:
		available := PluginKinds()
		found := false
		for _, k := range available {
			if strings.EqualFold(k, kind) {
				found = true
				kind = k // use the discovered spelling
				break
			}
		}
		if !found {
			hint := "put sqltui-plugin-<kind> beside the executable, or rebuild with -tags extra_engines"
			if len(available) > 0 {
				hint = "available plugins: " + strings.Join(available, ", ") + "; " + hint
			}
			return fmt.Errorf("unknown database kind %q — %s", kind, hint)
		}
	}

	uiConf, err := config.ReadUIConfig()
	if err != nil {
		uiConf = config.DefaultUIConfig()
	}

	RegisterFactories(kind)

	// Usability metrics (S-01): a no-op unless POLYDB_USABILITY=1. The file
	// lives in the user config dir next to the other sqltui state; never uploaded.
	um := usability.Open("sqltui", config.UsabilityPath())
	popup.UseMetrics(um)
	defer um.Close()

	app := ui.New(ui.Options{
		ThemeName:      uiConf.Theme,
		ShowBorders:    uiConf.ShowBorders,
		ShowRowNumbers: uiConf.ShowRowNumbers,
	})
	app.PushOverlay(newConnForm(app, kind))

	runErr := ui.Run(app) // closes the app's live connections on exit
	return runErr
}

// --- factory registration ------------------------------------------------------

var (
	registerOnce sync.Once

	// Pristine factories captured before any wrapping, so repeated
	// registration can never nest wrappers.
	origQuery  func(ui.AppContext, string) (ui.Overlay, error)
	origSchema func(ui.AppContext, string) (ui.Overlay, error)

	// cachedOobeSchema is the singleton schema overlay for OpenObserve.
	// Reusing it preserves cursor/offset when the user navigates back from a table.
	cachedOobeSchema ui.Overlay
)

// RegisterFactories installs the database-mode overlay factories:
//
//   - "opentable": load one live table into a new tab (ns "\t" table arg,
//     matching the schema browser's dispatch encoding),
//   - "connect": reopen the connection form for the current kind,
//   - redis only: "query" and "schema" are wrapped so that, with a live
//     key-value connection, they open the raw-command prompt and the key
//     browser instead; without one they delegate to the originals.
func RegisterFactories(kind string) {
	popup.Register() // base factories must exist before we capture/wrap them
	registerOnce.Do(func() {
		origQuery = ui.Factories["query"]
		origSchema = ui.Factories["schema"]
		// 换连接必须弃掉单例 schema 浏览器：它构造时捕获了 ctx.Backend()，
		// 复用会让重连后的 org/host 仍从旧连接拉取。
		ui.SetOnBackendChanged(func() { cachedOobeSchema = nil })
	})

	ui.Factories["opentable"] = openTableFactory
	popup.RegisterCommand(popup.Command{Name: "connect", Description: "open the database connection form"},
		func(ctx ui.AppContext, arg string) (ui.Overlay, error) {
			return newConnForm(ctx, kind), nil
		})

	if kind == KindOpenObserve {
		ui.Factories["schema"] = func(ctx ui.AppContext, arg string) (ui.Overlay, error) {
			// Reuse cached instance to preserve cursor position across navigations.
			if cachedOobeSchema != nil {
				return cachedOobeSchema, nil
			}
			ov := popup.NewOobeSchemaOverlay(ctx)
			if ov == nil {
				if origSchema != nil {
					return origSchema(ctx, arg)
				}
				return nil, fmt.Errorf("schema: no oobe connection")
			}
			cachedOobeSchema = ov
			return ov, nil
		}
		return
	}

	if kind != KindRedis {
		return
	}
	ui.Factories["query"] = func(ctx ui.AppContext, arg string) (ui.Overlay, error) {
		if ctx.KV() != nil {
			return newRedisPrompt(ctx, arg), nil
		}
		if origQuery != nil {
			return origQuery(ctx, arg)
		}
		return nil, fmt.Errorf("query: no connection")
	}
	ui.Factories["schema"] = func(ctx ui.AppContext, arg string) (ui.Overlay, error) {
		if kv := ctx.KV(); kv != nil {
			return newKeyBrowser(kv, len(ctx.Tabs())), nil
		}
		if origSchema != nil {
			return origSchema(ctx, arg)
		}
		return nil, fmt.Errorf("schema: no connection")
	}
}

// splitTableArg decodes the "ns\ttable" argument produced by the schema
// browser; a plain table name (no tab) is accepted with an empty namespace.
func splitTableArg(arg string) (ns, table string) {
	if i := strings.IndexByte(arg, '\t'); i >= 0 {
		return arg[:i], arg[i+1:]
	}
	return "", arg
}
