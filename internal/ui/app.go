package ui

import (
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/query"
	"github.com/LinPr/sqltui/internal/reader"
	"github.com/LinPr/sqltui/internal/theme"
)

const toastDuration = 2500 * time.Millisecond

// browsePageTimeout is the ceiling of one "next page" fetch, matching the
// kernel statement timeout.
const browsePageTimeout = 30 * time.Second

// Options configures a new App.
type Options struct {
	Frames  []reader.NamedFrame // initial tabs (already engine-registered)
	Engine  *query.Engine       // embedded SQL engine (nil in db mode)
	Backend db.Backend          // live SQL connection (nil in file mode)
	KV      db.KVBackend        // live redis connection (nil otherwise)

	ThemeName      string
	ShowBorders    bool
	ShowRowNumbers bool
}

// App is the root model: tabs of panes, an overlay stack, the search bar and
// the bottom status line.
type App struct {
	tabs     []*Pane
	active   int
	overlays []Overlay

	th        *theme.Theme
	themeName string

	showBorders    bool
	showRowNumbers bool

	width, height int

	toastText string
	toastID   int

	search SearchBar

	engine  *query.Engine
	backend db.Backend
	kv      db.KVBackend

	// pendingEdit/pendingDelete hold an in-flight cell edit / row delete that
	// a confirm popup is about to commit. They are set by the dispatch cases
	// (ActEdit for Agent E, ActDelete here) and cleared by the commit/cancel
	// built-ins (saveedit/canceledit/deleterows/canceldelete).
	pendingEdit   *PendingEdit
	pendingDelete *PendingDelete

	// schemaC is this app's completion-schema snapshot (see app_schema.go).
	// Created once in New; its own mutex guards every access.
	schemaC *schemaCache

	// syncedFrame caches the frame last registered as "_" (see ensureSynced).
	syncedFrame *data.Frame

	// browse remembers where each table tab's row window ends, so the "next
	// page" key continues the window instead of re-fetching the first one.
	browse map[string]*browseState
}

// browseState tracks one table tab's loaded window and the cursor that
// continues it.
type browseState struct {
	ns         string
	table      string
	paneID     int
	page       int      // OFFSET page (1-based)
	after      []string // keyset cursor at the end of the last window
	sortColumn string   // "" = OFFSET mode
	loaded     int
	total      uint64
	totalFound bool
	done       bool // the last window was short
}

// toastExpiredMsg clears a toast after its timer fires.
type toastExpiredMsg struct{ id int }

// New builds the app from options. Each frame becomes a tab.
func New(opts Options) *App {
	th, ok := theme.Builtin(opts.ThemeName)
	name := opts.ThemeName
	if !ok {
		th = theme.Default()
		name = th.Palette.Name
	}
	a := &App{
		th:             th,
		themeName:      name,
		showBorders:    opts.ShowBorders,
		showRowNumbers: opts.ShowRowNumbers,
		engine:         opts.Engine,
		backend:        opts.Backend,
		kv:             opts.KV,
		schemaC:        &schemaCache{},
		browse:         map[string]*browseState{},
		width:          80,
		height:         24,
	}
	for _, nf := range opts.Frames {
		a.tabs = append(a.tabs, NewPane(nf.Name, nf.Frame))
	}
	return a
}

// deleteKeysReadyMsg carries a resolved primary-key set back into the update
// loop, so the confirm overlay is staged from UI-thread state rather than from
// a catalog read inside it.
type deleteKeysReadyMsg struct {
	frame *data.Frame
	rows  []int
	table string
	ns    string
}

// onBackendChanged lets the db-mode integration drop per-connection caches
// when the app switches connections (the OpenObserve schema overlay captures
// the backend it was built with). dbmode registers it via SetOnBackendChanged;
// ui cannot import dbmode (the dependency runs the other way).
var onBackendChanged func()

// SetOnBackendChanged installs the backend-switch hook (nil clears it).
func SetOnBackendChanged(fn func()) { onBackendChanged = fn }

// exitHooks run once when the app exits, before the live connections are
// closed. Integrations that own work outside the app's own connection
// lifecycle (a kernel dial still in flight, an external editor) register here
// so a UI quit cannot orphan it: the hook cancels the work, then the
// connection teardown releases whatever the work may have installed.
var exitHooks []func()

// RegisterExitHook installs a callback to run on app exit (normal or panic).
// It is the inverse-operation seam for resources the App struct does not own;
// callers should make the callback idempotent.
func RegisterExitHook(fn func()) {
	if fn != nil {
		exitHooks = append(exitHooks, fn)
	}
}

