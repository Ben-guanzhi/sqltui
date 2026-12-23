// Package core adapts dbcore kernel drivers to the sqltui db.Backend contract.
//
// Every SQL engine wrapper (mysqlbe, postgresbe, sqlitebe, oraclebe) dials
// through dbcore.Open and hands the kernel driver to this adapter, so catalog
// SQL, statement routing, identifier quoting, and row browsing live in the
// kernel exactly once. The wrapper keeps only what the kernel must not know:
// the UI engine word, the connection title, and the FROM-clause spelling.
package core

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/sqltext"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/db"
)

// QueryTimeout bounds every statement. Unbounded statements would hang the UI
// forever on a wedged server or network (same value every sqltui backend used
// before the kernel migration).
var QueryTimeout = 30 * time.Second

// SetQueryTimeout overrides the statement timeout for this process (CLI
// --query-timeout / SQLTUI_QUERY_TIMEOUT).
func SetQueryTimeout(d time.Duration) {
	if d > 0 {
		QueryTimeout = d
	}
}

// Options carries the per-engine presentation semantics injected by the thin
// engine wrappers.
type Options struct {
	// Kind is the sqltui engine word ("mysql", "postgres", "sqlite",
	// "oracle"); it feeds db.Backend.Kind and the sqltext dialect lookup.
	Kind string
	// Title is the connection label for the UI header.
	Title string
	// Target spells namespace.table as a FROM-clause target using the
	// engine's own quoting, exactly the way FetchTable names it.
	Target func(namespace, table string) string
	// CurrentNS reports the namespace new objects resolve to on this
	// connection; nil means the backend does not implement db.Namespaced.
	// A failure must come back as an error: the memo below only stores
	// successful answers, so a transient failure is retried instead of being
	// pinned as the empty namespace forever.
	CurrentNS func(ctx context.Context) (string, error)
	// HasLastInsertID reports whether ExecResult.LastInsertID is meaningful
	// (mysql, sqlite); false keeps the field hidden (postgres, oracle).
	HasLastInsertID bool
}

// Backend adapts one dbcore.SQLDriver to the sqltui db.Backend contract.
type Backend struct {
	drv    dbcore.SQLDriver
	dbType string // sqltext spelling of Options.Kind
	opt    Options

	// cancelReg tracks the statement in flight. Run and RunBound are
	// fire-and-forget from tea.Cmd closures (no ctx travels with the call),
	// so the registration lives here: a new statement overwrites it, and
	// CancelRunning stops the most recent one.
	cancelReg db.CancelRegistry

	// Namespace memo: CurrentNamespace answers update-loop calls (delete
	// confirmation, completion warm) that must not block on a cold 30s
	// round trip. WarmNamespace resolves once, off the update loop.
	nsMu    sync.Mutex
	nsDone  bool
	nsValue string
}

var (
	_ db.Backend         = (*Backend)(nil)
	_ db.BoundRunner     = (*Backend)(nil)
	_ db.ContextRunner   = (*Backend)(nil)
	_ db.Canceler        = (*Backend)(nil)
	_ db.NamespaceWarmer = (*Backend)(nil)
	_ db.BrowseBackend   = (*Backend)(nil)
	_ db.TableTargeter   = (*Backend)(nil)
	_ db.Quoter          = (*Backend)(nil)
	_ db.Escaper         = (*Backend)(nil)
)

// New wraps a kernel SQL driver. The driver is owned by the Backend: Close
// closes it.
var liveBackends atomic.Int64

func LiveBackends() int64 { return liveBackends.Load() }

func New(drv dbcore.SQLDriver, opt Options) *Backend {
	liveBackends.Add(1)
	return &Backend{drv: drv, dbType: sqltext.Normalize(opt.Kind), opt: opt}
}

// Driver exposes the kernel driver for engine wrappers that need a capability
// beyond the shared surface (e.g. sqlserverbe's cross-database catalog).
func (b *Backend) Driver() dbcore.SQLDriver { return b.drv }

// BeginTx starts an explicit kernel transaction when the driver supports it.
// Session mode uses this to hold a read-only snapshot across statements.
func (b *Backend) BeginTx(ctx context.Context) (*sql.Tx, error) {
	txd, ok := b.drv.(dbcore.SQLTxDriver)
	if !ok {
		return nil, fmt.Errorf("driver does not support transactions")
	}
	backendCloseMu.Lock()
	defer backendCloseMu.Unlock()
	if b.drv == nil {
		return nil, fmt.Errorf("connection is closed")
	}
	return txd.Begin(ctx, dbcore.TxMode{})
}

