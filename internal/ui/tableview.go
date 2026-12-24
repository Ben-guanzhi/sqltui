package ui

import (
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/theme"
)

const (
	compactColCap  = 40 // natural column width cap in compact mode
	expandedColCap = 80 // natural column width cap in expanded mode
	sampleRows     = 200
)

// TableView holds the scroll/selection state of one table widget. Rendering
// is stateless apart from remembering the last page size for paging keys.
type TableView struct {
	sel       int  // selected row
	rowOff    int  // first visible row
	colOff    int  // first visible column (expanded mode)
	colCursor int  // cursored column (expanded mode)
	expanded  bool // column mode
	modeSet   bool // column mode already picked (auto at first render, or manual 'e')

	snapCursor bool // scroll colCursor into view on next render
	lastRows   int  // page size observed at last render

	widths widthCache // per-cell display width, memoized by frame identity

	// Windowed width table for the column-limited branch. Its sub-frames are
	// rebuilt every render, so a pointer key cannot work; this table keys on
	// parent frame pointer + parent rows/ncols + cols sequence + window
	// coordinates (base,win,mlo,mhi) + capW. Independent of the widthCache
	// above: the non-column-limited branch continues to use only `widths`.
	tcWidths tableColsWidthCache

	selected map[int]bool // multi-select membership; lazy-init; nil = none
}

// selectMarker is drawn in the gutter (or the leading tag column when there
// is no gutter) of rows belonging to the multi-select set.
const selectMarker = "█"

// RenderOpts carries everything Render needs besides the frame.
type RenderOpts struct {
	Width, Height  int
	Theme          *theme.Theme
	ShowBorders    bool
	ShowRowNumbers bool
	MatchRows      map[int]bool // rows emphasized with the match style

	HeaderCur int // column index to highlight in header (-1 or 0+ valid)
	// SeverityCol, when non-empty, names a column whose value determines the row foreground color.
	// Values matching TRACE/DEBUG/INFO/WARN/ERROR/FATAL (case-insensitive) get distinct colors.
	SeverityCol string
	// TableCols, when non-nil, renders only these column indices.
	// Sheet mode passes nil here so all columns are always visible in detail.
	TableCols []int
	// NoEllipsis disables the "…" truncation indicator on cell values —
	// text is hard-clipped at the column boundary instead.
	NoEllipsis bool
	// HighlightQuery, when non-empty, highlights matching substrings in cell values.
	HighlightQuery string
	// HighlightCols restricts highlighting to these column indices (nil = all cols).
	HighlightCols []int
	// HScroll is the character-level horizontal scroll offset applied to the
	// last visible column. Used when TableCols is set to let the user pan
	// within a single wide column (e.g. OpenObserve body) with h/l keys.
	HScroll int
}

// --- state accessors -------------------------------------------------------

func (tv *TableView) Sel() int       { return tv.sel }
func (tv *TableView) Expanded() bool { return tv.expanded }
func (tv *TableView) ColCursor() int { return tv.colCursor }
func (tv *TableView) ColOff() int    { return tv.colOff }

// SetColCursor sets the column cursor to the given index (clamped to valid range).
func (tv *TableView) SetColCursor(i, ncols int) {
	if ncols <= 0 {
		return
	}
	tv.colCursor = clamp(i, 0, ncols-1)
	tv.snapCursor = true
}

// PageSize is the number of body rows shown at the last render (fallback 10).
func (tv *TableView) PageSize() int {
	if tv.lastRows <= 0 {
		return 10
	}
	return tv.lastRows
}

// Reset returns the view to the top-left with row 0 selected and re-arms the
// automatic column-mode pick for the next frame shown.
func (tv *TableView) Reset() {
	tv.sel, tv.rowOff, tv.colOff, tv.colCursor = 0, 0, 0, 0
	tv.snapCursor = false
	tv.modeSet = false
	tv.ClearSelect()
}

