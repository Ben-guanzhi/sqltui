package ui

import (
	"fmt"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/LinPr/sqltui/internal/config"
	"github.com/LinPr/sqltui/internal/db"
	dbcore "github.com/LinPr/sqltui/internal/db/core"
	"github.com/LinPr/sqltui/internal/theme"
)

// pop implements "q": sheet -> table, stack pop, close tab, quit on last.
func (a *App) pop() tea.Cmd {
	p := a.pane()
	if p == nil {
		return tea.Quit
	}
	if p.Mode == ModeSheet {
		p.Mode = ModeTable
		return nil
	}
	if p.Pop() {
		return nil
	}
	return a.closeTab(a.active)
}

// startDelete gathers the rows to delete (the multi-select set, or the cursor
// row when nothing is selected) and hands off to the confirm-delete popup. In
// database mode it first resolves the table's primary keys: a table without a
// primary key cannot be safely deleted and is rejected with a toast. File mode
// always has an implicit identity (row index) so it skips the PK check.
func (a *App) startDelete() tea.Cmd {
	p := a.pane()
	if p == nil {
		return nil
	}
	f := p.Current()
	if f == nil {
		return nil
	}
	nrows := f.NumRows()
	if nrows == 0 {
		return nil
	}
	rows := p.Table.SelectedRows()
	if len(rows) == 0 {
		rows = []int{clamp(p.Table.Sel(), 0, nrows-1)}
	}
	if a.backend != nil {
		table := a.BaseCrumb()
		ns := a.CurrentTableNamespace()
		// The PK probe is a catalog query (30s timeout): issuing it from the
		// Update loop froze the whole TUI for that long on a dead connection.
		// Resolve it in the command's goroutine; the ready message re-enters
		// the update loop to stage the confirm overlay.
		return func() tea.Msg {
			pks, err := a.backend.PrimaryKeys(ns, table)
			if err != nil {
				return ErrorMsg{Err: err}
			}
			if len(pks) == 0 {
				return ToastMsg{Text: "no primary key, cannot delete"}
			}
			return deleteKeysReadyMsg{frame: f, rows: rows, table: table, ns: ns}
		}
	}
	// file mode
	a.pendingDelete = &PendingDelete{Frame: f, Rows: rows}
	return a.runCommand("confirmdelete", "")
}

// escBack implements esc's "go back one level" in table mode. Unlike pop it
// never closes a tab and never quits: sheet -> table, stack pop, and on the
// base frame it steps back OUT to the browser overlay (db mode) or the
// connection form (empty db-mode workspace). In file mode the base frame is
// the bottom of the hierarchy and esc does nothing.
func (a *App) escBack() tea.Cmd {
	dbMode := a.backend != nil || a.kv != nil
	p := a.pane()
	if p == nil {
		// Empty workspace: back to the connection form (registered by the
		// db-mode integration as the "connect" factory).
		if dbMode {
			return a.runCommand("connect", "")
		}
		return nil
	}
	if p.Mode == ModeSheet {
		p.Mode = ModeTable
		return nil
	}
	if p.Pop() {
		return nil
	}
	// Base frame: one level up is the schema browser (SQL backends) or the
	// key browser (the db-mode integration wraps the "schema" factory to
	// serve it when a key-value connection is live).
	if dbMode {
		return a.runCommand("schema", "")
	}
	return nil
}

// --- commands ---------------------------------------------------------------------

