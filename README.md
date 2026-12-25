# sqltui

<img src="assets/icon.png" width="96" alt="sqltui">


A lightweight terminal UI for viewing and querying tabular data — data files
and live databases — with SQL, fuzzy search, plotting and theming built in.
Written in Go on top of Bubble Tea v2.

![demo](./images/demo.gif)

## Highlights

- **Open anything tabular** — csv, tsv, dsv, json, jsonl, parquet, excel,
  sqlite, fwf, logfmt, markdown, html; stdin (`-`) and http(s) URLs too
- **SQL everywhere** — an embedded in-memory SQL engine over loaded files, or
  live statements against MySQL / PostgreSQL / SQLite / Redis
- **Tabs + frame stack** — every table is a tab; every operation (filter,
  sort, query, search, cast) layers a new frame you can pop off with `q`
- **Fuzzy & exact search** with live preview as you type — and every picker
  (schema browser, columns, themes, redis keys) is type-to-filter
- **Command palette** with fuzzy matching and inline shortcuts (`:f price > 3`)
- **Context-aware SQL completion** — tables after `FROM`, columns after
  `WHERE`, `alias.` resolution, functions, case-following
- **Histogram & scatter plots** rendered right in the terminal
- **Export** to csv, tsv, json, jsonl, parquet, markdown, excel
- **Copy & paste** — `y`/`Y` copy cell/row over OSC52 (works through SSH),
  bracketed paste into any input, terminal text selection stays untouched
- **40+ built-in themes** with live preview (default: `sorbet`, a warm
  pastel scheme), on a transparent background that blends with your
  terminal, plus `$EDITOR` round-trip editing

## Screenshots

| | |
|:--:|:--:|
| ![table](./images/table.png) <br> *Table view — stripes, gutter, status tags* | ![palette](./images/palette.png) <br> *Command palette (`:`)* |
| ![query](./images/query.png) <br> *SQL editor with autocompletion* | ![themes](./images/themes.png) <br> *Theme selector with live preview* |
| ![histogram](./images/histogram.png) <br> *Histogram (`:histogram`)* | ![scatter](./images/scatter.png) <br> *Scatter plot grouped by column* |

## Install

```sh
go build -o sqltui .
```

Try it right away with the bundled sample data:

```sh
./sqltui examples/employees.csv examples/demo.db
```

## Usage

### File mode

```sh
sqltui data.csv                     # open one file
sqltui a.csv b.parquet c.xlsx       # multiple files -> multiple tabs
sqltui database.db                  # every sqlite table becomes a tab
cat data.csv | sqltui -             # stdin
sqltui https://example.com/x.csv    # remote file
sqltui data.txt -f csv              # override format detection
sqltui --multiparts p1.csv p2.csv   # concatenate parts vertically
```

Parsing flags: `--separator`, `--quote-char`, `--no-header`,
`--ignore-errors`, `--infer-schema no|fast|safe`, `--infer-types`,
`--truncate-ragged-lines`, `--widths`, `--separator-length`,
`--no-flexible-width`, `--sqlite-key`.

### Database mode

Database mode is for server databases that need connection credentials.
SQLite databases are just files — open them directly in file mode
(`sqltui app.db`), no subcommand needed.

