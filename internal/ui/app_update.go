package ui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/theme"
)

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = m.Width, m.Height
		return a, nil

	case PushOverlayMsg:
		if m.Overlay != nil {
			return a, a.pushOverlay(m.Overlay)
		}
		return a, nil

	case SetBackendMsg:
		var warm tea.Cmd
		if m.Backend != nil && m.Backend != a.backend {
			if a.backend != nil {
				_ = a.backend.Close() // superseded: a reconnect replaces it
			}
			a.backend = m.Backend
			// 会话管理能力随连接切换：backend 能暴露内核驱动则断言
			// ProcessLister（MySQL/PG/MSSQL 支持，其它自然降级为不支持）。
			SetProcessListerForBackend(m.Backend)
			// The completion cache pins the backend it was warmed against; a
			// new connection must rebind it and drop the stale snapshot, or
			// sheet type rows silently degrade and every warm fetch is
			// discarded until the query editor happens to re-warm it.
			a.schemaC.mu.Lock()
			a.schemaC.resetFor(m.Backend)
			a.schemaC.mu.Unlock()
			if onBackendChanged != nil {
				onBackendChanged()
			}
			// Warm the namespace off the update loop: the delete-confirm and
			// completion paths resolve it from the update loop, and on
			// postgres a cold lookup is a real query (30s on a dead server).
			if _, ok := a.backend.(db.NamespaceWarmer); ok {
				warm = func() tea.Msg {
					a.backend.(db.NamespaceWarmer).WarmNamespace()
					return nil
				}
			}
		}
		if m.KV != nil && m.KV != a.kv {
			if a.kv != nil {
				_ = a.kv.Close()
			}
			a.kv = m.KV
		}
		return a, warm

	case deleteKeysReadyMsg:
		a.pendingDelete = &PendingDelete{Frame: m.frame, Rows: m.rows, Table: m.table, Namespace: m.ns}
		return a, a.runCommand("confirmdelete", "")

	case CloseOverlayMsg:
		if n := len(a.overlays); n > 0 {
			a.overlays = a.overlays[:n-1]
		}
		return a, nil

	case ErrorMsg:
		a.overlays = append(a.overlays, errBox{err: m.Err})
		return a, nil

	case ToastMsg:
		return a, a.setToast(m.Text)

	case toastExpiredMsg:
		if m.id == a.toastID {
			a.toastText = ""
		}
		return a, nil

	case ApplyFrameMsg:
		return a, a.applyFrame(m)

	case BrowsePageMsg:
		return a, a.browsePageApplied(m)

	case ReplaceBaseMsg:
		return a, a.replaceBase(m)

	case RunCommandMsg:
		return a, a.runCommand(m.Name, m.Arg)

	case SetThemeMsg:
		th, ok := theme.Builtin(m.Name)
		if !ok {
			a.overlays = append(a.overlays, errBox{err: fmt.Errorf("unknown theme: %s", m.Name)})
			return a, nil
		}
		a.th, a.themeName = th, m.Name
		a.persistUI()
		return a, a.setToast("theme: " + m.Name)

	case ToggleBordersMsg:
		a.showBorders = !a.showBorders
		a.persistUI()
		return a, nil

	case ToggleRowNumbersMsg:
		a.showRowNumbers = !a.showRowNumbers
		a.persistUI()
		return a, nil

	case ResetStackMsg:
		if p := a.pane(); p != nil {
			p.Reset()
		}
		return a, nil

	case JumpToRowMsg:
		if p := a.pane(); p != nil && p.Current() != nil {
			p.Table.JumpTo(m.Row, p.Current().NumRows())
		}
		return a, nil

	case JumpToTabMsg:
		if len(a.tabs) > 0 {
			a.active = clamp(m.Index, 0, len(a.tabs)-1)
		}
		return a, nil

	case CloseTabMsg:
		return a, a.closeTab(m.Index)

	case RegisterTableMsg:
		return a, a.registerTable(m.Name)

	case ExecProcessMsg:
		if m.Cmd == nil {
			return a, nil
		}
		return a, tea.ExecProcess(m.Cmd, tea.ExecCallback(m.OnDone))

	case OobeColsSelectedMsg:
		if p := a.pane(); p != nil && a.backend != nil {
			f := p.Current()
			if f != nil {
				cols := make([]int, 0, len(m.Columns))
				for _, name := range m.Columns {
					for i, col := range f.Columns {
						if col.Name == name {
							cols = append(cols, i)
							break
						}
					}
				}
				if len(cols) > 0 {
					p.TableCols = cols
					p.HScroll = 0
				}
			}
		}
		return a, nil

	case SetQueryParamsMsg:
		if a.backend != nil {
			if oo, ok := a.backend.(db.QueryParamsSetter); ok {
				needsReset := m.Minutes != oo.GetTimeRange()
				oo.SetTimeRange(m.Minutes)
				page := m.Page
				if needsReset {
					page = 0
				}
				oo.SetPage(page)
				oo.SetPageSize(m.PageSize)
				if needsReset {
					if tw, ok2 := a.backend.(db.TimeWindowResetter); ok2 {
						tw.ResetTimeWindow()
					}
				}
				return a, tea.Batch(
					a.runCommand("refreshtable", ""),
					a.setToast(fmt.Sprintf("time: %d min  p%d  size: %d", m.Minutes, page+1, m.PageSize)),
				)
			}
		}
		return a, nil

	case columnMetaMsg:
		// An async ColumnsMeta fetch finished. On success store the metadata
		// into the completion cache so the next View shows the real type
		// instead of the frame DType fallback. The cache may be unbound when
		// WarmCompletionSchema never ran (cold open); bind it to the current
		// backend in that case. A cache bound to a different backend
		// (connection swapped mid-flight) rejects the store.
		if m.err == nil && m.meta != nil && a.backend != nil {
			c := a.completionCache()
			c.mu.Lock()
			if c.backend == nil {
				c.backend = a.backend
				c.ns = make(map[string]string)
				c.cols = make(map[string][]string)
				c.meta = make(map[string][]db.ColumnMeta)
				c.fetched = make(map[string]bool)
			}
			if c.backend == a.backend {
				c.meta[m.table] = m.meta
				c.fetched[m.table] = true
				if c.cols[m.table] == nil {
					cols := make([]string, len(m.meta))
					for i, cm := range m.meta {
						cols[i] = cm.Name
					}
					c.cols[m.table] = cols
				}
			}
			c.mu.Unlock()
		}
		return a, nil

	case tea.PasteMsg:
		// Bracketed paste follows key routing: the top overlay swallows it;
		// with no overlay open it feeds the active search bar.
		if n := len(a.overlays); n > 0 {
			ov, cmd := a.overlays[n-1].Update(msg)
			a.overlays[n-1] = ov
			return a, cmd
		}
		if a.search.Active() {
			a.search.Paste(m.Content)
			if p := a.pane(); p != nil {
				p.Table.ClampTo(a.search.Preview())
			}
		}
		return a, nil

	case cellSavedMsg:
		// An async UPDATE finished. On success toast and refresh the table so
		// the edit is visible; on error surface the error overlay.
		if m.err != nil {
			a.overlays = append(a.overlays, errBox{err: m.err})
			return a, nil
		}
		// 0 affected rows on a keyed UPDATE is not "updated 0 row(s)": the guard
		// (or the key) matched nothing, which means the row changed or vanished
		// since this page was read. Say that, and refresh so the reader sees why.
		if m.rows == 0 {
			cmds := []tea.Cmd{a.setToast("not saved: the row changed since it was read")}
			if a.backend != nil {
				cmds = append(cmds, a.runCommand("refreshtable", ""))
			}
			return a, tea.Batch(cmds...)
		}
		cmds := []tea.Cmd{a.setToast(fmt.Sprintf("updated %d row(s)", m.rows))}
		if a.backend != nil {
			cmds = append(cmds, a.runCommand("refreshtable", ""))
		}
		return a, tea.Batch(cmds...)

	case rowsDeletedMsg:
		// An async DELETE finished. On success toast, refresh the table and
		// clear the multi-select set; on error surface the error overlay.
		if m.err != nil {
			a.overlays = append(a.overlays, errBox{err: m.err})
			return a, nil
		}
		if p := a.pane(); p != nil {
			p.Table.ClearSelect()
		}
		cmds := []tea.Cmd{a.setToast(fmt.Sprintf("deleted %d row(s)", m.rows))}
		if a.backend != nil {
			cmds = append(cmds, a.runCommand("refreshtable", ""))
		}
		return a, tea.Batch(cmds...)

	case tea.KeyPressMsg:
		// ctrl+c layering: a modal overlay owns it first (confirm boxes bind
		// it to cancel, the table-fetch overlay cancels the fetch and closes
		// itself — quitting from under one would throw the user's pending
		// decision away). Next the statement in flight: the query editor
		// closes as soon as a statement is sent, so a running query has no
		// other handle. Then active inline editors (search bar, sheet cell
		// edit / filter) bind ctrl+c to cancel themselves. With nothing
		// modal, editing, or running, it quits, as before.
		if m.String() == "ctrl+c" {
			if n := len(a.overlays); n > 0 {
				return a.handleKey(m)
			}
			if c, ok := a.backend.(db.Canceler); ok && c.CancelRunning() {
				return a, a.setToast("query canceled")
			}
			if p := a.pane(); a.search.Active() || (p != nil && (p.SheetEditing || p.SheetFiltering)) {
				return a.handleKey(m)
			}
			return a, tea.Quit
		}
		return a.handleKey(m)

	default:
		// Anything else (ticks, async results, ...) goes to the top overlay
		// so self-updating overlays keep working.
		if n := len(a.overlays); n > 0 {
			ov, cmd := a.overlays[n-1].Update(msg)
			a.overlays[n-1] = ov
			return a, cmd
		}
		return a, nil
	}
}