// runCommand resolves a command name: reserved built-ins first, then the
// popup factory registry.
func (a *App) runCommand(name, arg string) tea.Cmd {
	switch name {
	case "quit":
		return tea.Quit
	case "reset":
		if p := a.pane(); p != nil {
			p.Reset()
		}
		return nil
	case "toggleborders":
		a.showBorders = !a.showBorders
		a.persistUI()
		return nil
	case "togglerownumbers":
		a.showRowNumbers = !a.showRowNumbers
		a.persistUI()
		return nil
	case "reloadconfig":
		uc, err := config.ReadUIConfig()
		if err != nil {
			a.overlays = append(a.overlays, errBox{err: fmt.Errorf("reload config: %w", err)})
			return nil
		}
		if th, ok := theme.Builtin(uc.Theme); ok {
			a.th, a.themeName = th, uc.Theme
		}
		a.showBorders = uc.ShowBorders
		a.showRowNumbers = uc.ShowRowNumbers
		return a.setToast("config reloaded")
	case "saveedit":
		if a.pendingEdit == nil {
			return nil
		}
		pe := *a.pendingEdit
		a.pendingEdit = nil
		if p := a.pane(); p != nil {
			p.SheetEditing = false
		}
		return commitCellEdit(a, pe)
	case "canceledit":
		a.pendingEdit = nil
		if p := a.pane(); p != nil {
			p.SheetEditing = false
		}
		return a.setToast("edit canceled")
	case "deleterows":
		if a.pendingDelete == nil {
			return nil
		}
		pd := *a.pendingDelete
		a.pendingDelete = nil
		if p := a.pane(); p != nil {
			p.Table.ClearSelect()
		}
		return commitRowDelete(a, pd)
	case "canceldelete":
		a.pendingDelete = nil
		if p := a.pane(); p != nil {
			p.Table.ClearSelect()
		}
		return nil
	}

	factory, ok := Factories[name]
	if !ok {
		// The search bar is part of the app itself; serve these directly
		// when no popup has claimed the names.
		switch name {
		case "search", "fuzzysearch":
			if f := a.CurrentFrame(); f != nil {
				a.search.Start(f, name == "fuzzysearch")
			}
			return nil
		}
		a.overlays = append(a.overlays, errBox{err: fmt.Errorf("unknown command: %s", name)})
		return nil
	}
	ov, err := factory(a, arg)
	if err != nil {
		a.overlays = append(a.overlays, errBox{err: err})
		return nil
	}
	if ov != nil {
		return a.pushOverlay(ov)
	}
	return nil
}

// pushOverlay appends an overlay to the stack and starts its Init command
// when it has one (OverlayIniter).
func (a *App) pushOverlay(ov Overlay) tea.Cmd {
	a.overlays = append(a.overlays, ov)
	if in, ok := ov.(OverlayIniter); ok {
		return in.Init()
	}
	return nil
}

// PushOverlay adds an overlay before the program starts. Database mode uses
// it to show the connection form on top of the empty workspace.
func (a *App) PushOverlay(ov Overlay) {
	if ov != nil {
		a.overlays = append(a.overlays, ov)
	}
}

// applyFrame handles ApplyFrameMsg: push onto the originating pane's stack or
// open a new tab.
func (a *App) applyFrame(m ApplyFrameMsg) tea.Cmd {
	if m.Frame == nil {
		return nil
	}
	if m.RegisterAs != "" && a.engine != nil {
		_ = a.engine.Register(m.RegisterAs, m.Frame) // best effort, mirrors CLI load
	}
	newTab := m.NewTab || len(a.tabs) == 0
	var target *Pane
	if !newTab {
		if m.PaneID != 0 {
			// Route the result back to the pane the command was run from; the
			// user may have switched tabs while it executed. A vanished pane
			// (tab closed mid-flight) falls back to opening a new tab.
			target = a.paneByID(m.PaneID)
			newTab = target == nil
		} else {
			target = a.pane()
			newTab = target == nil
		}
	}
	if newTab {
		title := m.TabTitle
		if title == "" {
			title = m.Crumb
		}
		if title == "" {
			title = "result"
		}
		p := NewPane(title, m.Frame)
		p.TableCols = m.TableCols
		p.sourceNS, p.sourceTable = m.SourceNamespace, m.SourceTable
		a.tabs = append(a.tabs, p)
		a.active = len(a.tabs) - 1
		a.seedBrowse(p)
	} else {
		crumb := m.Crumb
		if crumb == "" {
			crumb = "op"
		}
		target.Push(m.Frame, crumb)
	}
	if m.Truncated {
		// The frame holds only the first AdHocRowLimit rows; say so, so the
		// result never reads as complete (an export or a trusted view would
		// silently drop the tail).
		return a.setToast(fmt.Sprintf("showing first %d rows (ad-hoc cap reached)", dbcore.AdHocRowLimit))
	}
	return nil
}