// ClampTo clamps selection and cursor to the bounds of f (used when the
// underlying frame changes but position should be roughly kept). A frame
// change invalidates the multi-select set, so it is cleared here too.
func (tv *TableView) ClampTo(f *data.Frame) {
	if f == nil {
		tv.Reset()
		return
	}
	tv.sel = clamp(tv.sel, 0, f.NumRows()-1)
	tv.rowOff = clamp(tv.rowOff, 0, max(0, f.NumRows()-1))
	tv.colCursor = clamp(tv.colCursor, 0, f.NumCols()-1)
	tv.colOff = clamp(tv.colOff, 0, max(0, f.NumCols()-1))
	tv.ClearSelect()
}

// --- navigation ------------------------------------------------------------

func (tv *TableView) Move(delta, nrows int) {
	tv.sel = clamp(tv.sel+delta, 0, nrows-1)
}

func (tv *TableView) Top() { tv.sel = 0 }

func (tv *TableView) Bottom(nrows int) {
	tv.sel = max(0, nrows-1)
}

func (tv *TableView) HalfPageUp(nrows int)   { tv.Move(-max(1, tv.PageSize()/2), nrows) }
func (tv *TableView) HalfPageDown(nrows int) { tv.Move(max(1, tv.PageSize()/2), nrows) }
func (tv *TableView) PageUp(nrows int)       { tv.Move(-max(1, tv.PageSize()), nrows) }
func (tv *TableView) PageDown(nrows int)     { tv.Move(max(1, tv.PageSize()), nrows) }

func (tv *TableView) Random(nrows int) {
	if nrows > 0 {
		tv.sel = rand.Intn(nrows)
	}
}

// JumpTo selects a specific row (clamped).
func (tv *TableView) JumpTo(row, nrows int) {
	tv.sel = clamp(row, 0, nrows-1)
}

// ToggleExpanded flips the column mode manually; the choice sticks for the
// frame currently shown (no later auto-pick overrides it).
func (tv *TableView) ToggleExpanded() {
	tv.expanded = !tv.expanded
	tv.modeSet = true
}

// LastCol moves the column cursor to the last column and requests that it be
// scrolled into view (wide mode).
func (tv *TableView) LastCol(ncols int) {
	tv.colCursor = max(0, ncols-1)
	tv.snapCursor = true
}

// NextCol / PrevCol / FirstCol move the column cursor (both column modes)
// and request that it be scrolled into view (wide mode).
func (tv *TableView) NextCol(ncols int) {
	tv.colCursor = clamp(tv.colCursor+1, 0, ncols-1)
	tv.snapCursor = true
}

func (tv *TableView) PrevCol(ncols int) {
	tv.colCursor = clamp(tv.colCursor-1, 0, ncols-1)
	tv.snapCursor = true
}

func (tv *TableView) FirstCol() {
	tv.colCursor = 0
	tv.snapCursor = true
}

// --- multi-select ----------------------------------------------------------

// ToggleSelect adds a row to (or removes it from) the multi-select set. The
// set is lazy-initialized on first use so an untouched view stays allocation
// free.
func (tv *TableView) ToggleSelect(row int) {
	if tv.selected == nil {
		tv.selected = map[int]bool{}
	}
	tv.selected[row] = !tv.selected[row]
	if !tv.selected[row] {
		delete(tv.selected, row)
	}
}

// IsSelected reports whether a row is in the multi-select set.
func (tv *TableView) IsSelected(row int) bool {
	return tv.selected != nil && tv.selected[row]
}

// SelectedRows returns the multi-select members in ascending order. The
// returned slice is freshly allocated; callers may mutate it freely.
func (tv *TableView) SelectedRows() []int {
	if tv.selected == nil {
		return nil
	}
	out := make([]int, 0, len(tv.selected))
	for r := range tv.selected {
		out = append(out, r)
	}
	sort.Ints(out)
	return out
}

// ClearSelect empties the multi-select set.
func (tv *TableView) ClearSelect() {
	tv.selected = nil
}

// --- rendering -------------------------------------------------------------