// --- key handling ---------------------------------------------------------------

func (a *App) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Modal overlays swallow every key.
	if n := len(a.overlays); n > 0 {
		ov, cmd := a.overlays[n-1].Update(msg)
		a.overlays[n-1] = ov
		return a, cmd
	}

	if a.search.Active() {
		return a.handleSearchKey(msg)
	}

	key := msg.String()
	if key == "ctrl+c" {
		return a, tea.Quit
	}

	p := a.pane()
	if p != nil && p.Mode == ModeJsonView {
		switch key {
		case "j", "down":
			p.JsonViewOff++
		case "k", "up":
			if p.JsonViewOff > 0 {
				p.JsonViewOff--
			}
		case "q", "esc":
			p.Mode = ModeSheet
		}
		return a, nil
	}
	if p != nil && p.Mode == ModeSheet {
		// While inline-editing a sheet field, keys go to the edit handler
		// before the normal SheetBindings dispatch: j/k and other nav keys
		// must not move the cursor mid-edit.
		if p.SheetEditing {
			return a.handleSheetEditKey(msg)
		}
		// While the field-filter input is active, keys go to the filter
		// handler instead of the normal dispatch so "/" can pre-type the
		// first rune and esc clears the filter instead of leaving sheet mode.
		if p.SheetFiltering {
			return a.handleSheetFilterKey(msg)
		}
		return a, a.dispatch(actionFor(key, SheetBindings, GlobalBindings), key)
	}
	// space/p opens unified query-params popup for OpenObserve backends
	if p != nil && p.Mode == ModeTable && (key == "space" || key == "p") {
		if a.backend != nil {
			if _, ok := a.backend.(db.TimeRanger); ok {
				return a, a.runCommand("queryparams", "")
			}
		}
	}

	// In column zoom mode (f key), left/right do character-level scroll.
	if p != nil && p.Mode == ModeTable && p.ColZoomed {
		const hStep = 10
		switch key {
		case "l", "right":
			p.HScroll += hStep
			if max := hScrollMax(p); max > 0 && p.HScroll > max {
				p.HScroll = max
			}
			return a, nil
		case "h", "left":
			p.HScroll -= hStep
			if p.HScroll < 0 {
				p.HScroll = 0
			}
			return a, nil
		}
	}

	return a, a.dispatch(actionFor(key, TableBindings, GlobalBindings), key)
}

