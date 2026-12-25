// Package popup contains the modal overlays (palette, query editor,
// exporter, ...) that plug into the app through the ui.Factories registry.
//
// This file holds the shared SQL-execution plumbing used by the query editor
// (queryeditor.go) and the inline select/filter/order prompts (prompts.go):
// routing between the live database backend and the embedded engine, the
// inline-prompt statement builders, and a small line-input + suggestion-list
// widget pair. Everything is unexported and prefixed "qx".
package popup

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/db"
	dbcore "github.com/LinPr/sqltui/internal/db/core"
	"github.com/LinPr/sqltui/internal/guard"
	"github.com/LinPr/sqltui/internal/query"
	"github.com/LinPr/sqltui/internal/readonly"
	"github.com/LinPr/sqltui/internal/theme"
	"github.com/LinPr/sqltui/internal/ui"
)

// qxExecInfo describes the outcome of a statement that returned no rows.
type qxExecInfo struct {
	rowsAffected int64
}

// qxRun executes sqlText through whichever facility the app has: a live
// database backend takes precedence (database mode), otherwise the embedded
// engine (file mode). Exactly one of frame/info is non-nil on success.
// truncated reports that a row-set hit the ad-hoc row cap (backend only).
//
// S-01：这里也是 TUI 唯一的语句执行收口——记录 query 任务（成功/取消/失败 +
// 耗时），命令面板驱动的所有路径因此自动被覆盖。取消的判定沿用既有的
// ctx.Err() 口径：语句没有自己的取消类型，context 取消即用户取消。
func qxRun(ctx ui.AppContext, sqlText string, policy readonly.Policy) (*data.Frame, *qxExecInfo, bool, error, time.Duration) {
	started := time.Now()
	res, err := qxRunOnce(ctx, sqlText, policy)
	outcome := "ok"
	switch {
	case err != nil && errors.Is(err, context.Canceled):
		outcome = "cancelled"
	case err != nil:
		outcome = "error"
	}
	elapsed := time.Since(started)
	recordMetric("query", outcome, started, map[string]string{
		"statement_type": stmtKeyword(sqlText),
		"rows":           strconv.Itoa(frameRows(res.frame)),
		"truncated":      strconv.FormatBool(err == nil && res.truncated),
	})
	return res.frame, res.info, res.truncated, err, elapsed
}

// qxRunOutcome 是 qxRunOnce 的返回：原三元组加上截断标记，供记录使用。
type qxRunOutcome struct {
	frame     *data.Frame
	info      *qxExecInfo
	truncated bool
}

func frameRows(f *data.Frame) int {
	if f == nil || len(f.Columns) == 0 {
		return 0
	}
	// Frame 是列存：行数 = 任一列的长度（列等长）。
	return f.Columns[0].Len()
}

// qxRunOnce runs sqlText under policy: live backends validate and execute
// through guard.ExecuteGuardedPolicy (read-only default; the risk-confirmed
// TUI path elevates to write/DDL). The embedded file-mode engine has no
// persistent storage behind it — writes would only touch the in-memory copy —
// so an elevated policy there is an honest error, not a silent success.
func qxRunOnce(ctx ui.AppContext, sqlText string, policy readonly.Policy) (qxRunOutcome, error) {
	if be := ctx.Backend(); be != nil {
		res, err := guard.ExecuteGuardedPolicy(context.Background(), be, be.Kind(), sqlText, policy)
		if err != nil {
			return qxRunOutcome{}, err
		}
		// 记历史：只记**成功的**执行（失败的重试会刷屏）。连接用页签标题。
		ui.AppendHistory(sqlText, ctx.BaseCrumb())
		if res.Frame != nil {
			if mode := guard.PolicyMode(); mode == "pii" {
				return qxRunOutcome{frame: guard.RedactFrame(res.Frame, mode), truncated: res.Truncated}, nil
			}
			return qxRunOutcome{frame: res.Frame, truncated: res.Truncated}, nil
		}
		if res.Exec != nil {
			return qxRunOutcome{info: &qxExecInfo{rowsAffected: res.Exec.RowsAffected}}, nil
		}
		return qxRunOutcome{info: &qxExecInfo{}}, nil
	}
	if eng := ctx.Engine(); eng != nil {
		if policy != readonly.PolicyReadOnly {
			return qxRunOutcome{}, fmt.Errorf("文件模式为只读视图：写语句需要数据库连接")
		}
		if err := guard.ValidateReadOnly("sqlite", sqlText); err != nil {
			return qxRunOutcome{}, err
		}
		f, err := eng.Query(sqlText)
		if err != nil {
			return qxRunOutcome{}, err
		}
		return qxRunOutcome{frame: f}, nil
	}
	return qxRunOutcome{}, fmt.Errorf("no database connection and no embedded SQL engine available")
}