// closeExitResources runs the integration exit hooks and then closes the
// app's live connections. Hooks run first so an in-flight dial is cancelled
// before the connection it might install is torn down (LIFO).
func (a *App) closeExitResources() {
	for _, fn := range exitHooks {
		fn()
	}
	a.CloseConnections()
}

// Run drives the app to completion on the terminal. Whatever live
// connections the app owns are closed when the program returns, so every
// exit path (last tab closed, quit, crash-recoverable return) drops them.
func Run(app *App) (err error) {
	// defer 的注册顺序是执行的倒序：panic 时先跑 closeExitResources（注册在后、
	// 先执行）——它先取消仍在飞行的拨号/编辑器，再关闭连接，最后由 recover
	// 把 panic 转成带栈的错误。此前的顺序调用在 panic 路径会跳过清理，与
	// "every exit path drops them"矛盾；裸 panic 还会把终端留在备用屏里没有
	// 交代。
	defer func() {
		if r := recover(); r != nil {
			app.closeExitResources()
			err = fmt.Errorf("internal error: %v\n%s", r, debug.Stack())
		}
	}()
	defer app.closeExitResources()
	_, err = tea.NewProgram(app).Run()
	return err
}

// CloseConnections closes the live SQL backend and key-value connection the
// app currently holds (both nil-safe). The replacement path in SetBackendMsg
// uses the same policy: a superseded connection is closed immediately.
func (a *App) CloseConnections() {
	if a.backend != nil {
		_ = a.backend.Close() // best effort on teardown
		a.backend = nil
	}
	if a.kv != nil {
		_ = a.kv.Close()
		a.kv = nil
	}
}

// --- tea.Model ---------------------------------------------------------------

func (a *App) Init() tea.Cmd { return nil }

func (a *App) View() tea.View {
	w, h := a.width, a.height
	bodyH := max(1, h-1)

	// When search is active, reserve one line at the top for the search bar
	// and shrink the body accordingly. The status bar stays at the bottom.
	var topBar string
	if a.search.Active() {
		topBar = a.search.View(w, a.th) + "\n"
		bodyH = max(1, bodyH-1)
	}

	bottom := a.renderBottom(w)

	var body string
	if n := len(a.overlays); n > 0 {
		top := a.overlays[n-1]
		box := top.View(w, bodyH, a.th)
		if fs, ok := top.(FullscreenOverlay); ok && fs.Fullscreen() {
			body = FillPage(box, w, bodyH) + "\n" + bottom
		} else {
			// When a non-fullscreen popup sits on top of a fullscreen overlay
			// (e.g. time-range selector over the dashboard panel viewer), use
			// the nearest fullscreen overlay below as the background so the
			// popup floats over it instead of over the empty main content.
			bg := a.renderBody(w, bodyH)
			for i := n - 2; i >= 0; i-- {
				if fs2, ok2 := a.overlays[i].(FullscreenOverlay); ok2 && fs2.Fullscreen() {
					bg = FillPage(a.overlays[i].View(w, bodyH, a.th), w, bodyH)
					break
				}
			}
			body = Composite(bg+"\n"+bottom, box, w, bodyH+1)
		}
	} else {
		body = a.renderBody(w, bodyH) + "\n" + bottom
	}

	v := tea.NewView(topBar + body)
	v.AltScreen = true
	// 波 94：终端标题回答「我在哪个客户端」（Navicat/Terminal 惯例——窗口标题即身份）。
	v.WindowTitle = "sqltui — SQL / KV console"
	return v
}

// --- rendering ----------------------------------------------------------------