// hScrollMax is the widest cell of the pane's last visible column (the one
// HScroll pans within), past which scrolling right shows nothing. Zero — a
// pane with no frame or no TableCols — leaves the offset unclamped upward.
func hScrollMax(p *Pane) int {
	f := p.Current()
	if f == nil || len(p.TableCols) == 0 {
		return 0
	}
	col := p.TableCols[len(p.TableCols)-1]
	if col < 0 || col >= f.NumCols() {
		return 0
	}
	max := 0
	for i := 0; i < f.NumRows(); i++ {
		if w := ansi.StringWidth(f.CellString(i, col)); w > max {
			max = w
		}
	}
	return max
}

// handleSheetFilterKey routes keys while the sheet field-filter input is
// active. esc/ctrl+c clear the filter and exit filter input; enter commits the
// current pattern (filter stays applied, input closes); backspace pops the
// last rune; ctrl+u clears the text; up/down/j/k move the cursor within the
// matched set; printable runes append and reset the cursor to the first
// match. After each change the matched set is recomputed and SheetField is
// clamped, with the left list edge-followed.
func (a *App) handleSheetFilterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := a.pane()
	if p == nil {
		return a, nil
	}
	f := p.Current()
	if f == nil {
		return a, nil
	}
	key := msg.String()
	switch key {
	case "esc", "ctrl+c":
		p.SheetFiltering = false
		p.SheetFilter = LineInput{}
		p.SheetField = 0
		p.SheetOff = 0
		return a, nil
	case "enter":
		p.SheetFiltering = false
		// Keep the filter applied. Clamp the cursor to the matched set and
		// edge-follow so the entry stays visible.
		a.clampSheetToMatched(f, p)
		return a, nil
	case "backspace", "ctrl+h":
		p.SheetFilter.Backspace()
		p.SheetField = 0
		p.SheetOff = 0
		a.clampSheetToMatched(f, p)
		return a, nil
	case "ctrl+u":
		p.SheetFilter.Clear()
		p.SheetField = 0
		p.SheetOff = 0
		return a, nil
	case "up", "k":
		if p.SheetField > 0 {
			p.SheetField--
		}
		p.SheetValOff = 0
		a.edgeFollowSheet(f, p)
		return a, nil
	case "down", "j":
		matched := sheetMatchedCols(f, p.SheetFilter.String())
		if len(matched) > 0 && p.SheetField < len(matched)-1 {
			p.SheetField++
		}
		p.SheetValOff = 0
		a.edgeFollowSheet(f, p)
		return a, nil
	default:
		if t := msg.Key().Text; t != "" && msg.Mod == 0 {
			p.SheetFilter.InsertKey(t)
			p.SheetField = 0
			p.SheetOff = 0
			a.clampSheetToMatched(f, p)
		}
		return a, nil
	}
}