// Render draws the table into a Width x Height cell area.
func (tv *TableView) Render(f *data.Frame, o RenderOpts) string {
	th := o.Theme
	if o.Width <= 0 || o.Height <= 0 {
		return ""
	}
	if f == nil || f.NumCols() == 0 {
		return blankLines(o.Width, o.Height, th)
	}
	// Find severity column in the ORIGINAL frame before sub-framing.
	// When TableCols is set (e.g. OpenObserve summary view), severity is not in
	// the sub-frame so we must look it up from the original frame.
	severityOrigColIdx := -1
	if o.SeverityCol != "" {
		for i := 0; i < f.NumCols(); i++ {
			if f.Columns[i].Name == o.SeverityCol {
				severityOrigColIdx = i
				break
			}
		}
	}
	origFrame := f

	// D（第八轮②段）：限定列那一支的子帧挪到 `tv.rowOff` 钳位**之后**才建（见下），
	// 所以这里的 nrows 取**父帧**——它是真实行数，gutter 宽度、滚动钳位、`r >= nrows`
	// 守卫、行号显示、`ClampTo` 全部继续吃它；子帧只是"渲染行窗口"，不是整帧。
	// ncols 先按父帧取，限定列那一支建完窗口子帧后立刻改回子帧的列数（值不变）。
	nrows, ncols := origFrame.NumRows(), origFrame.NumCols()

	// Vertical budget.
	body := o.Height - 1 // header
	if o.ShowBorders {
		body = o.Height - 4 // top, header, separator, bottom
	}
	if body < 1 {
		body = 1
	}
	tv.lastRows = body

	// Keep selection visible.
	tv.sel = clamp(tv.sel, 0, max(0, nrows-1))
	if tv.sel < tv.rowOff {
		tv.rowOff = tv.sel
	}
	if tv.sel >= tv.rowOff+body {
		tv.rowOff = tv.sel - body + 1
	}
	tv.rowOff = clamp(tv.rowOff, 0, max(0, nrows-body))

	// D（第八轮②段，报告 §13）：限定列那一支只物化**渲染行窗口**——画循环只读
	// [tv.rowOff, tv.rowOff+body)（:400 一带），测宽只读 [lo, hi)（hi-lo ≤ sampleRows），
	// 所以子帧带 max(body, sampleRows) 行就够，不必把父帧 50,000 行的格子全拷一遍。
	// win ≥ sampleRows 是 U-2：真实终端高于 200 行时 body 可以大于 sampleRows，
	// 两个界都要包住 ⇒ 取 max。win ≥ 1（body 已经 ≥ 1）⇒ 子帧行数不会比绘制界少。
	//
	// rowBase：子帧第 0 行对应的**父帧绝对行号**。非限定列那一支 f 就是父帧 ⇒ rowBase 恒 0，
	// 那条道上的绝对下标读法一字不变。
	//
	// **故意写的"绝对下标"点（① 段 U-3 要求复认，不是抄来的）**：对 `Render` 体与三个
	// 行向 helper 入口 grep `\.Cell\(|CellString\(|NumRows\(\)`（`.Cells[` 已被 data 包的
	// 非导出字段消灭）⇒ 行向读点只有
	// naturalWidths(:646)/naturalWidthsCached(:670)/cellWidth(:594,598,604) 里的
	// `f.CellString(r, …)`（r 由 [lo,hi) 给出）与绘制循环那一处；`f.Columns[c].Name`（表头）
	// 是列向；`origFrame.CellString(r, severityColIdx)` 是绝对行号＋**父帧列**，故不动。
	// 窗口内绝对行号 ⇔ 窗口坐标的换算只有 `r - rowBase` 一处。
	//
	// 这一支**接**的是下面那块 tableColsWidthCache（:322 一带），**不是** §11/§12 的 widthCache：
	// 那块按帧指针建键，而这里的 f 是 :292 每帧新造的窗口子帧 ⇒ 指针每帧变、键每帧失配。
	// 所以这块表的键用父帧指针＋窗口坐标。（§13 在这一支留下的"不接缓存"决定，本轮按 ① 段
	// 实测读数**刻意反转**：原文与推翻它的读数见报告 §14.1/§14.5。）
	rowBase := 0
	if len(o.TableCols) > 0 {
		base := tv.rowOff
		win := min(nrows-base, max(body, sampleRows))
		f = tableColsSubFrameWindow(origFrame, o.TableCols, base, win)
		rowBase = base
		ncols = f.NumCols() // 与 pristine 同值：子帧列数 == len(o.TableCols)
	}

	// Horizontal budget.
	inner := o.Width
	if o.ShowBorders {
		inner = o.Width - 2
		if inner < 1 {
			inner = 1
		}
	}
	gutterW := 0
	if o.ShowRowNumbers {
		gutterW = len(strconv.Itoa(max(1, nrows))) + 1
	}
	avail := inner - gutterW
	if avail < 1 {
		avail = 1
	}

	// Column layout.
	lo := tv.rowOff
	hi := min(nrows, lo+sampleRows)
	// 测宽那三个调用现在吃**窗口坐标**：子帧第 j 行 ＝ 父帧绝对行 lo+base 起算的 j。
	// 恒等式 hi-base = min(nrows-base, sampleRows)：pristine 的子帧有整帧 nrows 行，
	// clamp 到 nrows 就是它；D 的子帧只有 win 行，win ≥ hi-base ⇒ clamp 不动 ⇒ 同一张宽度表。
	mlo, mhi := lo-rowBase, hi-rowBase

	// 【已被实测推翻，第十轮②a 更正，报告 §14.1/§14.3】这一支原来的注释原文（§12/§13 时代，
	// 逐字留在下面这块引用里，便于考古）：
	//	"限定列那一支每帧新建子帧（:246-248 → tableColsSubFrame），帧指针必变 ⇒ 宽度缓存
	//	 键必失配，只会付一份永不命中的分配；那一条道上量宽只占整帧的 3–5%，不接缓存。"
	// 逐条对账（① 段 probe14c_e_time_P1/P2.txt，同进程相邻臂；widthsNil 就是"这一支每帧重算
	// 一遍量宽"那条腿）：
	//   - "只占整帧的 3–5%" **不成立**：实测 widthsNil＝整帧 view 的 **18.3–20.1%**
	//     （三轮合并 16–26%）；即便把分母换回 §13 改前的 view 中位，当年也是 5.4–6.2%，
	//     踩在上沿之外。
	//   - "只会付一份永不命中的分配" 仍然对（键里有子帧指针就必失配），但它**不构成理由**：
	//     widthsNil 每帧只分配 16 B／1 次 ⇒ 接不接缓存与分配账无关，这条是**纯时间生意**。
	//   - 引用的锚点已漂：":246-248 → tableColsSubFrame" 现在是 ":289-295 →
	//     tableColsSubFrameWindow"。
	// ⇒ 修法：这一支改接一块**按窗口坐标建键**的宽度表（键里不能有子帧指针）；
	//   非限定列那一支照旧走 &tv.widths，一条指令没动。
	var wc *widthCache
	if len(o.TableCols) == 0 {
		wc = &tv.widths
	}

	// First render of a frame: pick the column mode automatically. When
	// compact fitting would degrade columns badly the view starts expanded.
	if !tv.modeSet {
		tv.modeSet = true
		nat := tv.naturalWidthsFor(f, origFrame, o.TableCols, rowBase, mlo, mhi, compactColCap, wc)
		tv.expanded = autoExpand(nat, fitWidths(nat, avail-(ncols-1)))
	}

	var cols []int   // visible column indices
	var widths []int // display width per visible column
	if tv.expanded {
		nat := tv.naturalWidthsFor(f, origFrame, o.TableCols, rowBase, mlo, mhi, expandedColCap, wc)
		tv.colCursor = clamp(tv.colCursor, 0, ncols-1)
		tv.colOff = clamp(tv.colOff, 0, ncols-1)
		if tv.snapCursor {
			tv.colOff = scrollColIntoView(nat, tv.colOff, tv.colCursor, avail)
			tv.snapCursor = false
		}
		cols, widths = visibleColumns(nat, tv.colOff, avail)
		// After a resize (or any window change) keep the cursor visible.
		if len(cols) > 0 {
			tv.colCursor = clamp(tv.colCursor, cols[0], cols[len(cols)-1])
		}
	} else {
		nat := tv.naturalWidthsFor(f, origFrame, o.TableCols, rowBase, mlo, mhi, compactColCap, wc)
		fitted := fitWidths(nat, avail-(ncols-1))
		tv.colCursor = clamp(tv.colCursor, 0, ncols-1)
		cols = make([]int, ncols)
		for i := range cols {
			cols[i] = i
		}
		widths = fitted
	}

	// When a column subset is active (e.g. OpenObserve timestamp+body),
	// stretch the last column to fill all remaining terminal space so the
	// content is visible. Character-level left/right scroll (HScroll) is
	// applied per cell below, not here.
	if len(o.TableCols) > 0 && len(widths) > 0 {
		used := gutterW + len(widths) - 1
		for _, w := range widths[:len(widths)-1] {
			used += w
		}
		remaining := avail - used - widths[len(widths)-1]
		// Only a column subset stretches: there the tail column is the detail
		// view, and filling the screen with it is the point. With every column
		// visible, [fit] means "size to content" — the leftover stays blank, the
		// way psql and lazysql do it. Stretching one column instead made the
		// widest one (comment) own two thirds of the screen.
		if remaining > 0 && len(widths) < ncols {
			widths[len(widths)-1] += remaining
		}
	}

	var b strings.Builder
	if o.ShowBorders {
		b.WriteString(th.Border.Render("╭" + strings.Repeat("─", inner) + "╮"))
		b.WriteString("\n")
	}

	// Header, with the cursored column emphasized (both column modes: y-copy
	// and the status bar column tag follow the cursor everywhere).
	var hb strings.Builder
	hb.WriteString(th.Header.Render(strings.Repeat(" ", gutterW)))
	for i, c := range cols {
		if i > 0 {
			hb.WriteString(th.Header.Render(" "))
		}
		name := f.Columns[c].Name
		cell := padCell(name, widths[i])
		// Highlight the cursor column with a soft warm tint; other columns use plain header style.
		if c == o.HeaderCur {
			hb.WriteString(th.ColCursor.Render(cell))
		} else {
			hb.WriteString(th.Header.Render(cell))
		}
	}
	used := gutterW
	for i, w := range widths {
		if i > 0 {
			used++
		}
		used += w
	}
	if pad := inner - used; pad > 0 {
		hb.WriteString(th.Header.Render(strings.Repeat(" ", pad)))
	}
	headLine := hb.String()
	if ansi.StringWidth(headLine) > inner {
		// Fit-mode separators can overflow a pathologically narrow viewport.
		headLine = ansi.Truncate(headLine, inner, "…")
	}
	b.WriteString(wrapBorder(headLine, o.ShowBorders, th))
	b.WriteString("\n")

	if o.ShowBorders {
		b.WriteString(th.Border.Render("├" + strings.Repeat("─", inner) + "┤"))
		b.WriteString("\n")
	}

	// Find severity column index for per-row coloring (-1 when disabled).
	// Uses severityOrigColIdx (from original frame) — already computed above.
	severityColIdx := severityOrigColIdx
	_ = origFrame // used in row loop below

	// Body rows.
	cells := make([]string, len(cols))
	for i := 0; i < body; i++ {
		r := tv.rowOff + i
		var line string
		if r >= nrows {
			line = th.Text.Render(strings.Repeat(" ", inner))
		} else {
			sel := tv.IsSelected(r)
			rowStyle := th.RowEven
			gstyle := th.Gutter
			switch {
			case r == tv.sel:
				rowStyle = th.RowSelected
				gstyle = th.RowSelected
			case sel:
				// Multi-select members use the match style so they stay
				// distinct from the active cursor (th.RowSelected).
				rowStyle = th.Match
				gstyle = th.Match
			case o.MatchRows != nil && o.MatchRows[r]:
				rowStyle = th.Match
			case r%2 == 1:
				rowStyle = th.RowOdd
			}
			if severityColIdx >= 0 && r != tv.sel && !sel {
				sev := strings.ToUpper(origFrame.CellString(r, severityColIdx))
				if c := severityColor(sev); c != "" {
					rowStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(c))
					gstyle = rowStyle
				}
			}
			highlightedRow := false
			for j, c := range cols {
				// 绝对行号 r（= tv.rowOff+i）→ 窗口坐标 r-rowBase；非限定列那一支 rowBase==0，
				// 这一行与 pristine 逐字同义（r 仍受 :433 的 `r >= nrows` 守卫，nrows 是父帧行数）。
				val := f.CellString(r-rowBase, c)
				// Apply character-level scroll to the last column when active.
				if o.HScroll > 0 && j == len(cols)-1 && len(o.TableCols) > 0 {
					val = ansi.TruncateLeft(val, o.HScroll, "")
				}
				// Character highlight: only for non-cursor, non-multiselect rows.
				// We deliberately do NOT wrap in rowStyle so the row background
				// is neutral — only the matched characters get the highlight colour.
				if o.HighlightQuery != "" && r != tv.sel && !sel {
					raw := HighlightSubstr(val, o.HighlightQuery, th.Match, lipgloss.NewStyle())
					if w := ansi.StringWidth(raw); w > widths[j] {
						raw = ansi.Truncate(raw, widths[j], "")
					}
					if pad := widths[j] - ansi.StringWidth(raw); pad > 0 {
						raw += strings.Repeat(" ", pad)
					}
					cells[j] = raw
					highlightedRow = true
				} else {
					cells[j] = padCellOpts(val, widths[j], o.NoEllipsis)
				}
			}
			rowText := strings.Join(cells, " ")
			gut := ""
			if gutterW > 0 {
				num := strconv.Itoa(r + 1)
				if sel {
					// Replace the gutter's trailing space with the marker so
					// total width is unchanged.
					gut = gstyle.Render(padLeft(num, gutterW-1) + selectMarker)
				} else {
					gut = gstyle.Render(padLeft(num, gutterW-1) + " ")
				}
			} else if sel {
				// No gutter: lead with a 2-cell tag column and shave it off
				// the cell budget so the row keeps the same width.
				tag := th.Match.Render(selectMarker + " ")
				line = tag + rowStyle.Render(padLine(rowText, inner-2))
				b.WriteString(wrapBorder(line, o.ShowBorders, th))
				if i < body-1 || o.ShowBorders {
					b.WriteString("\n")
				}
				continue
			}
			if highlightedRow {
				line = gut + rowText
				if w := ansi.StringWidth(line); w < inner {
					line += strings.Repeat(" ", inner-w) // neutral padding, no background
				}
			} else {
				line = gut + rowStyle.Render(padLine(rowText, inner-gutterW))
			}
		}
		b.WriteString(wrapBorder(line, o.ShowBorders, th))
		if i < body-1 || o.ShowBorders {
			b.WriteString("\n")
		}
	}

	if o.ShowBorders {
		b.WriteString(th.Border.Render("╰" + strings.Repeat("─", inner) + "╯"))
	}
	return b.String()
}