// qxRunCmd wraps qxRun in a tea.Cmd, mapping the outcome to app messages:
// row sets go through onFrame, exec outcomes become a toast and errors
// become the error popup. A truncated row-set still shows the (capped)
// frame but marks it so the app can toast that rows were dropped — the
// result never reads as complete.
//
// 波 97（DataGrip 惯例）：耗时跟结果走——row-set 的页签标题带 `· Nms` 后缀，
// DML 的 toast 带耗时。S-01 记录的是同一时钟，两处一致。
func qxRunCmd(ctx ui.AppContext, sqlText string, policy readonly.Policy, onFrame func(*data.Frame) tea.Msg) tea.Cmd {
	// A backend that answers one statement with several grids opens one tab per
	// set; single-set engines keep the ordinary path below.
	if mr, ok := ctx.Backend().(db.MultiRunner); ok {
		return qxRunMultiCmd(ctx, mr, sqlText, policy, onFrame)
	}
	return func() tea.Msg {
		frame, info, truncated, err, elapsed := qxRun(ctx, sqlText, policy)
		switch {
		case err != nil:
			return ui.ErrorMsg{Err: err}
		case frame != nil:
			msg := onFrame(frame)
			// The frame-producing callbacks build an ApplyFrameMsg; stamp the
			// truncation onto it rather than returning a second message (a
			// tea.Cmd returns exactly one tea.Msg).
			if truncated {
				if af, ok := msg.(ui.ApplyFrameMsg); ok {
					af.Truncated = true
					msg = af
				}
			}
			// 页签标题追加耗时后缀（仅 ApplyFrameMsg 且调用方未自带标题时——
			// 统一入口都有 TabTitle，这里直接拼接）。
			if af, ok := msg.(ui.ApplyFrameMsg); ok {
				af.TabTitle = fmt.Sprintf("%s · %s", af.TabTitle, elapsed.Round(time.Millisecond))
				msg = af
			}
			return msg
		case info != nil:
			return ui.ToastMsg{Text: fmt.Sprintf("%d rows affected · %s", info.rowsAffected, elapsed.Round(time.Millisecond))}
		default:
			return ui.ToastMsg{Text: fmt.Sprintf("ok · %s", elapsed.Round(time.Millisecond))}
		}
	}
}

// qxQuoteIdent wraps an identifier in double quotes, doubling embedded
// quote characters.
func qxQuoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// qxTableSource is the optional AppContext extension reporting the live
// table the active pane was fetched from (empty table when the pane came
// from a query or a file rather than a table open).
type qxTableSource interface {
	TableSource() (namespace, table string)
}

// qxTarget returns the quoted table name the inline prompts run against. In
// file mode the app keeps the frame under view registered as "_", so the
// prompts always target that alias. In live database mode the pane records
// the real namespace/table it was opened from (Pane source metadata), which
// is spelled into SQL by the backend's own TableTarget — the same spelling
// FetchTable used, including the namespace qualifier. When no source is
// recorded (tabs opened from full query results) we fall back to the
// current tab title, which by convention is the name of the table the tab
// was loaded from. That fallback is a heuristic and the resulting SQL will
// simply fail with a clear engine error. Quoting is dialect-aware: mysql
// rejects double-quoted identifiers by default (they are string literals
// without ANSI_QUOTES), so the fallback gets backticks.
func qxTarget(ctx ui.AppContext) string {
	be := ctx.Backend()
	if be == nil && ctx.Engine() != nil {
		return qxQuoteIdent("_")
	}
	if ts, ok := ctx.(qxTableSource); ok {
		if ns, table := ts.TableSource(); table != "" {
			if tt, ok := be.(db.TableTargeter); ok {
				return tt.TableTarget(ns, table)
			}
			return qxQuoteIdent(table)
		}
	}
	if q, ok := be.(db.Quoter); ok {
		return q.QuoteIdent(ctx.BaseCrumb())
	}
	if be != nil && be.Kind() == "mysql" {
		return "`" + strings.ReplaceAll(ctx.BaseCrumb(), "`", "``") + "`"
	}
	return qxQuoteIdent(ctx.BaseCrumb())
}

// qxSelectSQL expands the inline select prompt: SELECT <arg> FROM <target>.
func qxSelectSQL(ctx ui.AppContext, arg string) string {
	return "SELECT " + arg + " FROM " + qxTarget(ctx)
}