// clampSheetToMatched ensures SheetField is a valid index into the current
// matched set and re-runs the left-list edge-follow. Called after every
// filter mutation that can shrink the matched set.
func (a *App) clampSheetToMatched(f *data.Frame, p *Pane) {
	matched := sheetMatchedCols(f, p.SheetFilter.String())
	if len(matched) == 0 {
		p.SheetField = 0
		p.SheetOff = 0
		return
	}
	if p.SheetField >= len(matched) {
		p.SheetField = len(matched) - 1
	}
	if p.SheetField < 0 {
		p.SheetField = 0
	}
	a.edgeFollowSheet(f, p)
}

// edgeFollowSheet advances SheetOff so the cursored entry stays visible in
// the sheet body, mirroring renderSheet's geometry exactly.
func (a *App) edgeFollowSheet(f *data.Frame, p *Pane) {
	matched := sheetMatchedCols(f, p.SheetFilter.String())
	if len(matched) == 0 {
		p.SheetOff = 0
		return
	}
	keyW, valW := sheetTableGeometry(f, a.width)
	bodyH := max(1, a.height-1)
	// Mirror renderSheet's header accounting: row header + col header + footer
	// hint = 3. Add 1 more when the filter line is visible.
	headers := 3
	if p.SheetFiltering || strings.TrimSpace(p.SheetFilter.String()) != "" {
		headers = 4
	}
	visible := bodyH - headers
	if visible < 1 {
		visible = 1
	}
	dataRow := p.Table.Sel()
	// Single Θ(m) scan builds a prefix sum; count/offset/end are all O(1)
	// (SICP-style memoization).
	heights := sheetBodyEntryHeightsCols(f, matched, dataRow, keyW, valW)
	total := heights[len(matched)]
	curStart := heights[p.SheetField]
	curEnd := heights[p.SheetField+1] - 1
	maxOff := max(0, total-visible)
	if curStart < p.SheetOff {
		p.SheetOff = curStart
	} else if curEnd >= p.SheetOff+visible {
		p.SheetOff = curEnd - visible + 1
		if p.SheetOff > curStart {
			p.SheetOff = curStart
		}
	}
	p.SheetOff = clamp(p.SheetOff, 0, maxOff)
}