// browseKey 是 browse map 的键。必须带 paneID：browseState 的游标
// （st.after/page/done）是**每个标签各自**的翻页进度，而 ns|table 只能
// 唯一到"哪张表"——同一张表开第二个标签时旧键被 seedBrowse 覆盖，两个
// 标签共享同一个游标：在 A 标签翻页会把 B 标签的窗口也推进（frame 经
// st.paneID 回给 A，但游标已动），交叉污染且无报错。Pane.ID() 是原子
// 计数器发的唯一 id，天然作键的第三段。
func (a *App) browseKey(p *Pane) string {
	return p.sourceNS + "|" + p.sourceTable + "|" + strconv.Itoa(p.ID())
}

// seedBrowse records where a table tab's window stands. The refresh path
// (ReplaceBaseMsg) re-seeds so a mid-walk refresh starts over at page 1.
func (a *App) seedBrowse(p *Pane) {
	if p.sourceNS == "" || p.sourceTable == "" {
		return
	}
	base := p.Base()
	if base == nil {
		return
	}
	state := &browseState{
		ns:     p.sourceNS,
		table:  p.sourceTable,
		paneID: p.ID(),
		page:   1,
		loaded: base.NumRows(),
	}
	a.browse[a.browseKey(p)] = state
}

// activeBrowse is the browse state of the active tab's table, or nil when the
// active tab is not a table or has no window yet.
func (a *App) activeBrowse() *browseState {
	p := a.pane()
	if p == nil || p.sourceNS == "" || p.sourceTable == "" {
		return nil
	}
	return a.browse[a.browseKey(p)]
}

// BrowsePageMsg carries one "next page" window back to the pane it was
// requested for.
type BrowsePageMsg struct {
	st  *browseState
	res *db.BrowsePageResult
	err error
}

// browsePageApplied lands a BrowsePageMsg: append the window to the pane's
// frame, update the cursor and the window bounds, and report the page.
func (a *App) browsePageApplied(m BrowsePageMsg) tea.Cmd {
	if m.err != nil {
		return a.setToast("加载下一页失败：" + m.err.Error())
	}
	st, res := m.st, m.res
	p := a.paneByID(st.paneID)
	if p == nil || res == nil || res.Frame == nil {
		return nil // the tab closed while the window was in flight
	}
	base := p.Base()
	if base == nil {
		return nil
	}
	window := res.Frame
	for i := 0; i < window.NumRows(); i++ {
		base.AppendRow(window.Row(i))
	}
	// The cursor continues the window: the sort column's value at the end
	// (keyset), or the OFFSET page (no sort key).
	if window.NumRows() == 0 {
		// An empty window means the walk is exhausted: mark done so the
		// next ">" reports "已是最后一页" instead of fetching again.
		st.done = true
		return a.setToast("已是最后一页")
	}
	if res.SortColumn != "" {
		col := window.ColumnIndex(res.SortColumn)
		last := window.Row(window.NumRows() - 1)
		if col >= 0 {
			switch v := last[col].(type) {
			case nil:
				// keyset cannot continue past a NULL sort key: WHERE pk > NULL
				// matches nothing, so the walk is exhausted, not stuck.
				st.done = true
			case time.Time:
				// ISO 8601 with T: the text cursor binds against a datetime
				// sort column, and fmt.Sprint's "+0800 CST" suffix parses
				// nowhere.
				st.after = []string{v.Format("2006-01-02T15:04:05.9999999")}
			case []byte:
				// A BLOB sort column continues as its text form: fmt.Sprint's
				// "[104 101 ...]" byte list never matches in SQL.
				st.after = []string{string(v)}
			default:
				st.after = []string{fmt.Sprint(v)}
			}
			st.sortColumn = res.SortColumn
		}
	}
	// The page counter feeds the toast: it advances in keyset mode too.
	st.page++
	st.loaded += window.NumRows()
	if res.TotalFound {
		st.total, st.totalFound = res.Total, true
	}
	st.done = window.NumRows() < TableFetchLimit

	status := fmt.Sprintf("第 %d 页 · 已加载 %d 行", st.page, st.loaded)
	if st.totalFound {
		status += fmt.Sprintf(" · 共 %d 行", st.total)
	}
	if st.done {
		status += "（已到最后一页）"
	}
	return a.setToast(status)
}