// qxFilterSQL expands the inline filter prompt: SELECT * FROM <target> WHERE <arg>.
func qxFilterSQL(ctx ui.AppContext, arg string) string {
	return "SELECT * FROM " + qxTarget(ctx) + " WHERE " + arg
}

// qxOrderSQL expands the inline order prompt: SELECT * FROM <target> ORDER BY <arg>.
// When arg ends with a space-separated "ASC" or "DESC" token (case-insensitive)
// the direction is kept as-is; otherwise " ASC" is appended for backward compat.
func qxOrderSQL(ctx ui.AppContext, arg string) string {
	direction := ""
	if idx := strings.LastIndex(arg, " "); idx >= 0 {
		last := strings.ToUpper(strings.TrimSpace(arg[idx+1:]))
		if last == "ASC" || last == "DESC" {
			direction = "" // already present in arg
		} else {
			direction = " ASC"
		}
	} else {
		direction = " ASC"
	}
	return "SELECT * FROM " + qxTarget(ctx) + " ORDER BY " + arg + direction
}

// --- completion schema access --------------------------------------------------

// qxSchemaProvider is the optional AppContext extension that supplies a
// full completion schema (tables with columns + current frame columns)
// without blocking on the live connection.
type qxSchemaProvider interface {
	CompletionSchema() query.Schema
}

// qxSchemaWarmer is the optional AppContext extension that fills the
// live-connection completion cache. It blocks on catalog queries, so it
// must only be called from inside a tea.Cmd goroutine.
type qxSchemaWarmer interface {
	WarmCompletionSchema(tables ...string)
}

// qxSchemaOf snapshots the completion schema for ctx. Contexts without
// CompletionSchema (test stubs) fall back to the legacy pair of accessors:
// current columns plus bare table names (no per-table columns). The
// fallback's TableNames may issue live catalog queries, so treat this like
// the warmer: fine inside a tea.Cmd, not on the update loop.
func qxSchemaOf(ctx ui.AppContext) query.Schema {
	if sp, ok := ctx.(qxSchemaProvider); ok {
		sc := sp.CompletionSchema()
		if be := ctx.Backend(); be != nil {
			sc.Engine = be.Kind()
		}
		return sc
	}
	sc := query.Schema{Current: ctx.ColumnNames()}
	if be := ctx.Backend(); be != nil {
		sc.Engine = be.Kind()
	}
	if ts := ctx.TableNames(); len(ts) > 0 {
		sc.Tables = make(map[string][]string, len(ts))
		for _, t := range ts {
			sc.Tables[t] = nil
		}
	}
	return sc
}

// qxWarm runs the schema warm-up when ctx supports it (blocking; tea.Cmd
// goroutines only).
func qxWarm(ctx ui.AppContext, tables ...string) {
	if w, ok := ctx.(qxSchemaWarmer); ok {
		w.WarmCompletionSchema(tables...)
	}
}

// qxRunMultiCmd runs a statement through the multi-capable backend and emits
// one ApplyFrameMsg per result set in emission order (结果集 1/N ...).
func qxRunMultiCmd(ctx ui.AppContext, mr db.MultiRunner, sqlText string, policy readonly.Policy, onFrame func(*data.Frame) tea.Msg) tea.Cmd {
	return func() tea.Msg {
		started := time.Now()
		dialect := "postgres"
		if b := ctx.Backend(); b != nil {
			dialect = b.Kind()
		}
		if err := guard.ValidatePolicy(dialect, sqlText, policy); err != nil {
			return ui.ErrorMsg{Err: err}
		}
		sets, err := mr.RunMulti(context.Background(), sqlText)
		if err != nil {
			return ui.ErrorMsg{Err: err}
		}
		if len(sets) == 0 {
			return ui.ToastMsg{Text: "ok · " + time.Since(started).Round(time.Millisecond).String()}
		}
		ui.AppendHistory(sqlText, ctx.BaseCrumb())
		cmds := make([]tea.Cmd, 0, len(sets))
		for i, res := range sets {
			f := dbcore.FrameFromResult(res) // core.FrameFromResult — reuse the kernel→Frame conversion
			if f == nil || len(f.Columns) == 0 {
				continue // exec-only set: no grid
			}
			title := qxShortTitle(sqlText)
			if len(sets) > 1 {
				title = fmt.Sprintf("%s · 结果集 %d/%d", title, i+1, len(sets))
			}
			msg := onFrame(f)
			if af, ok := msg.(ui.ApplyFrameMsg); ok {
				af.NewTab = true
				af.TabTitle = title
				msg = af
			}
			cmds = append(cmds, func() tea.Msg { return msg })
		}
		if len(cmds) == 0 {
			return ui.ToastMsg{Text: "ok · " + time.Since(started).Round(time.Millisecond).String()}
		}
		return tea.Sequence(cmds...)()
	}
}