// handleSheetEditKey routes keys while a sheet field is being inline-edited.
// esc/ctrl+c cancel (keeping the original value); ctrl+s commits via the
// "confirmsave" command; printable runes insert at the cursor; backspace
// deletes before the cursor; left/right/home/end/ctrl+a/ctrl+e move the
// cursor; ctrl+u clears the buffer. After each mutation the right-pane
// value scroll is re-clamped. Any other key is swallowed so the field does
// not move.
func (a *App) handleSheetEditKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := a.pane()
	if p == nil {
		return a, nil
	}
	f := p.Current()
	if f == nil {
		return a, nil
	}
	key := msg.String()
	switch key {
	case "esc", "ctrl+c":
		p.SheetEditing = false
		p.SheetEdit = LineInput{}
		return a, nil
	case "ctrl+s":
		// Same matched-set resolution as ActEdit: the UPDATE must name the
		// column the user was looking at, not the frame's raw index.
		col := sheetActiveCol(f, p.SheetField, p.SheetFilter.String())
		if col < 0 {
			return a, nil
		}
		a.pendingEdit = &PendingEdit{
			Frame:     f,
			Row:       p.Table.Sel(),
			Col:       col,
			ColName:   f.Columns[col].Name,
			OldValue:  f.CellString(p.Table.Sel(), col),
			NewValue:  p.SheetEdit.String(),
			Table:     a.BaseCrumb(),
			Namespace: a.CurrentTableNamespace(),
		}
		return a, a.runCommand("confirmsave", "")
	default:
		// The shared line-input machine covers backspace/delete/cursor moves/
		// ctrl+u and unmodified printable inserts; every other key is
		// swallowed so the field does not move.
		p.SheetEdit.Handle(msg)
	}
	// Re-clamp the right-pane value scroll to the edit buffer length.
	_, valW := sheetTableGeometry(f, a.width)
	// drawer header: fieldname(type) + separator + hint = 3 lines
	visible := max(1, max(1, a.height-1)-3)
	editCol := sheetActiveCol(f, p.SheetField, p.SheetFilter.String())
	count := 0
	if editCol >= 0 {
		count = sheetValueLineCount(f, p.Table.Sel(), editCol, valW)
	}
	if editing := p.SheetEdit.Len(); editing > 0 {
		count = strings.Count(ansi.Wrap(p.SheetEdit.String(), valW, ""), "\n") + 1
	}
	maxOff := max(0, count-visible)
	// Keep the cursor line in view while typing.
	curLine, _ := sheetEditLineOf([]rune(p.SheetEdit.String()), p.SheetEdit.Cursor(), valW)
	if curLine < p.SheetValOff {
		p.SheetValOff = curLine
	} else if curLine >= p.SheetValOff+visible {
		p.SheetValOff = curLine - visible + 1
	}
	p.SheetValOff = clamp(p.SheetValOff, 0, maxOff)
	return a, nil
}

func (a *App) handleSearchKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c":
		a.search.Cancel()
		if p := a.pane(); p != nil {
			p.Table.ClampTo(p.Current())
		}
		return a, nil
	case "enter":
		f, crumb, ok := a.search.Commit()
		if p := a.pane(); ok && p != nil {
			p.Push(f, crumb)
		} else if p != nil {
			p.Table.ClampTo(p.Current())
		}
		return a, nil
	case "backspace":
		a.search.Backspace()
	default:
		if t := msg.Key().Text; t != "" {
			a.search.Type(t)
		}
	}
	if p := a.pane(); p != nil {
		p.Table.ClampTo(a.search.Preview())
	}
	return a, nil
}

// dispatchGlobal handles actions that work even without an active pane/frame.
// It returns (cmd, handled): handled=false means the action needs a pane.
func (a *App) dispatchGlobal(action string) (tea.Cmd, bool) {
	switch action {
	case ActQuit:
		return tea.Quit, true
	case ActHelp:
		return a.runCommand("help", ""), true
	case ActPalette:
		return a.runCommand("palette", ""), true
	case ActTabSwitch:
		return a.runCommand("tabs", ""), true
	case ActPrevTab:
		if len(a.tabs) > 1 {
			a.active = (a.active - 1 + len(a.tabs)) % len(a.tabs)
		}
		return nil, true
	case ActNextTab:
		if len(a.tabs) > 1 {
			a.active = (a.active + 1) % len(a.tabs)
		}
		return nil, true
	case ActEscBack:
		// Handled before the pane check: on an empty db-mode workspace esc
		// reopens the connection form.
		return a.escBack(), true
	}
	return nil, false
}