// ExecInTx executes one statement inside an explicit transaction.
func (b *Backend) ExecInTx(ctx context.Context, tx *sql.Tx, stmt string) (db.Result, error) {
	txd, ok := b.drv.(dbcore.SQLTxDriver)
	if !ok {
		return db.Result{}, fmt.Errorf("driver does not support transactions")
	}
	res, err := txd.ExecuteIn(tx, ctx, stmt)
	if err != nil {
		return db.Result{}, err
	}
	return b.result(res), nil
}

func (b *Backend) Kind() string  { return b.opt.Kind }
func (b *Backend) Title() string { return b.opt.Title }

// Run executes a statement through the kernel, which routes read statements
// (SELECT/WITH/PRAGMA/SHOW/EXPLAIN/VALUES/TABLE/DESC and mutations carrying a
// RETURNING clause) to the query path and everything else to exec. Query
// results come back as a native-typed frame; NULL stays distinct from the
// empty string.
func (b *Backend) Run(stmt string) (db.Result, error) {
	if strings.TrimSpace(stmt) == "" {
		return db.Result{}, fmt.Errorf("empty query")
	}
	return b.RunBound(stmt, nil)
}

// AdHocRowLimit caps one ad-hoc query's materialized rows. The kernel's
// rowsToResult now stops reading at dbcore.DriverMaxRows (the same number) and
// marks Truncated/TotalRows, so the memory is bounded by the reader, not
// trimmed after the fact — the old slice-here approach only hid the tail while
// the kernel had already allocated a row for every row in the table.
const AdHocRowLimit = 10000

// RunBound is Run with bound parameters: values ride as driver arguments
// (dbcore.ValueOf), never as concatenated text — the P0-4 rule.
func (b *Backend) RunBound(stmt string, args []any) (db.Result, error) {
	if strings.TrimSpace(stmt) == "" {
		return db.Result{}, fmt.Errorf("empty query")
	}
	return b.runBound(context.Background(), stmt, args)
}

// RunContext is Run with a caller-supplied context: the statement deadline
// is the earlier of ctx and QueryTimeout, and cancelling ctx cancels the
// statement. guard.ExecuteGuarded reaches this through db.ContextRunner.
func (b *Backend) RunContext(ctx context.Context, stmt string) (db.Result, error) {
	if strings.TrimSpace(stmt) == "" {
		return db.Result{}, fmt.Errorf("empty query")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return b.runBound(ctx, stmt, nil)
}

func (b *Backend) runBound(parent context.Context, stmt string, args []any) (db.Result, error) {
	vals := make([]dbcore.Value, len(args))
	for i, a := range args {
		vals[i] = dbcore.ValueOf(a)
	}
	ctx, cancel := context.WithTimeout(parent, QueryTimeout)
	// Register before the round trip and clear after: ctrl+c resolves this
	// handle when the user wants a long statement dead (the 30s deadline
	// stays as the ceiling).
	clear := b.cancelReg.Track(cancel)
	defer clear()
	res, err := b.drv.Execute(ctx, stmt, vals...)
	if err != nil {
		return db.Result{}, err
	}
	// The kernel already stopped reading at DriverMaxRows (== AdHocRowLimit)
	// and flagged it; honor the flag instead of re-slicing.
	if res.Truncated {
		out := b.result(res)
		out.Truncated = true
		return out, nil
	}
	return b.result(res), nil
}

// CancelRunning stops the statement currently executing on this backend
// (the most recent RunBound). False means nothing was in flight.
func (b *Backend) CancelRunning() bool {
	return b.cancelReg.CancelRunning()
}

// RunQuery executes run with a fresh 30s timeout ctx whose cancel joins the
// same registry CancelRunning reads. sqlserverbe's own catalog path builds
// its ctx (it addresses cross-database targets RunBound can't spell), so it
// needs the registration without the statement routing.
func (b *Backend) RunQuery(ctx context.Context, run func(context.Context) (*dbcore.QueryResult, error)) (*dbcore.QueryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeout)
	clear := b.cancelReg.Track(cancel)
	defer clear()
	return run(ctx)
}