// replaceBase handles ReplaceBaseMsg: swap the base frame of the target pane
// (used by the refresh command to reload the current table in place).
func (a *App) replaceBase(m ReplaceBaseMsg) tea.Cmd {
	var target *Pane
	if m.PaneID != 0 {
		target = a.paneByID(m.PaneID)
	}
	if target == nil {
		target = a.pane()
	}
	if target == nil || m.Frame == nil {
		return nil
	}
	target.ReplaceBase(m.Frame)
	// Re-seed the browse walk: the fresh frame is page 1 again, so the
	// walk restarts from the top instead of continuing on a stale cursor.
	a.seedBrowse(target)
	return nil
}

// paneByID finds an open pane by its stable ID; nil when it was closed.
func (a *App) paneByID(id int) *Pane {
	for _, p := range a.tabs {
		if p.ID() == id {
			return p
		}
	}
	return nil
}

func (a *App) closeTab(i int) tea.Cmd {
	if len(a.tabs) == 0 {
		return tea.Quit
	}
	i = clamp(i, 0, len(a.tabs)-1)
	closed := a.tabs[i]
	a.tabs = append(a.tabs[:i], a.tabs[i+1:]...)
	// 逆操作：连接是 app 级的，关一个 tab 不能关掉它；但该 tab 自己登记的
	// 浏览窗口（seedBrowse 以 Pane.ID 为第三段键）必须撤回，否则窗口游标会
	// 随 pane 一起成为孤儿，永久留在 browse 表里。
	if closed != nil {
		delete(a.browse, a.browseKey(closed))
	}
	if len(a.tabs) == 0 {
		return tea.Quit
	}
	// Closing a tab before the active one shifts the slice left; follow the
	// active pane so the user keeps looking at the same tab.
	if i < a.active {
		a.active--
	}
	if a.active >= len(a.tabs) {
		a.active = len(a.tabs) - 1
	}
	return nil
}

func (a *App) registerTable(name string) tea.Cmd {
	if a.engine == nil {
		a.overlays = append(a.overlays, errBox{err: fmt.Errorf("no embedded SQL engine in this mode")})
		return nil
	}
	f := a.CurrentFrame()
	if f == nil {
		a.overlays = append(a.overlays, errBox{err: fmt.Errorf("no frame to register")})
		return nil
	}
	if err := a.engine.Register(name, f); err != nil {
		a.overlays = append(a.overlays, errBox{err: err})
		return nil
	}
	return a.setToast("registered as " + name)
}

// ensureSynced re-registers the active frame under "_" so that
// `select * from _` targets what the user is looking at. The registration is
// O(rows), so it runs lazily — only when SQL is about to execute (Engine())
// and only if the frame under view changed since the last sync (frames are
// immutable by convention, so pointer identity is a valid cache key).
func (a *App) ensureSynced() {
	if a.engine == nil {
		return
	}
	if f := a.CurrentFrame(); f != nil && f != a.syncedFrame {
		if a.engine.Register("_", f) == nil { // best effort
			a.syncedFrame = f
		}
	}
}

func (a *App) setToast(text string) tea.Cmd {
	a.toastText = text
	a.toastID++
	id := a.toastID
	return tea.Tick(toastDuration, func(time.Time) tea.Msg {
		return toastExpiredMsg{id: id}
	})
}

func (a *App) persistUI() {
	_ = config.WriteUIConfig(&config.UIConfig{ // best effort
		Theme:          a.themeName,
		ShowBorders:    a.showBorders,
		ShowRowNumbers: a.showRowNumbers,
	})
}