// dispatchTableNav handles cursor/expansion actions; handled=false means the
// action belongs to the main dispatch switch.
func (a *App) dispatchTableNav(action string, p *Pane, nrows, ncols int) bool {
	switch action {
	case ActUp:
		p.Table.Move(-1, nrows)
	case ActDown:
		p.Table.Move(1, nrows)
	case ActTop:
		p.Table.Top()
	case ActBottom:
		p.Table.Bottom(nrows)
	case ActHalfUp:
		p.Table.HalfPageUp(nrows)
	case ActHalfDown:
		p.Table.HalfPageDown(nrows)
	case ActPageUp:
		p.Table.PageUp(nrows)
	case ActPageDown:
		p.Table.PageDown(nrows)
	case ActRandom:
		p.Table.Random(nrows)
	case ActLeft:
		p.Table.PrevCol(ncols)
	case ActRight:
		p.Table.NextCol(ncols)
	case ActFirstCol:
		p.Table.FirstCol()
	case ActLastCol:
		p.Table.LastCol(ncols)
	case ActExpand:
		p.Table.ToggleExpanded()
	default:
		return false
	}
	return true
}

// dispatchNextPage advances an OpenObserve page or a SQL browse window.
func (a *App) dispatchNextPage() tea.Cmd {
	if a.backend == nil {
		return nil
	}
	if oobe, ok := a.backend.(db.Paged); ok {
		// End-of-data probe: the last fetch came back short — a page
		// short of the page size, including an empty one — so the next
		// offset is past the end. Walking there issues a full SSE round
		// trip that returns nothing, silently. The probe is 0 before
		// the first fetch, so Fetched keeps that initial state from
		// blocking paging; any later zero is a real empty page.
		if oobe.Fetched() && oobe.LastHits() < oobe.GetPageSize() {
			return a.setToast("已是最后一页")
		}
		oobe.SetPage(oobe.GetPage() + 1)
		return a.runCommand("refreshtable", "")
	}
	// SQL tables: load the next window (keyset when the table has a
	// single sort key, OFFSET otherwise) instead of re-fetching.
	if bb, ok := a.backend.(db.BrowseBackend); ok {
		if st := a.activeBrowse(); st != nil && !st.done {
			req := &db.BrowsePageRequest{
				After: st.after,
				Page:  st.page + 1,
				Limit: TableFetchLimit,
			}
			st := st
			return func() tea.Msg {
				// The ctx lives inside the Cmd closure: a defer in dispatch
				// fires the moment dispatch returns the command — before the
				// runtime runs it — and BrowsePage received an already-cancelled
				// context (green tests hid this: the fake ignores ctx).
				ctx, cancel := context.WithTimeout(context.Background(), browsePageTimeout)
				defer cancel()
				res, err := bb.BrowsePage(ctx, st.ns, st.table, req)
				return BrowsePageMsg{st: st, res: res, err: err}
			}
		}
		// The pane is not a browsable table (a query result, a panel):
		// there is no page walk to be "at the end of", so stay silent
		// like ActPrevPage's equivalent — the old toast claimed "last
		// page" for a pane that never paged.
		if st := a.activeBrowse(); st != nil && st.done {
			return a.setToast("已是最后一页")
		}
	}
	return nil
}

// dispatchPrevPage steps back an OpenObserve page or moves the cursor one
// window up within the already-loaded SQL rows.
func (a *App) dispatchPrevPage(nrows int) tea.Cmd {
	if a.backend == nil {
		return nil
	}
	if oobe, ok := a.backend.(db.Paged); ok {
		if oobe.GetPage() > 0 {
			oobe.SetPage(oobe.GetPage() - 1)
			return a.runCommand("refreshtable", "")
		}
		return a.setToast("已是第一页")
	}
	// SQL 表：已加载的窗口行都在 base frame 里，< 就地把光标上移
	// 一窗（与 > 的服务端续读对称）；已在顶时如实反馈，不再静默。
	if p := a.pane(); p != nil {
		before := p.Table.Sel()
		p.Table.Move(-TableFetchLimit, nrows)
		if p.Table.Sel() == before {
			return a.setToast("已在第一页")
		}
	}
	return nil
}

// exitColZoom restores saved TableCols and cursor position.
func exitColZoom(p *Pane, ncols int) {
	p.ColZoomed = false
	p.TableCols = p.savedTableCols
	p.savedTableCols = nil
	p.HScroll = 0
	// Restore column cursor to where it was before zoom.
	targetCols := len(p.TableCols)
	if targetCols == 0 {
		targetCols = ncols
	}
	p.Table.SetColCursor(p.savedColCursor, targetCols)
}