// RunMulti executes one statement and returns EVERY result set it answers
// with (SQL Server batches, stored procedures, MySQL CALL). The multi-capable
// driver path is opt-in via the kernel's MultiResultReader; engines whose
// statements carry only one set fall back to the single Execute, which is the
// truth for them. A mid-walk error keeps the sets already read (the kernel's
// contract) and surfaces it on the last one.
func (b *Backend) RunMulti(ctx context.Context, query string) ([]*dbcore.QueryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeout)
	clear := b.cancelReg.Track(cancel)
	defer clear()
	if m, ok := dbcore.AsMultiResult(b.drv); ok {
		sets, err := m.ExecuteMulti(ctx, query)
		if len(sets) > 0 || err != nil {
			return sets, err
		}
	}
	res, err := b.drv.Execute(ctx, query)
	if err != nil {
		return nil, err
	}
	return []*dbcore.QueryResult{res}, nil
}

// result maps a kernel QueryResult onto the sqltui Result shape: a column
// list means rows came back, anything else is an exec outcome.
func (b *Backend) result(res *dbcore.QueryResult) db.Result {
	if len(res.Columns) > 0 {
		return db.Result{Frame: FrameFromResult(res)}
	}
	exec := &db.ExecResult{RowsAffected: res.AffectedRows, HasLastInsert: b.opt.HasLastInsertID}
	if b.opt.HasLastInsertID {
		exec.LastInsertID = res.LastInsertID
	}
	return db.Result{Exec: exec}
}

// Namespaces lists the server's databases (mysql) or schemas (postgres,
// oracle); engines without namespaces see a single empty one.
func (b *Backend) Namespaces() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), QueryTimeout)
	defer cancel()
	schemas, err := b.drv.ListSchemas(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(schemas))
	for _, s := range schemas {
		out = append(out, s.Name)
	}
	return out, nil
}

// CurrentNamespace reports the namespace new objects resolve to.
func (b *Backend) CurrentNamespace() string {
	if b.opt.CurrentNS == nil {
		return ""
	}
	b.nsMu.Lock()
	v, done := b.nsValue, b.nsDone
	b.nsMu.Unlock()
	if done {
		return v
	}
	// Cold: resolve synchronously and memo. Only a successful answer is
	// memoized — an error must leave the memo cold so the next lookup retries,
	// otherwise one flaky round trip pins the namespace to "" and the delete
	// confirmation and completion paths address the wrong database.
	ctx, cancel := context.WithTimeout(context.Background(), QueryTimeout)
	defer cancel()
	v, err := b.opt.CurrentNS(ctx)
	if err != nil {
		return ""
	}
	b.nsMu.Lock()
	b.nsValue, b.nsDone = v, true
	b.nsMu.Unlock()
	return v
}

// WarmNamespace resolves the connected namespace once. The app fires it when
// the connection lands (a tea.Cmd goroutine), so the update loop's namespace
// lookups answer from the memo instead of freezing on a cold query. A failed
// resolution leaves the memo cold for the same reason CurrentNamespace does.
func (b *Backend) WarmNamespace() {
	if b.opt.CurrentNS == nil {
		return
	}
	b.nsMu.Lock()
	if b.nsDone {
		b.nsMu.Unlock()
		return
	}
	b.nsMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), QueryTimeout)
	defer cancel()
	v, err := b.opt.CurrentNS(ctx)
	if err != nil {
		return
	}
	b.nsMu.Lock()
	b.nsValue, b.nsDone = v, true
	b.nsMu.Unlock()
}

// Tables lists the base tables of one namespace (views stay out of the tree,
// matching the engine catalogs sqltui listed before the kernel migration).
func (b *Backend) Tables(namespace string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), QueryTimeout)
	defer cancel()
	tables, err := b.drv.ListTables(ctx, namespace)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(tables))
	for _, t := range tables {
		if t.Type != "table" {
			continue
		}
		out = append(out, t.Name)
	}
	return out, nil
}

// TableTarget spells namespace.table the way FetchTable does.
func (b *Backend) TableTarget(namespace, table string) string {
	return b.opt.Target(namespace, table)
}

