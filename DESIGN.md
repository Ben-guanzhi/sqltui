# sqltui — Architecture & Feature Specification

sqltui is a terminal UI for viewing and querying tabular data. It has two modes:

- **File mode** (`sqltui [files...]`): open data files (csv/tsv/dsv/json/jsonl/parquet/excel/sqlite/fwf/logfmt/markdown/html), browse them as tabs, run SQL against them via an embedded in-memory SQLite engine (`modernc.org/sqlite`, no CGO).
- **Database mode** (`sqltui mysql|postgres|sqlserver|oracle|redis|openobserve`): connect to a live database, browse tables, run statements. SQL engines dial through the shared `dbcore` kernel (`internal/db/core`); engines not linked into the binary run as `sqltui-plugin-<kind>` child processes (`internal/db/pluginwire`).
- **Headless mode** (`sqltui query|schema|session|explain|lint|dialects|engines|probe|doctor|capabilities|plugin|config`): the same connection/validation layers exposed as machine-readable CLI for scripts and agents (see `AGENTS.md` and `docs/cli.md`).

All interactive modes share one UI: tabbed table viewer + row-detail sheet + command palette + overlays.

## Naming discipline

Do not reference any external project by name in new code, comments, docs or
identifiers. Use neutral vocabulary: frame, tab, pane, sheet, palette, overlay,
prompt.

**Known exceptions (not enforced by CI):** `internal/db/oobe/` is named after
OpenObserve, `sqltui openobserve` is a subcommand alias `oo`, and the DESIGN.md
/ README database list names vendors explicitly so users can find the right
subcommand. Renaming is deferred — treat the rule as "don't add new violations",
not "no violations exist".

## Directory layout

```
cmd/                    cobra CLI: root (file mode) + interactive engine subcommands
                        + headless commands (query, schema, session, explain, lint,
                        dialects, dialectprobe, engines, probe, doctor, capabilities,
                        version, config, plugin, quickstart, account probes)
                        + plugin entry points (sqltui-plugin-<kind>)
internal/
  data/                 Frame model (immutable once published; frame.go) + infer.go,
                        search.go, stats.go, concat.go
  query/                embedded SQLite engine over frames + SQL autocompletion
  reader/               format readers (registry + Source/Paged contracts)
  writer/               format writers (registry; CSV formula-injection guard)
  theme/                theme.go contract + 43 built-in palettes
  config/               YAML config, legacy JSON migration, validation/repair
  errcode/              single-source error registry + generated-doc renderer
  guard/                ExecuteGuarded: the one execution entry (read-only + cost/PII hooks)
  readonly/             dialect-aware fail-closed read-only SQL validator
  redact/               DSN/secret redaction for logs and history
  history/              opt-in redacted query history
  db/                   Backend/KVBackend capability interfaces (backend.go, backup.go)
    core/               adapts dbcore.SQLDriver to db.Backend (catalog, routing, quoting)
    pluginbe/           plugin host: spawn, verify manifest, process lifecycle
    pluginwire/         NDJSON wire protocol with typed cells (int64/float64/bool/time/NULL)
    pluginsdk/          helper SDK for plugin entry points
    mysqlbe/ sqlitebe/  linked engine wrappers (thin)
    postgresbe/ sqlserverbe/ oraclebe/ redisbe/  plugin/extra_engines wrappers
    oobe/               built-in OpenObserve HTTP/SSE client
  ui/                   bubbletea app: overlay.go contract, app, pane, tableview, sheet,
                        statusbar, searchbar, keymap, compositor, hooks (AppContext/Factories)
    popup/              modal overlays registered through one explicit registry
    dbmode/             connection form, schema browser, redis browser, plugin routing
    plot/               histogram + scatter rendering
tools/                  sbomgen, specgen, coldstartcheck, readonlycheck
```

## Bubble Tea v2 cheatsheet (VERIFIED — training data may be stale)

- Imports: `tea "charm.land/bubbletea/v2"`, `"charm.land/lipgloss/v2"`, `"charm.land/bubbles/v2/..."` (NOT github.com/charmbracelet paths).
- `type Model interface { Init() tea.Cmd; Update(tea.Msg) (tea.Model, tea.Cmd); View() tea.View }` — View returns `tea.View`, not string.
- Build views with `v := tea.NewView(content); v.AltScreen = true; v.BackgroundColor = c; v.MouseMode = ...`.
- Key input arrives as `tea.KeyPressMsg`; `msg.String()` yields `"a"`, `"A"`, `"ctrl+r"`, `"shift+left"`, `"enter"`, `"esc"`, `"f1"`, `"pgup"`, `"pgdown"`, `"home"`, `"end"`, `"tab"`. Match on those strings in a keymap layer.
- `tea.WindowSizeMsg{Width,Height}` sent initially and on resize.
- lipgloss v2: `lipgloss.Color(hex)` is a **function** returning `color.Color`, not a type. `lipgloss.NewStyle()...Render(s)` unchanged. Use `lipgloss.JoinHorizontal/JoinVertical/Place`.
- Overlay compositing: render base view, then splice the overlay box into its center manually (helper in ui package); v2.0.8 has no public layer API.
- Check any uncertain API with `go doc charm.land/bubbletea/v2 <Symbol>` before use.