// enterColZoom zooms into the column under the cursor.
func enterColZoom(p *Pane) {
	cur := p.Table.ColCursor()
	originalIdx := cur
	if len(p.TableCols) > 0 && cur < len(p.TableCols) {
		originalIdx = p.TableCols[cur]
	}
	p.savedTableCols = p.TableCols
	p.savedColCursor = cur // save sub-frame cursor position
	p.ColZoomed = true
	p.TableCols = []int{originalIdx}
	p.HScroll = 0
}

// dispatchModes handles sheet/zoom/column-focus mode switches.
func (a *App) dispatchModes(action string, p *Pane, f *data.Frame, nrows, ncols int) (tea.Cmd, bool) {
	switch action {
	case ActColFocus:
		if ncols == 0 {
			return nil, true
		}
		if p.ColZoomed {
			exitColZoom(p, ncols)
		} else {
			enterColZoom(p)
		}
		return nil, true
	case ActOobeCols:
		if a.backend != nil && a.backend.Kind() == "openobserve" {
			return a.runCommand("oobecols", ""), true
		}
		return nil, true
	case ActSheet:
		if nrows > 0 {
			p.Mode = ModeSheet
			p.SheetOff = 0
			p.SheetField = 0
			p.SheetValOff = 0
			p.SheetEditing = false
			p.SheetEdit = LineInput{}
			p.SheetFilter = LineInput{}
			p.SheetFiltering = false
			// Warm the column-metadata cache for this table so the sheet shows
			// the real engine type (e.g. "varchar(255)") instead of the frame
			// DType fallback ("str" on mysql). Skipped when the cache is already
			// populated or in file mode (no backend -> warmColumnMeta is nil).
			if a.backend != nil && a.columnMetaFor(p.Title) == nil {
				return a.warmColumnMeta(p.Title), true
			}
		}
		return nil, true
	case ActSheetFilter:
		// "/" enters filter input with a fresh buffer. While already filtering
		// this is never reached: handleKey routes to handleSheetFilterKey
		// before dispatch, so a literal "/" lands as a printable rune.
		p.SheetFilter = LineInput{}
		p.SheetFiltering = true
		return nil, true
	case ActBack:
		p.Mode = ModeTable
		return nil, true
	case ActSheetDown, ActSheetUp:
		matched := sheetMatchedCols(f, p.SheetFilter.String())
		if len(matched) == 0 {
			return nil, true
		}
		delta := 1
		if action == ActSheetUp {
			delta = -1
		}
		p.SheetField = clamp(p.SheetField+delta, 0, len(matched)-1)
		// A new field shows its value from the top, and cancels any in-flight
		// inline edit (the edit buffer belongs to the previous field).
		p.SheetValOff = 0
		if p.SheetEditing {
			p.SheetEditing = false
			p.SheetEdit = LineInput{}
		}
		a.edgeFollowSheet(f, p)
		return nil, true
	case ActJsonView:
		if p != nil && p.Mode == ModeSheet {
			p.JsonViewOff = 0
			p.Mode = ModeJsonView
		}
		return nil, true
	}
	return nil, false
}

// dispatchRefresh reloads the active table or reports how to do it.
func (a *App) dispatchRefresh() tea.Cmd {
	if a.backend != nil {
		if tw, ok := a.backend.(db.TimeWindowResetter); ok {
			tw.ResetTimeWindow()
		}
		return a.runCommand("refreshtable", "")
	}
	if a.kv != nil {
		return a.setToast("use r in the key browser to rescan")
	}
	return a.setToast("use :import to reload") // file mode fallback
}

// dispatchCopy handles clipboard actions.
func (a *App) dispatchCopy(action string, p *Pane, f *data.Frame, nrows, ncols int) (tea.Cmd, bool) {
	switch action {
	case ActCopy:
		text := rowClipboardText(f, p.Table.Sel())
		return tea.Batch(tea.SetClipboard(text), a.setToast("copied to clipboard")), true
	case ActCopyCell:
		if nrows == 0 || ncols == 0 {
			return nil, true
		}
		c := clamp(p.Table.ColCursor(), 0, ncols-1)
		r := clamp(p.Table.Sel(), 0, nrows-1)
		return tea.Batch(
			tea.SetClipboard(f.CellString(r, c)),
			a.setToast("copied cell "+f.Columns[c].Name),
		), true
	case ActCopyRow:
		if nrows == 0 {
			return nil, true
		}
		r := clamp(p.Table.Sel(), 0, nrows-1)
		return tea.Batch(
			tea.SetClipboard(rowClipboardText(f, r)),
			a.setToast(fmt.Sprintf("copied row %d", r+1)),
		), true
	}
	return nil, false
}