// FetchTable loads up to limit rows of namespace.table. The limit spelling
// (LIMIT / TOP / ROWNUM) comes from the kernel dialect; identifiers are
// quoted, never concatenated raw.
func (b *Backend) FetchTable(namespace, table string, limit int) (*data.Frame, error) {
	if limit <= 0 {
		limit = 1
	} else if limit > 10000 {
		limit = 10000
	}
	// Resolve the single PK for ORDER BY: page 1 must be ordered the same
	// way as pages 2+ (BrowsePage sorts by the same key) so rows appended
	// across pages don't duplicate or skip.
	ctx, cancel := context.WithTimeout(context.Background(), QueryTimeout)
	defer cancel()
	cols, err := b.drv.ListColumns(ctx, namespace, table)
	if err != nil {
		return nil, err
	}
	selectSQL := "SELECT * FROM " + b.opt.Target(namespace, table)
	// Order by every PK column (composite keys included): BrowsePage's
	// composite sort uses the same column list, so the pages line up.
	var pkNames []string
	for _, c := range cols {
		if c.IsPrimaryKey {
			pkNames = append(pkNames, QuoteIdent(b.dbType, c.Name))
		}
	}
	if len(pkNames) > 0 {
		selectSQL += " ORDER BY " + strings.Join(pkNames, ", ")
	}
	query := sqltext.RowLimit(b.dbType, selectSQL, limit)
	res, err := b.drv.Execute(ctx, query)
	if err != nil {
		return nil, err
	}
	return FrameFromResult(res), nil
}

// browsePageDefault is the window size when the caller passes no Limit.
const browsePageDefault = 200

// BrowsePage loads one window of a table's rows past the first page: keyset
// continuation when the table has a single sort key (default: its single
// primary key), OFFSET otherwise. The cursor values are typed against the
// sort column so a text cursor on an integer column cannot fail an engine's
// operator type check.
func (b *Backend) BrowsePage(ctx context.Context, namespace, table string, req *db.BrowsePageRequest) (*db.BrowsePageResult, error) {
	if req == nil {
		return nil, fmt.Errorf("browse: request required")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = browsePageDefault
	}

	cols, err := b.drv.ListColumns(ctx, namespace, table)
	if err != nil {
		return nil, err
	}
	// The keyset anchor: a single primary key is the natural continuation. A
	// composite key must NOT install a single-column keyset — a cursor on
	// pk0 alone silently skips every row sharing that pk0 value with a
	// different pk1. Composite keys degrade to OFFSET paging over a full
	// PK-ordered sort (stable pages, no skips).
	var sortKey *dbcore.SortKey
	pkCount := 0
	var pkNames []string
	for _, c := range cols {
		if !c.IsPrimaryKey {
			continue
		}
		pkCount++
		pkNames = append(pkNames, c.Name)
		if pkCount == 1 {
			sortKey = &dbcore.SortKey{Column: c.Name}
		}
	}

	rreq := &dbcore.TableRowsRequest{Page: req.Page, PageSize: limit}
	if pkCount > 1 {
		sort := make([]dbcore.SortKey, len(pkNames))
		for i, name := range pkNames {
			sort[i] = dbcore.SortKey{Column: name}
		}
		rreq.Sort = sort
	} else if sortKey != nil {
		rreq.Sort = []dbcore.SortKey{*sortKey}
		if req.After != nil {
			colType := ""
			for _, c := range cols {
				if c.Name == sortKey.Column {
					colType = c.Type
					break
				}
			}
			rreq.After = cursorValues(colType, req.After)
		}
	}

	res, err := b.drv.BrowseRows(ctx, namespace, table, rreq)
	if err != nil {
		return nil, err
	}
	qr := &dbcore.QueryResult{Columns: res.Columns, Rows: res.Rows}
	sortCol := ""
	// A composite key reports no sort column: the UI's cursor then takes the
	// OFFSET branch (page++) instead of trying to continue a keyset the
	// adapter did not install.
	if pkCount == 1 && sortKey != nil {
		sortCol = sortKey.Column
	}
	return &db.BrowsePageResult{Frame: FrameFromResult(qr), Total: res.Total, TotalFound: res.TotalFound, SortColumn: sortCol}, nil
}

// cursorValues types each string cursor against the sort column's declared
// type so it binds correctly in every engine.
func cursorValues(colType string, vals []string) []dbcore.Value {
	out := make([]dbcore.Value, len(vals))
	for i, v := range vals {
		switch classifyCursorType(colType) {
		case cursorInt:
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				out[i] = dbcore.Value{Kind: dbcore.ValInt, I: n}
				continue
			}
		case cursorFloat:
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				out[i] = dbcore.Value{Kind: dbcore.ValFloat, F: f}
				continue
			}
		case cursorText:
			// Text binds as text even when the value looks numeric: the
			// declared type, not the digits, decides the comparison.
			out[i] = dbcore.Value{Kind: dbcore.ValText, S: v}
			continue
		}
		out[i] = dbcore.Value{Kind: dbcore.ValText, S: v}
	}
	return out
}