| Database   | Command           | Driver                                                     |
| ---------- | ----------------- | ---------------------------------------------------------- |
| MySQL      | `sqltui mysql`    | [go-sql-driver/mysql](https://github.com/go-sql-driver/mysql) |
| PostgreSQL | `sqltui postgres` | [jackc/pgx](https://github.com/jackc/pgx)                   |
| SQL Server | `sqltui sqlserver` | [microsoft/go-mssqldb](https://github.com/microsoft/go-mssqldb) |
| Oracle     | `sqltui oracle`   | [sijms/go-ora](https://github.com/sijms/go-ora)             |
| Redis      | `sqltui redis`    | [redis/go-redis](https://github.com/redis/go-redis)         |
| OpenObserve| `sqltui openobserve` (`oo`) | built-in HTTP/SSE client (streams, dashboards)       |

**Driver plugins (runtime, no rebuild).** The default binary ships MySQL and
SQLite (file mode) built in. Every other engine can arrive as a plugin
executable beside it, named `sqltui-plugin-<kind>` (`.exe` on Windows). Each
connection spawns its own plugin process; the process owns the database
handle and dies with the connection, so a driver crash is contained to one
tab. Build a plugin from the sources in this repo:

```sh
go build -o sqltui-plugin-postgres ./cmd/sqltui-plugin-postgres
# place the binary beside sqltui, then:
sqltui postgres          # the form dials the plugin instead of a linked driver
```

`sqltui <kind>` also accepts any discovered plugin kind that has no built-in
subcommand. A kind with neither a built-in nor a plugin reports exactly what
to put where. Plugins are looked up beside the executable by default;
`SQLTUI_PLUGIN_DIR` overrides that directory for discovery, `plugin list/install`
and `doctor`, and a directory selected by the environment only loads plugins
whose hashes are registered in `sqltui-plugins.sha256` (others fail with
`PLUGIN_UNTRUSTED`). The `-tags extra_engines` build still links every driver
in-process (compatibility path); the wire protocol (`internal/db/pluginwire`)
is typed so a result's `int64` / `float64` / `time.Time` / `NULL` cells survive
the round trip unchanged. Database catalog SQL, identifier quoting, row limits
and statement routing come from the shared `dbcore` kernel
(`internal/db/core`); an engine wrapper only keeps its UI word, title and
`FROM`-clause spelling.

A connection form opens first (prefilled from the config file): `enter`
connects, `tab`/arrows move between fields, `ctrl+s` saves, `esc` quits.
After connecting, the schema browser opens with the connected database
expanded and the others collapsed (lazy-loaded on `enter`); type to filter
tables. `enter` loads a table into a tab, and `:query` runs statements
against the live connection.

Database mode is organized as a stack of full-screen pages — connection
form, schema browser, table — and `esc` always goes back one page: from a
table it first pops applied frames, then returns to the schema browser;
from the browser it returns to the connection form; from the form it exits.
`q` in the browser jumps straight back to the open table instead.

![db mode](./images/dbschema.png)

In Redis mode a key browser (grouped by type) replaces the schema browser —
including in the `esc` chain above — and the query prompt executes raw
commands with inline argument hints and completion for 230+ commands.

## Keybindings

| Key | Action |
|---|---|
| `k`/`↑`, `j`/`↓` | move up / down |
| `h`/`←`, `l`/`→` | move column cursor (both column modes) |
| `g`/`home`, `G`/`end` | first / last row |
| `ctrl+u` / `ctrl+d` | half page up / down |
| `pgup`/`ctrl+b`, `pgdown`/`ctrl+f` | page up / down |
| `_` / `$` | first / last column |
| `enter` | open row detail sheet |
| `w` | toggle fit / wide column mode (auto-picked per table) |
| `y` / `Y` | copy current cell / current row |
| `i` | table info |
| `R` | random row |
| `1`-`9` | go to row |
| `/` , `s` | fuzzy / exact search |
| `:` | command palette |
| `t` | tab switcher |
| `H`/`shift+←`, `L`/`shift+→` | previous / next tab |
| `q` | pop frame / close tab / back |
| `esc` | back one level (never closes a tab or quits) |
| `Q` | quit |
| `F1` / `?` | help |

In the sheet view: `j`/`k` (or `shift+j`/`shift+k`) scroll, `c` copies the
row, `q`/`esc` return to the table.

## Commands

Open the palette with `:` and type. Short aliases take the rest of the line
as an argument (`:f age > 30` filters immediately).

| Command | Alias | Effect |
|---|---|---|
| `query` | `q` | full SQL editor with autocompletion |
| `select` | `s` | inline column selection |
| `filter` | `f` | inline WHERE clause |
| `order` | `o`, `sort` | inline ORDER BY |
| `search` / `fuzzysearch` | | exact / fuzzy search |
| `schema` | | browse open tabs and live tables |
| `info` | | table schema and stats |
| `export` / `import` | | file export / import wizards |
| `cast` | | change a column's type |
| `register` | | name the current frame for SQL |
| `histogram` / `scatterplot` | | terminal plots |
| `edit` | | edit the table in `$EDITOR` |
| `theme` | | theme selector with live preview |
| `toggleborders` / `togglerownumbers` | | view toggles |
| `reset` | | back to the base frame |
| `reloadconfig` | | reload the config file |

## SQL

In file mode every loaded table is queryable by its tab name and the current
frame is always available as `_`:

```sql
select department, count(*) as headcount, cast(avg(salary) as int) as avg_pay
from employees group by department order by avg_pay desc
```

Full query results open in a new tab; inline `select`/`filter`/`order`
results stack onto the current tab (pop with `q`).

## Configuration

`~/.config/sqltui/config.yaml` stores connection settings per engine plus UI
preferences. The interactive TUI connection form (`ctrl+s`) can save its
settings here, including a password in this local file (written with `0600`
permissions; startup logs a warning when a plaintext password is present):

```yaml
mysql:
  userName: root
  host: 127.0.0.1
  port: "3306"
  dbName: test_db
ui:
  theme: aurora
  showBorders: true
  showRowNumbers: true
```

For CLI and agent commands, credentials come only from the environment
(`SQLTUI_DSN_<ENGINE>`, or a `0600` file named by `SQLTUI_DSN_FILE`). `--dsn`
is deprecated and rejected when it carries a plaintext password unless
`--allow-plaintext-secret` is passed. `sqltui config init` writes a template
without password fields.

A `config.json` left over from an older version is migrated to `config.yaml`
automatically on first start (the JSON file is kept, but no longer used).

Logs go to `~/.config/sqltui/sqltui.log`.

## Tips

- The column cursor (`h`/`l`) works in both column modes: the header
  highlights it, the status bar `col:` tag tracks it, `y` copies the cell
  under it, and wide mode scrolls to keep it visible.
- Every filter, sort, query or search layers a frame onto the tab's stack;
  the breadcrumb in the status bar shows the chain. `q` pops one layer,
  `esc` steps back too, and `:reset` jumps straight to the base table.
- In SQL, `_` always means the current frame; `:register` gives a frame a
  real name so you can join it against other tables.
- `y`/`Y` and the sheet view's `c` copy via OSC52, so the clipboard works
  over SSH. Bracketed paste works in every input, and the mouse is never
  captured — plain terminal text selection keeps working.
- Type to filter in every picker: schema browser, theme selector, column
  pickers, tab switcher, redis keys.
- `1`-`9` opens the go-to-row prompt with that digit prefilled, and `R`
  jumps to a random row.
- The theme selector previews live as you move the highlight — `enter`
  keeps it, `esc` reverts to the previous theme.

## Headless CLI and agent automation

Every runtime capability is also available without a TTY — designed for
scripts and agents (see [`AGENTS.md`](./AGENTS.md) for the full usage contract
and [`docs/cli.md`](./docs/cli.md) for the command list):

```sh
sqltui engines --format json     # which engines can dial, and why not
sqltui probe --format json       # engines + credential env presence (no values)
sqltui doctor --format json      # env, plugins, config permissions, plaintext risks
sqltui schema --driver postgres  # catalog via SQLTUI_DSN_POSTGRES
sqltui query --driver sqlite --sqlite app.db --sql "select 1" --format json
sqltui query --driver mysql --sql-file q.sql --max-rows 100
sqltui session --driver postgres # NDJSON session, per-statement read-only checks
```

Credentials for CLI commands come only from `SQLTUI_DSN_<ENGINE>` or the
`0600` file named by `SQLTUI_DSN_FILE`. Query execution is read-only by
default with independent layers: a dialect-aware SQL validator
(`internal/readonly`, fail-closed tokenizer + deny lists), a database-side
read-only session (`SET SESSION TRANSACTION READ ONLY`, `PRAGMA query_only`,
`SET default_transaction_read_only`; `SQLTUI_SESSION_READONLY=off` opts out
and query/session responses then carry a `READONLY_SESSION_DISABLED` warning),
a cost guard (`EXPLAIN` row threshold,
`--allow-expensive`), opt-in PII redaction (`--redact pii`), and structured
error codes with stable exit codes (1 usage/config, 2 rejected, 3 execution,
4 timeout). Writes are opt-in per invocation: `--allow-write` admits DML and
`--allow-ddl` admits schema statements, which skips the database-side
read-only session and snapshot (`WRITE_POLICY_ACTIVE`) — file/RCE/lock and
privilege statements stay rejected under every policy. `sqltui explain`,
`lint`, `dialects` and `capabilities` round out the surface for offline
analysis.

## Development

```sh
task build       # versioned binary (cross-platform ldflags)
task test        # go test ./...
task lint        # golangci-lint (PRs gate only newly added issues)
task docs        # regenerate docs/errors.md + AGENTS.md/SKILL.md from internal/errcode
task sbom        # regenerate sbom.json (CI diffs it)
task golden      # regenerate testdata/golden CLI snapshots
task coldstart   # compare cold-start P95 against testdata/golden/coldstart.json
task coverage    # measure coverage against testdata/golden/coverage_baseline.json
```

CI compares snapshots with `go test ./cmd -run TestGolden` (BOM/CRLF and timing normalized), so no stale golden can slip in.

`SOURCE_DATE_EPOCH=<unix-seconds>` makes `task build` reproducible (same
timestamp, `-trimpath`, `-buildvcs=false`); `sqltui doctor` reports whether
session-level read-only is enforced and whether account permissions were
verified (`--live`).

Large-file behavior, paging previews and `truncated` semantics are documented
in [`docs/large_files.md`](./docs/large_files.md). The `scripts/*.ps1` files are
Windows-only manual helpers; Taskfile tasks and `tools/*` are the
cross-platform path.

Design notes live in [`DESIGN.md`](./DESIGN.md), architecture decisions in
[`docs/adr/`](./docs/adr), and the generated error-code reference in
[`docs/errors.md`](./docs/errors.md). The full architectural picture: file
readers/writers register by format; `data.Frame` is immutable; the embedded
SQLite engine powers file-mode SQL; database engines wrap the shared `dbcore`
kernel or run as `sqltui-plugin-<kind>` processes; the TUI is a tabbed frame
stack with an overlay stack, wired through factories in `internal/ui/popup`.