// dispatchSearch handles search and command invocations.
func (a *App) dispatchSearch(action, key string, p *Pane, f *data.Frame) (tea.Cmd, bool) {
	switch action {
	case ActFuzzy:
		if len(p.TableCols) > 0 {
			p.HScroll = 0
			a.search.StartCols(f, true, p.TableCols)
		} else {
			a.search.Start(f, true)
		}
		return nil, true
	case ActExact:
		a.search.Start(f, false)
		return nil, true
	case ActInfo:
		return a.runCommand("info", ""), true
	case ActGoto:
		return a.runCommand("goto", key), true
	case ActPop:
		return a.pop(), true
	}
	return nil, false
}

// dispatchEdit opens inline editing of the active sheet field.
func (a *App) dispatchEdit(p *Pane, f *data.Frame, nrows, ncols int) tea.Cmd {
	// Toggle inline edit on the cursored sheet field. Only meaningful in
	// sheet mode; in table mode e is unbound. While already editing, e is
	// a no-op (esc cancels, ctrl+s commits).
	if p.Mode != ModeSheet || f == nil || nrows == 0 || ncols == 0 {
		return nil
	}
	if p.SheetEditing {
		return nil
	}
	// SheetField is an index into the filter's matched set, not the frame:
	// editing the raw index while a filter is active would read (and then
	// ctrl+s write) a different column than the one on screen.
	col := sheetActiveCol(f, p.SheetField, p.SheetFilter.String())
	if col < 0 {
		return nil
	}
	val := f.CellString(p.Table.Sel(), col)
	p.SheetEdit = NewLineInput(val)
	p.SheetEditing = true
	p.SheetValOff = 0
	return nil
}

// dispatchUndo cancels a pending edit or delete before it commits.
func (a *App) dispatchUndo() tea.Cmd {
	// S-02 single-undo-gesture: undo the pending edit or pending delete
	// while it waits for confirmation (the TUI's only pre-commit state).
	if a.pendingEdit != nil {
		if p := a.pane(); p != nil {
			p.SheetEditing = false
		}
		a.pendingEdit = nil
		return a.setToast("undo: edit canceled")
	}
	if a.pendingDelete != nil {
		a.pendingDelete = nil
		if p := a.pane(); p != nil {
			p.Table.ClearSelect()
		}
		return a.setToast("undo: delete canceled")
	}
	return a.setToast("nothing to undo")
}

// dispatch executes a semantic action from the keymap.
func (a *App) dispatch(action, key string) tea.Cmd {
	if cmd, handled := a.dispatchGlobal(action); handled {
		return cmd
	}
	p := a.pane()
	var f *data.Frame
	if p != nil {
		f = p.Current()
	}
	nrows, ncols := 0, 0
	if f != nil {
		nrows, ncols = f.NumRows(), f.NumCols()
	}

	if p == nil || f == nil {
		return nil
	}
	if a.dispatchTableNav(action, p, nrows, ncols) {
		return nil
	}
	if cmd, handled := a.dispatchModes(action, p, f, nrows, ncols); handled {
		return cmd
	}
	if cmd, handled := a.dispatchCopy(action, p, f, nrows, ncols); handled {
		return cmd
	}
	if cmd, handled := a.dispatchSearch(action, key, p, f); handled {
		return cmd
	}
	if action == ActEdit {
		return a.dispatchEdit(p, f, nrows, ncols)
	}
	if action == ActRefresh {
		return a.dispatchRefresh()
	}

	switch action {
	case ActToggleSelect:
		if p != nil && f != nil && nrows > 0 {
			p.Table.ToggleSelect(p.Table.Sel())
		}
		return nil
	case ActDelete:
		return a.startDelete()
	case ActUndo:
		return a.dispatchUndo()
	case ActNextPage:
		return a.dispatchNextPage()
	case ActPrevPage:
		return a.dispatchPrevPage(nrows)
	}
	return nil
}