type cursorClass int

const (
	cursorInt   cursorClass = iota
	cursorFloat cursorClass = iota
	cursorText  cursorClass = iota
)

// classifyCursorType folds the engines' spellings onto three classes: numeric
// cursors bind as numbers, everything else (text, blob, an unparseable type)
// rides as text. The declared type decides, not the value: a VARCHAR primary
// key holding "123" must bind as text, or PostgreSQL rejects
// "character varying > integer".
//
// Uses exact name matching after stripping the length/precision specifier
// (`INT(11)` → `INT`): the old `strings.Contains` check classified `INTERVAL`
// as int because it contains `INT`, and `DATE`/`TIMESTAMP` fell through to
// text. Exact matching avoids both.
func classifyCursorType(colType string) cursorClass {
	// Strip the length/precision specifier: `VARCHAR(255)` → `VARCHAR`,
	// `DECIMAL(10,2)` → `DECIMAL`.
	base := colType
	if i := strings.IndexByte(base, '('); i >= 0 {
		base = base[:i]
	}
	base = strings.ToUpper(strings.TrimSpace(base))
	// Strip modifier words like `UNSIGNED` / `ZEROFILL`.
	for {
		sp := strings.LastIndexByte(base, ' ')
		if sp < 0 {
			break
		}
		if base[sp+1:] == "UNSIGNED" || base[sp+1:] == "ZEROFILL" {
			base = base[:sp]
			continue
		}
		break
	}
	switch base {
	case "INT", "INT2", "INT4", "INT8", "BIGINT", "SMALLINT", "TINYINT", "MEDIUMINT",
		"SERIAL", "BIGSERIAL", "INTEGER":
		return cursorInt
	case "REAL", "FLOAT", "FLOAT4", "FLOAT8", "DOUBLE", "NUMERIC", "DECIMAL",
		"MONEY", "BINARY_DOUBLE", "BINARY_FLOAT":
		return cursorFloat
	}
	// Oracle's NUMBER is its dominant numeric type, and PostgreSQL spells
	// float8 as the two-word "double precision" — both must bind as numbers,
	// or a keyset continuation fails with "operator does not exist:
	// double precision > text" / relies on lossy implicit conversion.
	if base == "NUMBER" || base == "DOUBLE PRECISION" {
		return cursorFloat
	}
	return cursorText
}

// PrimaryKeys lists the primary-key column names of namespace.table in
// key-ordinal order; empty when the table has no primary key.
func (b *Backend) PrimaryKeys(namespace, table string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), QueryTimeout)
	defer cancel()
	cols, err := b.drv.ListColumns(ctx, namespace, table)
	if err != nil {
		return nil, err
	}
	var pk []dbcore.ColumnInfo
	for _, c := range cols {
		if c.IsPrimaryKey {
			pk = append(pk, c)
		}
	}
	sort.Slice(pk, func(i, j int) bool { return pk[i].OrdinalPosition < pk[j].OrdinalPosition })
	out := make([]string, 0, len(pk))
	for _, c := range pk {
		out = append(out, c.Name)
	}
	return out, nil
}

// ColumnsMeta returns column metadata for namespace.table in ordinal order.
func (b *Backend) ColumnsMeta(namespace, table string) ([]db.ColumnMeta, error) {
	ctx, cancel := context.WithTimeout(context.Background(), QueryTimeout)
	defer cancel()
	cols, err := b.drv.ListColumns(ctx, namespace, table)
	if err != nil {
		return nil, err
	}
	out := make([]db.ColumnMeta, 0, len(cols))
	for _, c := range cols {
		m := db.ColumnMeta{
			Name:       c.Name,
			DataType:   c.Type,
			IsNullable: "NO",
			Comment:    c.Comment,
		}
		if c.Nullable {
			m.IsNullable = "YES"
		}
		if c.Default != nil {
			m.Default = *c.Default
		}
		out = append(out, m)
	}
	return out, nil
}