// qxShortTitle condenses a statement into a tab title: whitespace collapsed,
// truncated to 20 characters.
func qxShortTitle(sqlText string) string {
	fields := strings.Fields(sqlText)
	s := strings.Join(fields, " ")
	r := []rune(s)
	if len(r) > 20 {
		return string(r[:20])
	}
	if s == "" {
		return "query"
	}
	return s
}

// --- line input --------------------------------------------------------------
//
// The single-line editing state machine lives in ui.LineInput; the helpers
// below are the SQL-completion-specific additions on top of it.

// qxApplySuggestion replaces the identifier token ending at the cursor with
// s and places the cursor after it.
func qxApplySuggestion(in *ui.LineInput, s string) {
	text := in.String()
	b := in.ByteCursor()
	start := b
	for start > 0 && qxIdentByte(text[start-1]) {
		start--
	}
	head := text[:start] + s
	in.Set(head + text[b:])
	in.SetCursor(len([]rune(head)))
}

// qxIdentByte mirrors the completer's notion of an identifier byte.
func qxIdentByte(b byte) bool {
	return b == '_' ||
		('a' <= b && b <= 'z') ||
		('A' <= b && b <= 'Z') ||
		('0' <= b && b <= '9')
}

// --- suggestion list ---------------------------------------------------------

// qxMaxSuggestions caps how many completion candidates are visible at once;
// longer lists scroll as the highlight moves.
const qxMaxSuggestions = 8

// qxSuggest is the completion dropdown state. An empty items slice means the
// list is closed.
type qxSuggest struct {
	items []query.Suggestion
	sel   int
}

func (s *qxSuggest) open() bool { return len(s.items) > 0 }

func (s *qxSuggest) selected() query.Suggestion {
	if !s.open() {
		return query.Suggestion{}
	}
	return s.items[s.sel]
}

// recompute refreshes the candidate list for the token at cursor.
func (s *qxSuggest) recompute(input string, cursor int, sc query.Schema) {
	s.items = query.Suggest(input, cursor, sc)
	s.sel = 0
}

// cycle moves the highlight by d, wrapping.
func (s *qxSuggest) cycle(d int) {
	if n := len(s.items); n > 0 {
		s.sel = ((s.sel+d)%n + n) % n
	}
}

func (s *qxSuggest) clear() {
	s.items = nil
	s.sel = 0
}

// qxKindMarker abbreviates a suggestion kind for the dropdown gutter.
func qxKindMarker(kind string) string {
	switch kind {
	case query.KindColumn:
		return "col"
	case query.KindTable:
		return "tbl"
	case query.KindFunction:
		return "fn"
	case query.KindKeyword:
		return "kw"
	}
	return kind
}

// view renders one line per visible candidate: the replacement text plus a
// dimmed kind marker and detail (e.g. the owning table). At most
// qxMaxSuggestions lines show at once; the window follows the highlight and
// a dimmed position line appears when the list scrolls.
func (s *qxSuggest) view(th *theme.Theme) []string {
	n := len(s.items)
	if n == 0 {
		return nil
	}
	off := 0
	if s.sel >= qxMaxSuggestions {
		off = s.sel - qxMaxSuggestions + 1
	}
	end := off + qxMaxSuggestions
	if end > n {
		end = n
	}
	lines := make([]string, 0, end-off+1)
	for i := off; i < end; i++ {
		it := s.items[i]
		marker := qxKindMarker(it.Kind)
		if it.Detail != "" {
			marker += " " + it.Detail
		}
		if i == s.sel {
			lines = append(lines, th.ListSelected.Render(" "+it.Text+"  "+marker))
		} else {
			lines = append(lines, th.ListItem.Render(" "+it.Text+"  ")+th.Placeholder.Render(marker))
		}
	}
	if n > qxMaxSuggestions {
		lines = append(lines, th.Placeholder.Render(fmt.Sprintf(" %d/%d", s.sel+1, n)))
	}
	return lines
}

// qxBoxWidth picks a sensible centered-box width for the given window width.
func qxBoxWidth(width int) int {
	w := width - 4
	if w > 70 {
		w = 70
	}
	if w < 24 {
		w = 24
	}
	return w
}