func wrapBorder(line string, borders bool, th *theme.Theme) string {
	if !borders {
		return line
	}
	side := th.Border.Render("│")
	return side + line + side
}

func blankLines(w, h int, th *theme.Theme) string {
	line := th.Text.Render(strings.Repeat(" ", w))
	lines := make([]string, h)
	for i := range lines {
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}


// formatTimeRange formats a minute count into a human-readable time range string.
func formatTimeRange(minutes int) string {
	switch {
	case minutes < 60:
		return fmt.Sprintf("last %dm", minutes)
	case minutes < 1440:
		return fmt.Sprintf("last %dh", minutes/60)
	default:
		return fmt.Sprintf("last %dd", minutes/1440)
	}
}

// severityColor returns a foreground color hex string for the given severity text.
// Follows OpenTelemetry conventions: TRACE=gray, DEBUG=blue, INFO=green, WARN=yellow, ERROR=red, FATAL=bright red.
func severityColor(sev string) string {
	switch {
	case strings.HasPrefix(sev, "FATAL"):
		return "#ff5f5f"
	case strings.HasPrefix(sev, "ERROR"):
		return "#e06c75"
	case strings.HasPrefix(sev, "WARN"):
		return "#e5c07b"
	case strings.HasPrefix(sev, "INFO"):
		return "#98c379"
	case strings.HasPrefix(sev, "DEBUG"):
		return "#61afef"
	case strings.HasPrefix(sev, "TRACE"):
		return "#7f848e"
	}
	return ""
}