## Core contracts

- `data.Frame` / `data.Column` / `data.DType`: columnar table; cell values are exactly `nil | string | int64 | float64 | bool | time.Time`. Once published a frame is immutable — cell storage is unexported, transforms return new frames, and `AppendRow` is build-time only. Caches (fold/width) key on frame identity. `Frame.Truncated` marks a row-capped frame and must be surfaced on export.
- `reader.Reader.Read(*Source, Options) ([]NamedFrame, error)`; register via `reader.Register(format, r)` in `init()`. `reader.Paged` lets oversized paged formats open a bounded preview instead of materializing.
- `writer.Writer.Write(io.Writer, *data.Frame, Options) error`; register via `writer.Register`.
- `theme.Palette` (pure data) → `theme.New` derives all lipgloss styles.
- `db.Backend` (SQL engines) and `db.KVBackend` (KV) plus capability interfaces (`MultiRunner`, `Namespaced`, `Paged`, `BoundRunner`, `ContextRunner`, `Canceler`, `BrowseBackend`, `ErBackend`, `DumpBackend`/`BackupBackend`, `Quoter`/`Escaper`, `TableTargeter`, ...). UI and CLI discover capabilities by type assertion instead of widening `Backend`.
- `db/pluginwire`: NDJSON request/response with `ProtocolVersion=1` and `PluginAPIVersion=2`; each cell is explicitly type-tagged so JSON cannot collapse `int64`/`float64`/`time.Time`/`NULL`.
- `errcode.Registry`: single source for `{Exit, Hint, Retryable}`; CLI structured errors, `sqltui capabilities`, generated `docs/errors.md` and the agent-spec tables (`docs/agent_spec.md.in` → `AGENTS.md`/`SKILL.md`) all derive from it (`go run ./tools/specgen`).
- `ui.Overlay { Update(tea.Msg) (Overlay, tea.Cmd); View(w, h int, th *theme.Theme) string }`; close by returning `ui.CloseOverlay` cmd; errors via `ui.ErrorMsg`; toasts via `ui.ToastMsg`. Overlays are constructed through `ui.Factories` (popup's explicit `Register()`).

## UI specification

### Main screen

```
┌ tab bar / status ────────────────────────────────┐
│ table view (or sheet view)                       │
│ ...                                              │
├──────────────────────────────────────────────────┤
│ status bar: Tab i/n | Row r | k x m | breadcrumb │  + search bar when active
└──────────────────────────────────────────────────┘
```

- **Tabs**: each loaded table is a tab. Each tab (pane) holds a **stack of frames**: the base frame plus one frame per applied operation (query/filter/select/order/search/cast). A breadcrumb in the status bar shows the history, e.g. `table > filter > sort`. `q` pops one level; when the stack has one frame, `q` closes the tab; closing the last tab quits.
- **Table view**: striped rows, bold header, optional row-number gutter, optional borders. Two column modes toggled with `w`: *compact* (shrink columns so everything fits) and *expanded* (natural widths, horizontal scroll; `_`/`$` first/last column). Selected row highlighted.
- **Sheet view** (`enter`): vertical field-per-line detail of the selected row, scrollable, `c` copies row via OSC52, `q`/`esc` returns.
- **Search bar**: `/` fuzzy, `s` exact. Live filtering as you type; `enter` commits the filtered frame onto the stack, `esc` cancels.
- **Status bar**: colored tag segments — tab index, row position, shape (`rows x cols`), breadcrumb.

### Default keymap (table view)

| Key | Action |
|---|---|
| `up`/`k`, `down`/`j` | move row |
| `left`/`h`, `right`/`l` | horizontal scroll (expanded mode) |
| `g`/`home`, `G`/`end` | first / last row |
| `ctrl+u`/`ctrl+j` | half page up/down |
| `pgup`/`ctrl+b`, `pgdown`/`ctrl+f` | page up/down |
| `_` / `$` | first / last column |
| `enter` | open sheet view |
| `w` | toggle fit / wide (compact/expanded) columns |
| `i` | table info overlay |
| `R` | jump to random row |
| `1`-`9` | go-to-row prompt (digit prefilled) |
| `/`, `s` | fuzzy / exact search |
| `:` | command palette |
| `t` | tab switcher |
| `H`/`shift+left`, `L`/`shift+right` | prev / next tab |
| `q` | pop frame stack / close tab |
| `Q` | quit app |
| `f1` / `?` | help overlay |

### Command palette (`:`)

Fuzzy-filterable list; typing a registered prefix + space switches to an inline
prompt. Commands (name → behavior):

`query`/`q` full SQL editor with completion • `select`/`s` inline SELECT list •
`filter`/`f` inline WHERE clause • `order`/`o`/`sort` inline ORDER BY •
`search` exact search • `fuzzysearch` fuzzy search • `schema` schema browser
(all loaded tables; enter jumps) • `info` table info • `export` export wizard •
`import` import wizard • `cast` column type cast • `register` name the current
frame for SQL • `histogram` histogram builder • `scatterplot` scatter builder •
`edit` open frame in $EDITOR as CSV, reimport on save • `theme` theme selector
with live preview • `toggleborders` • `togglerownumbers` • `reset` back to base
frame • `reloadconfig` • `help` • `quit`

### SQL semantics (file mode)

- Engine: in-memory SQLite (modernc driver, already a dependency).
- Every loaded frame is registered as a table under its tab name; the current
  frame is also registered as `_` (quoted) so `select * from _ where ...` works.
- Inline prompts expand to: `SELECT <input> FROM _` / `SELECT * FROM _ WHERE <input>` / `SELECT * FROM _ ORDER BY <input>`.
- Full-query results open as a **new tab**; inline-prompt results push onto the
  current pane's stack.
- Completion: SQL keywords + column names of the current frame + registered table names.

### Database mode

- Subcommand opens a **connection form overlay** (prefilled from config, ctrl+s saves) on top of an empty workspace.
- On connect: schema browser lists namespaces/tables; selecting a table loads `SELECT * ... LIMIT 200` into a new tab.
- Supported databases and their default dial route:
  - **SQLite**: file mode (no subcommand) or `query --driver sqlite --sqlite`; built in via `modernc.org/sqlite`
  - **MySQL**: `sqltui mysql`; go-sql-driver/mysql linked in the default binary
  - **PostgreSQL**: `sqltui postgres`; process plugin by default (`jackc/pgx` inside the plugin)
  - **SQL Server**: `sqltui sqlserver`; process plugin; retains cross-database browsing
  - **Oracle**: `sqltui oracle`; process plugin (`sijms/go-ora`, pure Go, no Oracle Client required)
  - **Redis**: `sqltui redis`; process plugin; KV browser and 230+ command completion
  - **OpenObserve**: `sqltui openobserve` (alias `oo`); built-in HTTP/SSE client (`internal/db/oobe/`), no driver
- Plugin model: one child process per connection, `sqltui-plugin-<kind>` discovered beside the executable or in `SQLTUI_PLUGIN_DIR`; each connection dies with its process, so a driver crash is contained to one tab. Hash pins live in `sqltui-plugins.sha256`; env-selected directories load only registered plugins (`PLUGIN_UNTRUSTED` otherwise). Engine availability is reported by the route actually dialled: `plugin_missing` (fixable by installing a plugin) vs `driver_missing` (not repairable in this build). `-tags extra_engines` links every driver in-process as a compatibility path.
- Kernel split: catalog SQL, statement routing (including `RETURNING` and `DESC/DESCRIBE`), identifier quoting, literals and row limits live in `dbcore` and are adapted once by `internal/db/core`. Per-engine wrappers keep only the UI engine word, title, `FROM` spelling, `CurrentNS` and `LastInsertID` visibility.
- `:query` runs against the live backend (not the embedded engine). Non-query statements show rows-affected as a toast. Dangerous statements go through a risk-confirmation overlay (`confirmrisk`).
- Redis: key browser grouped by type as the schema overlay; selecting a key shows its rendered value in a sheet; `:query` prompt executes raw redis commands, result shown as pretty JSON in a sheet.
- Recent capability-backed overlays: data dictionary (`:dict`), index browser/delete (`:indexes`), data generation (`:gendata`), SQL snippets (`:snip`/`:snips`), server sessions/terminate (`:procs`), server variables (`:vars`), favorites, backup/restore, ER diagram, multi-result tabs for statements returning several result sets. Command completion from `redisbe.CommandHelps`.

## CLI (file mode flags)

`-f/--format`, `--separator`, `--quote-char`, `--no-header`, `--ignore-errors`,
`--infer-schema no|fast|safe`, `--infer-types`, `--truncate-ragged-lines`,
`--widths`, `--separator-length`, `--no-flexible-width`, `--sqlite-key`,
`--multiparts` (already wired in cmd/root.go). `-` reads stdin. http(s) URLs
download to a temp file.

## Themes

43 built-in palettes in `internal/theme/builtin.go` (dark & light: catppuccin
variants, dracula, nord, gruvbox, solarized, tokyo-night, monokai, one-dark,
github, ayu, rose-pine, everforest, kanagawa, zenburn, material, ...).
`theme.Builtin(name)` lookup + `theme.Names()` sorted. Default `sorbet`
(warm pastel: yellow/orange leading, sky blue/mint supporting).
Selected theme + border/row-number toggles persist in the YAML config
(`~/.config/sqltui/config.yaml`, new `ui` section). A legacy `config.json`
next to it is migrated on load and left in place.

## Headless CLI and safety model

- Credentials for CLI commands come only from `SQLTUI_DSN_<ENGINE>` or the `0600` file named by `SQLTUI_DSN_FILE`; `--dsn` with a plaintext password is deprecated and rejected (`INSECURE_DSN`) unless `--allow-plaintext-secret` is explicit. Outputs are redacted (`internal/redact`); history is opt-in and redacted.
- Query execution has independent layers: (1) `internal/readonly.ValidateStmt` — fail-closed tokenizer/structure checks plus per-dialect deny lists and bypass corpus, gated by a statement policy (`PolicyReadOnly` default; `PolicyWrite`/`PolicyDDL` reachable only through the explicit `--allow-write`/`--allow-ddl` flags or the TUI risk-confirmation overlay). Deny entries carry a rank: DML words unlock at `PolicyWrite`, schema words at `PolicyDDL`, and rank-0 entries (file I/O, RCE, locks, privilege, attach) stay forbidden under every policy; (2) `internal/guard.ExecuteGuardedPolicy` — the single execution entry used by CLI and the TUI query editor, also applying the cost guard (`ExecuteGuarded` is its read-only default); (3) database-side read-only session (`SET SESSION TRANSACTION READ ONLY`, `SET default_transaction_read_only = on`, `PRAGMA query_only = 1`, `SET TRANSACTION READ ONLY`; SQL Server has no session mode and relies on account permissions) — deliberately skipped under a write policy, where the statement policy is the guard, and reported as `WRITE_POLICY_ACTIVE`; (4) cost guard (`EXPLAIN` row threshold / `--allow-expensive`), applied to read-only statements only; (5) `--redact off|pii` (warn by default, redact on request).
- Structured errors: `{code, exit_code, hint, retryable, message}` on stderr with `--format json`; exit codes 1 usage/config, 2 rejected, 3 execution, 4 timeout; all codes and hints come from `internal/errcode`.
- Determinism/pagination checks (`--strict`, `--deterministic`), timing/profile fields, `session` NDJSON protocol, JSON schema files in `schema/v1/`, and `sqltui explain`.
- `sqltui doctor --live` probes configured accounts for write privileges and setup session read-only where possible.

## Testing & verification

- CI (`.github/workflows/ci.yml`): `gofmt`, `go vet`, `go build`, SBOM diff gate, generated-doc sync gate, `govulncheck`, cold-start P95 regression (≤20%), governance tests (SBOM/license/complexity/coverage), agent-trace replay, full `go test ./...`, golden contract gate, and PR-diff-only `golangci-lint`.
- Golden snapshots (`testdata/golden/`, refreshed by `go run ./tools/gengolden` / `task golden` with a pinned empty plugin dir) cover help text, `engines`/`probe`/`doctor`/`version`/`capabilities`/`dialects`/`lint` JSON, query and schema samples, and cold-start baselines.
- `schema/v1/*.schema.json` validate machine-readable outputs (`TestJSONSchema`, `TestGoldenAgainstSchema`).
- Read-only validator has a bypass corpus (`testdata/readonly_bypass/`) and a dedicated `tools/readonlycheck` live harness.
- Coverage baselines (`testdata/golden/coverage_baseline.json`) include `internal/readonly`, `internal/db`, `cmd`, `internal/ui`, `internal/ui/popup` and `internal/ui/dbmode`.
- 22 benchmarks cover cold start, query RSS limits, completion scaling, and UI render/width-cache hotspots.
- Every package stays `go build ./...` green; new code must meet the complexity ceiling in `TestComplexity`.