func (a *App) renderBody(w, h int) string {
	p := a.pane()
	if p == nil {
		msg := "no data loaded"
		if a.backend != nil || a.kv != nil {
			msg = "no tables open - press : for commands"
		}
		lines := strings.Split(blankLines(w, h, a.th), "\n")
		mid := h / 2
		if mid < len(lines) {
			pad := max(0, (w-len(msg))/2)
			lines[mid] = a.th.Subtle.Render(padLine(strings.Repeat(" ", pad)+msg, w))
		}
		return strings.Join(lines, "\n")
	}

	frame := p.Current()
	if a.search.Active() {
		frame = a.search.Preview()
	}

	if p.Mode == ModeJsonView && frame != nil && frame.NumRows() > 0 {
		return renderJsonView(frame, p.Table.Sel(), p.JsonViewOff, w, h, a.th)
	}

	if p.Mode == ModeSheet && frame != nil && frame.NumRows() > 0 {
		if p.SheetEditing {
			keyW, valW := sheetTableGeometry(frame, w)
			matched := sheetMatchedCols(frame, p.SheetFilter.String())
			actualCol := p.SheetField
			if len(matched) > 0 {
				actualCol = matched[clamp(p.SheetField, 0, len(matched)-1)]
			}
			leftContent := renderSheetKeyPanel(frame, p.Table.Sel(), p.SheetOff, keyW, h, p.SheetField,
				p.SheetFilter.String(), p.SheetFiltering, a.th)
			rightContent := renderSheetDrawer(frame, p.Table.Sel(), actualCol,
				[]rune(p.SheetEdit.String()), p.SheetEdit.Cursor(), p.SheetValOff, valW, h, a.cursorFieldType(), a.th)
			return joinDrawerSplit(leftContent, rightContent, keyW, valW, h, a.th)
		}
		return renderSheet(frame, p.Table.Sel(), p.SheetOff, w, h, p.SheetField,
			false, nil, 0, p.SheetValOff,
			p.SheetFilter.String(), p.SheetFiltering, a.th)
	}

	return p.Table.Render(frame, RenderOpts{
		Width:          w,
		Height:         h,
		Theme:          a.th,
		ShowBorders:    a.showBorders,
		ShowRowNumbers: a.showRowNumbers,
		HeaderCur:      p.Table.ColCursor(),
		SeverityCol:    a.severityColName(),
		TableCols:      p.TableCols,
		NoEllipsis:     len(p.TableCols) > 0,
		HScroll:        p.HScroll,
		HighlightQuery: a.searchQuery(),
		HighlightCols:  p.TableCols,
	})
}

func (a *App) renderBottom(w int) string {
	if a.toastText != "" {
		return a.th.Success.Render(padLine(" "+a.toastText, w))
	}
	info := statusInfo{Tab: 0, NTabs: len(a.tabs), Row: 0}
	if p := a.pane(); p != nil {
		info.Tab = a.active + 1
		info.Crumbs = p.Crumbs()
		if f := p.Current(); f != nil {
			info.Row = p.Table.Sel() + 1
			info.NRows = f.NumRows()
			info.NCols = f.NumCols()
			if f.NumCols() > 0 {
				info.Mode = "fit"
				if p.Table.Expanded() {
					info.Mode = "wide"
				}
				// The column cursor is live in both modes (y-copy targets it).
				info.Col = f.Columns[clamp(p.Table.ColCursor(), 0, f.NumCols()-1)].Name
			}
		}
	}
	switch {
	case a.backend != nil:
		info.Conn = a.backend.Title()
		// S-05 persistent-mode-signal：有待提交编辑/删除时状态栏常驻提示
		// （文本承载，非纯颜色）。TUI 无连接级只读/事务模式，这个是唯一的
		// "会话处于特殊状态"信号。
		if a.pendingEdit != nil {
			info.Mode = info.Mode + " · edit pending"
		}
		if a.pendingDelete != nil {
			info.Mode = info.Mode + " · delete pending"
		}
		// Populate OpenObserve-specific status info via type assertion.
		if oobe, ok := a.backend.(db.QueryParamsSetter); ok {
			info.TimeRange = formatTimeRange(oobe.GetTimeRange())
			info.Page = oobe.GetPage() + 1
			info.PageSize = oobe.GetPageSize()
		}
	case a.kv != nil:
		info.Conn = a.kv.Title()
	}
	return renderStatusBar(info, w, a.th)
}

// severityColName returns the severity column name when connected to OpenObserve.
// Returns "" otherwise (disables severity coloring).
func (a *App) severityColName() string {
	if a.backend != nil && a.backend.Kind() == "openobserve" {
		return "severity"
	}
	return ""
}


func (a *App) pane() *Pane {
	if len(a.tabs) == 0 {
		return nil
	}
	if a.active >= len(a.tabs) {
		a.active = len(a.tabs) - 1
	}
	return a.tabs[a.active]
}

// --- AppContext ----------------------------------------------------------------

func (a *App) CurrentFrame() *data.Frame {
	if p := a.pane(); p != nil {
		return p.Current()
	}
	return nil
}

func (a *App) CurrentRow() int {
	if p := a.pane(); p != nil {
		return p.Table.Sel()
	}
	return 0
}