// ColumnIndexTypes maps each indexed column to its highest-priority label
// ("PK" > "UNIQUE" > "INDEX"). PK membership comes from the column catalog,
// not the index list: a SQLite INTEGER PRIMARY KEY (rowid alias) is in no
// index at all, and the column metadata is authoritative for every engine.
func (b *Backend) ColumnIndexTypes(namespace, table string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), QueryTimeout)
	defer cancel()
	result := make(map[string]string)
	set := func(col, label string) {
		if existing, ok := result[col]; !ok || db.IndexPriority(existing) < db.IndexPriority(label) {
			result[col] = label
		}
	}
	if cols, err := b.drv.ListColumns(ctx, namespace, table); err == nil {
		for _, c := range cols {
			if c.IsPrimaryKey {
				set(c.Name, "PK")
			}
		}
	}
	indexes, err := b.drv.ListIndexes(ctx, namespace, table)
	if err != nil {
		if len(result) > 0 {
			// The column catalog already answered the PK part; degrade to it.
			return result, nil
		}
		return nil, err
	}
	for _, idx := range indexes {
		label := "INDEX"
		switch {
		case idx.Primary || idx.Kind == dbcore.IndexKindPrimary:
			continue // covered by the column catalog above
		case idx.Unique || idx.Kind == dbcore.IndexKindUnique:
			label = "UNIQUE"
		}
		for _, col := range idx.Columns {
			set(col, label)
		}
	}
	return result, nil
}

// QuoteIdent quotes an identifier with the engine's own quoting style.
func (b *Backend) QuoteIdent(name string) string {
	return QuoteIdent(b.dbType, name)
}

// EscapeLiteral wraps a string value as a SQL literal, applying the engine's
// escaping rules (e.g. MySQL doubles backslashes).
func (b *Backend) EscapeLiteral(s string) string {
	return sqltext.QuotedLiteral(b.dbType, s)
}

var backendCloseMu sync.Mutex

func (b *Backend) Close() error {
	backendCloseMu.Lock()
	defer backendCloseMu.Unlock()
	if b.drv == nil {
		return nil
	}
	drv := b.drv
	b.drv = nil
	liveBackends.Add(-1)
	return drv.Close()
}

// QuoteIdent quotes name for dbType through the kernel dialect; a name the
// dialect rejects (empty, control characters) is returned verbatim — such a
// name cannot have come from an engine catalog, and the callers only render
// catalog-sourced identifiers.
func QuoteIdent(dbType, name string) string {
	q, err := sqltext.QuoteIdent(dbType, name)
	if err != nil {
		return name
	}
	return q
}

// ParsePort parses a connection-form port field; 0 lets ConnSpec.Addr apply
// the engine default. Blank and malformed values both fall back.
func ParsePort(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 || n > 65535 {
		return 0
	}
	return n
}

// CurrentNSQuery builds a CurrentNS option that resolves the namespace with a
// single-row single-column query (e.g. "SELECT current_schema()"). A failed
// query is an error (the memo stays cold and retries); an empty answer with no
// error is a legitimate "no default namespace" and is memoized.
func CurrentNSQuery(drv dbcore.SQLDriver, query string) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		res, err := drv.Execute(ctx, query)
		if err != nil {
			return "", err
		}
		if len(res.Rows) == 0 || len(res.Rows[0]) == 0 {
			return "", nil
		}
		s, _ := dbcore.TryGetString(res.Rows[0][0])
		return s, nil
	}
}

// FrameFromResult converts a kernel query result into a native-typed frame
// (nil / string / int64 / float64 / bool / time.Time / []byte), the shape the
// oracle and sqlserver backends always produced; data.Frame infers column
// types from it.
func FrameFromResult(res *dbcore.QueryResult) *data.Frame {
	names := make([]string, len(res.Columns))
	for i, c := range res.Columns {
		names[i] = c.Name
	}
	f := data.New(names...)
	// 携带截断标记：exporter 只拿到 frame，没有它就无法在导出时说明「只导出了
	// 已载入的部分」。
	f.Truncated = res.Truncated
	for _, row := range res.Rows {
		cells := make([]any, len(row))
		for i, v := range row {
			cells[i] = NativeValue(v)
		}
		f.AppendRow(cells)
	}
	return f
}

// NativeValue converts a kernel Value into its native Go scalar.
func NativeValue(v dbcore.Value) any {
	switch v.Kind {
	case dbcore.ValNull:
		return nil
	case dbcore.ValInt:
		return v.I
	case dbcore.ValFloat:
		return v.F
	case dbcore.ValText:
		return v.S
	case dbcore.ValBlob:
		return v.B
	case dbcore.ValBool:
		return v.Bool
	case dbcore.ValTime:
		return v.T
	default:
		return v.String()
	}
}