// CurrentTableNamespace reports the namespace the active table was loaded
// from, so the refresh command can re-fetch the same table. It consults the
// completion cache's table-to-namespace map first, then falls back to the
// backend's connected namespace (when the backend exposes one), and finally
// returns "" (the backend then treats it as the default namespace).
func (a *App) CurrentTableNamespace() string {
	if a.backend == nil {
		return ""
	}
	if p := a.pane(); p != nil {
		c := a.completionCache()
		c.mu.Lock()
		ns := c.ns[p.Title]
		c.mu.Unlock()
		if ns != "" {
			return ns
		}
	}
	if cn, ok := a.backend.(db.Namespaced); ok {
		return cn.CurrentNamespace()
	}
	return ""
}

// warmColumnMeta returns a tea.Cmd that fetches the real column metadata for
// table off the update loop. The resulting columnMetaMsg populates the
// completion cache, so the next View shows the engine-native type inline with
// the value instead of the frame DType fallback. The cache is touched under
// lock only when the connection still matches by the time the fetch returns.
// Returns nil in file mode (no backend).
func (a *App) warmColumnMeta(table string) tea.Cmd {
	be := a.backend
	if be == nil || table == "" {
		return nil
	}
	ns := a.CurrentTableNamespace()
	tableC := table
	return func() tea.Msg {
		m, err := be.ColumnsMeta(ns, tableC)
		return columnMetaMsg{table: tableC, meta: m, err: err}
	}
}

// cursorFieldType returns just the data-type token of the active sheet field
// (e.g. "int", "varchar(255)", "i64"). It reuses cursorFieldMeta so the same
// cache-then-DType fallback path applies: real engine type when the cache is
// warm, the frame DType otherwise. Empty when no pane/frame is active.
func (a *App) cursorFieldType() string {
	dt, _, _, _ := a.cursorFieldMeta()
	return dt
}

func (a *App) BaseCrumb() string {
	if p := a.pane(); p != nil {
		return p.Title
	}
	return ""
}

// TableSource reports the live table the active pane's base frame was
// fetched from (namespace may be empty for engines without namespaces; the
// table is empty when the pane did not originate from a table fetch).
func (a *App) TableSource() (namespace, table string) {
	if p := a.pane(); p != nil {
		return p.sourceNS, p.sourceTable
	}
	return "", ""
}

func (a *App) Crumbs() []string {
	if p := a.pane(); p != nil {
		return p.Crumbs()
	}
	return nil
}

func (a *App) ColumnNames() []string {
	if f := a.CurrentFrame(); f != nil {
		return f.ColumnNames()
	}
	return nil
}

func (a *App) Engine() *query.Engine {
	a.ensureSynced()
	return a.engine
}

func (a *App) TableNames() []string {
	var names []string
	if a.engine != nil {
		if ts, err := a.engine.Tables(); err == nil {
			names = append(names, ts...)
		}
	}
	if a.backend != nil {
		if nss, err := a.backend.Namespaces(); err == nil {
			for _, ns := range nss {
				if ts, err := a.backend.Tables(ns); err == nil {
					names = append(names, ts...)
				}
			}
		}
	}
	return names
}

func (a *App) Backend() db.Backend { return a.backend }
func (a *App) KV() db.KVBackend    { return a.kv }

func (a *App) Theme() *theme.Theme { return a.th }
func (a *App) ThemeName() string   { return a.themeName }

func (a *App) ShowBorders() bool    { return a.showBorders }
func (a *App) ShowRowNumbers() bool { return a.showRowNumbers }

func (a *App) Tabs() []TabInfo {
	out := make([]TabInfo, len(a.tabs))
	for i, p := range a.tabs {
		shape := "0 x 0"
		if f := p.Current(); f != nil {
			shape = fmt.Sprintf("%d x %d", f.NumRows(), f.NumCols())
		}
		out[i] = TabInfo{Title: p.Title, Shape: shape}
	}
	return out
}

func (a *App) ActiveTab() int { return a.active }

func (a *App) ActivePaneID() int {
	if p := a.pane(); p != nil {
		return p.ID()
	}
	return 0
}

// PendingEdit reports the in-flight cell edit awaiting commit, or nil when
// no edit is in progress. Confirm popups read it to render the proposed
// change; the "saveedit" command consumes it.
func (a *App) PendingEdit() *PendingEdit { return a.pendingEdit }

// PendingDelete reports the in-flight row delete awaiting commit, or nil
// when no delete is in progress.
func (a *App) PendingDelete() *PendingDelete { return a.pendingDelete }

func (a *App) searchQuery() string {
	if a.search.Active() {
		return a.search.Query()
	}
	return ""
}

// compile-time interface checks
var (
	_ tea.Model  = (*App)(nil)
	_ AppContext = (*App)(nil)
)
