package ui

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/Ben-guanzhi/bindings/tui"

	"github.com/LinPr/sqltui/internal/data"
)

// --- width math (pure, unit-tested) ----------------------------------------

// widthCache 复用"每格显示宽度"：键＝帧指针 + 行数 + 列数，值＝每格 ansi.StringWidth 的
// 原始宽度（不含 capW 截断），所以 compact(40) 与 expanded(80) 两条道共用同一份料。
//
// Render 每帧都要把 [lo,hi) × 视图列数的每一格重新格式化再量宽（:603），而宽度只与帧
// 有关：同一帧第二帧起，每格从一次 ANSI 宽度解析降到一次数组读。
//
// 存"格"而不存"列宽向量"：向量把 lo 也算进去了（:290 的 lo＝tv.rowOff），翻页就会给出
// 上一帧的宽度；按格存则翻页只有新进入窗口的那几格付全价，其余命中。
//
// buf 存 width+1，0＝没算过 ⇒ 零值就是"空"，窗口外的格永不计算。
//
// 键里没有每格内容：帧的不可变由类型系统强制（data/frame.go 的 Column.cells 非导出，
// 包外写不了格值），改一格走 WithCell 换新帧（align 按帧指针判失配、clear 复用缓冲），
// 追加会改行数（AppendRow 仅限构建期）。
//
// 第七轮（§12）在这份料上加了两件事，各自独立可关：
//   - **换帧不重新 make**（reset）：块长对上就 clear 复用。①量到的建料价差 10–33×
//     （A 10,038→362 ns、C 176,236→16,957、F 12,554→381），且打字那一支每键换帧
//     （searchbar.go:111 的 s.base.Select(rows) 造新预览帧）也吃这条——那正是 §11 登记的代价。
//   - **被规模上限排除的大帧改按窗口跨度放料**：一块 widthCacheSpanRows 行的料 ＋ 一个
//     行锚 base，窗口跑出覆盖就重放锚并清零。界内帧**不走这一档**：①实测窗口跨度在界内
//     帧的滚动腿上是 6–16× 劣化（清跨度＝把整帧的记忆丢掉），所以界内仍是整帧
//     （span==rows、base==0 ⇒ 下标与第六轮逐位相同）。
type widthCache struct {
	f         *data.Frame
	rows      int
	ncols     int
	base      int // buf 覆盖的第一行；界内帧恒为 0
	span      int // buf 的行跨度；界内帧恒为 rows
	buf       []uint32
	builds    int // make 了几次；测试用它钉"必须命中"这条性质
	clears    int // 复用同一块、只清零的次数（换帧与重放锚都算＝省下的 make）
	reanchors int // 窗口跑出覆盖、重放锚的次数
	outside   int // 取数落在覆盖之外的格数；产品路径上恒为 0，测试钉它
	computed  int // 真正付了 StringWidth 的格数
}

// widthCacheMaxCells 是缓存的规模上限（格数，每格 4 B）。reader 侧没有行数上限，
// 超限的大帧不再"整档不缓存"，改走下面那一档窗口跨度；连窗口都放不下的（列极多）
// 仍然按老路直接量。
const widthCacheMaxCells = 200_000

// 窗口跨度档的预算。窗口本身恒 ≤ sampleRows 行（:291 的 hi＝min(nrows, lo+sampleRows)），
// 所以一块 2*sampleRows 行的料就够；锚往上留 sampleRows/2 行 ⇒ 上下各有 100 行的免费滚动。
// 预算取自常量而不是每帧的 (lo,hi) ⇒ 块长与窗高无关 ⇒ 换帧与重放锚永远能走 clear、
// 不必回到 make。
const (
	widthCacheSpanRows = 2 * sampleRows
	widthCacheSpanLead = sampleRows / 2
)

// align 在每遍量宽开头对账：换帧就换料（长度对上就 clear 复用）；界内帧的窗口不参与锚
// （span==rows ⇒ 覆盖恒成立）；越限帧只在窗口跑出 [base, base+span) 时重放锚＋清零。
// lo/hi 要已经过夹逼——由 naturalWidthsCached 入口用与循环里同一套 clamp 保证。
func (c *widthCache) align(f *data.Frame, lo, hi int) {
	if c.f != f || c.rows != f.NumRows() || c.ncols != f.NumCols() {
		c.reset(f, lo, hi)
		return
	}
	if c.buf == nil || (lo >= c.base && hi <= c.base+c.span) {
		return
	}
	c.reanchors++
	c.base = clamp(lo-widthCacheSpanLead, 0, c.rows-c.span)
	clear(c.buf)
	c.clears++ // 重放锚也是"复用同一块、只清零"，与换帧同一笔账
	c.computed = 0
}

// cellWidth 取一格宽度；没算过就地算并存下。缓存不可用（nil / 放不下）时直接量。
//
// 覆盖检查不是冗余防线：少了它，col*span+(r-base) 在 r 出界时会指向**别的槽位**并给出
// 别格的宽度（界内帧 span==rows、base==0，这一支永远成立）。产品路径上 outside 恒为 0，
// 这条不变量由 align 的对账给出、由测试钉住。
func (c *widthCache) cellWidth(f *data.Frame, r, col int) int {
	if c == nil || c.buf == nil {
		return ansi.StringWidth(f.CellString(r, col))
	}
	if r < c.base || r >= c.base+c.span {
		c.outside++
		return ansi.StringWidth(f.CellString(r, col))
	}
	i := col*c.span + (r - c.base)
	if v := c.buf[i]; v != 0 {
		return int(v) - 1
	}
	w := ansi.StringWidth(f.CellString(r, col))
	c.buf[i] = uint32(w) + 1
	c.computed++
	return w
}

// reset 换键即放料：宽度本身只有 4 B/格，但滞留一个大帧比这贵得多。
func (c *widthCache) reset(f *data.Frame, lo, hi int) {
	rows, ncols := f.NumRows(), f.NumCols()
	c.f, c.rows, c.ncols, c.computed = f, rows, ncols, 0
	c.base, c.span = 0, 0
	if rows <= 0 || ncols <= 0 {
		c.buf = nil
		return
	}
	limit := widthCacheMaxCells / ncols // 上限允许的行数；除一次，不写 rows*ncols 免溢出
	span := 0
	switch {
	case rows <= limit:
		span = rows // 界内：整帧跨度，base 恒 0
	case widthCacheSpanRows <= limit:
		span = min(rows, widthCacheSpanRows) // 走到这里 rows>limit≥400 ⇒ span 恒 400
		c.base = clamp(lo-widthCacheSpanLead, 0, rows-span)
	}
	if span <= 0 { // 连窗口档都放不下 ⇒ 不建缓存
		c.buf = nil
		return
	}
	c.span = span
	if len(c.buf) == span*ncols {
		clear(c.buf)
		c.clears++
		return
	}
	c.buf = make([]uint32, span*ncols)
	c.builds++
}

// naturalWidths computes, per column, max(header width, widest cell among
// rows [lo, hi)), capped at capW and floored at 1.
func naturalWidths(f *data.Frame, lo, hi, capW int) []int {
	lo = clamp(lo, 0, f.NumRows())
	hi = clamp(hi, lo, f.NumRows())
	out := make([]int, f.NumCols())
	for c := range f.Columns {
		w := ansi.StringWidth(f.Columns[c].Name)
		for r := lo; r < hi; r++ {
			if cw := ansi.StringWidth(f.CellString(r, c)); cw > w {
				w = cw
			}
			if w >= capW {
				w = capW
				break
			}
		}
		out[c] = clamp(w, 1, capW)
	}
	return out
}

// naturalWidthsCached 与 naturalWidths 逐格等价，只是每格宽度改从缓存取：循环形状、
// 早停条件、clamp 全部原样保留 ⇒ 两者必须给出同一个向量。c 为 nil 时就是原路。
//
// 入口先 align：夹逼后的 (lo,hi) 只有这里知道（缓存自己不看 Render 的状态），对账必须
// 在循环之前、用与循环同一套 clamp 的值做——cellWidth 里没有第二次键检查。
func naturalWidthsCached(f *data.Frame, lo, hi, capW int, c *widthCache) []int {
	lo = clamp(lo, 0, f.NumRows())
	hi = clamp(hi, lo, f.NumRows())
	if c != nil {
		c.align(f, lo, hi)
	}
	out := make([]int, f.NumCols())
	for col := range f.Columns {
		w := ansi.StringWidth(f.Columns[col].Name)
		for r := lo; r < hi; r++ {
			if cw := c.cellWidth(f, r, col); cw > w {
				w = cw
			}
			if w >= capW {
				w = capW
				break
			}
		}
		out[col] = clamp(w, 1, capW)
	}
	return out
}

// --- 限定列那一支的窗口宽度表（第十轮②a，报告 §14，机制 M1）-----------------

// tableColsWidthCache 给限定列（RenderOpts.TableCols 非空）那一支记忆化**一整遍量宽的结果**：
// 键＝父帧指针 + 父帧行数/列数 + cols 序列（逐元素）+ 窗口坐标 (base, win, mlo, mhi) + capW。
//
// 为什么不复用上面那块 widthCache：那块按**帧指针**建键，而这一支的 f 是 :292 每帧新造的
// 窗口子帧 ⇒ 指针每帧变、键每帧失配（§13 实测那一支 builds==0 且 widths.f==nil）。这里把键
// 换成"父帧＋窗口"这一族不变量：同一个父帧、同一组列、同一个渲染窗口 ⇒ 量宽结果必同。
//
// 键的**每一维都是必要的**，少一维不是"少一次命中"而是"读到别的窗口的宽度"＝显示偏差：
//   - f/rows/ncols：帧的不可变由类型系统强制（data/frame.go，Column.cells 非导出），改一格走 WithCell 换新帧，追加改行数；
//   - cols：**父帧不变就换 cols 序列**在产品里是真会发生的（app.go:247/950-971/1306、
//     tablefetch.go:92）⇒ 只比 len 不比元素，就会把 {0,1} 的表给 {0,2} 用；
//   - base/win：窗口子帧的内容由这两维决定（§13 的机制）；
//   - mlo/mhi：这一遍扫的是子帧的哪几行；
//   - capW：compact(40) 与 expanded(80) 两条道的截断不同 ⇒ 分开存（两条道各占一块键，
//     互相顶掉；这是单槽表，代价是切换 mode 的那一帧重建）。
//
// 存"结果向量"而不是"每格宽度"：这一支的窗口整体命中/整体失配（键里有 mlo/mhi），
// 增量重放省不下任何一段；命中就是 0 次格读，正是 ① 段 widthsHit 那条下界对应的路。
//
// 交给调用方的永远是副本（cw.val 从不出门）：缓存里放一个可被下游改写的切片，等于把
// 静默错误放进长期状态。未命中时跑的是**老路**（naturalWidthsCached 传 nil ⇒ 与 §13 的
// 每帧重算由构造逐格等价），所以本机制没有第二条量宽实现可漂移。
type tableColsWidthCache struct {
	f        *data.Frame
	rows     int
	ncols    int
	keyCols  []int // cols 序列的常驻副本（逐元素比）
	base     int   // 窗口子帧第 0 行对应的父帧绝对行号（＝tv.rowOff）
	win      int   // 窗口子帧行数
	mlo      int   // 测宽窗口在子帧坐标里的下界
	mhi      int   // 上界
	capW     int
	val      []int // 常驻的结果向量副本
	valid    bool
	builds   int // 真正跑了一遍量宽的次数
	hits     int // 命中回表的次数
	computed int // 按窗口预算计的格读次数（命中＝0；早停时这是上界，见 naturalWidthsFor 注释）
}

// match 逐维比键；还没有表（valid==false）时恒不命中。
func (cw *tableColsWidthCache) match(f *data.Frame, cols []int, base, win, mlo, mhi, capW int) bool {
	if !cw.valid || cw.f != f || cw.rows != f.NumRows() || cw.ncols != f.NumCols() {
		return false
	}
	if cw.base != base || cw.win != win || cw.mlo != mlo || cw.mhi != mhi || cw.capW != capW {
		return false
	}
	if len(cw.keyCols) != len(cols) {
		return false
	}
	for i, c := range cols {
		if cw.keyCols[i] != c {
			return false
		}
	}
	return true
}

// get 要表：命中回副本；未命中就地跑一遍老路并把键与值存下。
//
// 越界是 fail-loud（panic）而不是静默错列：老路 naturalWidthsCached 入口会把 (mlo,mhi)
// **静默 clamp** 到子帧行数以内 ⇒ 宽度表少扫几行，而这块表会把"扫短了的值"存进一个写着
// 完整 mhi 的键里，从此长期端出一份与键不符的宽度。§13 对"窗口外读"选的是同一条口径。
func (cw *tableColsWidthCache) get(sub, orig *data.Frame, cols []int, base, mlo, mhi, capW int) []int {
	win := sub.NumRows()
	if mlo < 0 || mhi > win {
		panic("tableColsWidthCache: 测宽窗口 [mlo,mhi) 越出窗口子帧行数 ⇒ 键会盖住一张被 clamp 截短的宽度表")
	}
	if cw.match(orig, cols, base, win, mlo, mhi, capW) {
		cw.hits++
		out := make([]int, len(cw.val))
		copy(out, cw.val)
		return out
	}
	nat := naturalWidthsCached(sub, mlo, mhi, capW, nil)
	cw.f, cw.rows, cw.ncols = orig, orig.NumRows(), orig.NumCols()
	cw.keyCols = append(cw.keyCols[:0], cols...) // 常驻两块切片：换窗口不再多分配
	cw.val = append(cw.val[:0], nat...)
	cw.base, cw.win, cw.mlo, cw.mhi, cw.capW = base, win, mlo, mhi, capW
	cw.valid = true
	cw.builds++
	cw.computed += (mhi - mlo) * len(cols)
	return nat
}

// naturalWidthsFor 是 Render 那三个测宽调用点唯一的出口，分流条件与改前
// `if len(o.TableCols) == 0 { wc = &tv.widths }` **同一个式子**：
//   - 非限定列 ⇒ naturalWidthsCached(sub, mlo, mhi, capW, wc)，那条道路径一字没动；
//   - 限定列 ⇒ 上面那块按窗口坐标建键的表（wc 在这一支本来是 nil，传不传都不参与）。
func (tv *TableView) naturalWidthsFor(sub, orig *data.Frame, cols []int, base, mlo, mhi, capW int, wc *widthCache) []int {
	if len(cols) == 0 {
		return naturalWidthsCached(sub, mlo, mhi, capW, wc)
	}
	return tv.tcWidths.get(sub, orig, cols, base, mlo, mhi, capW)
}

// autoExpand reports whether the view should start in expanded mode: compact
// fitting (fitted) would shrink some column below ~60% of its natural width
// (nat), or below 5 cells when its natural width exceeds 8.
func autoExpand(nat, fitted []int) bool {
	for i := range nat {
		if fitted[i]*10 < nat[i]*6 {
			return true
		}
		if nat[i] > 8 && fitted[i] < 5 {
			return true
		}
	}
	return false
}

// fitWidths 是 L3 TUI 绑定的薄转发：宽度收敛是纯函数，属于渲染映射，
// 不再在 product 内重复实现（bindings/README-layer.md）。
func fitWidths(nat []int, avail int) []int { return tui.FitWidths(nat, avail) }

// visibleColumns 同样是纯渲染计算，转发到 L3 TUI 绑定。
func visibleColumns(nat []int, colOff, avail int) (cols, widths []int) {
	return tui.VisibleColumns(nat, colOff, avail)
}

// scrollColIntoView returns the new colOff such that column cursor is fully
// visible in a window of avail cells.
func scrollColIntoView(nat []int, colOff, cursor, avail int) int {
	if cursor < colOff {
		return cursor
	}
	// Advance colOff until [colOff..cursor] fits.
	for off := colOff; off <= cursor; off++ {
		w := 0
		for c := off; c <= cursor; c++ {
			if c > off {
				w++
			}
			w += nat[c]
		}
		if w <= avail || off == cursor {
			return off
		}
	}
	return cursor
}

// --- small helpers ----------------------------------------------------------

func padCell(s string, w int) string { return padCellOpts(s, w, false) }

// 单元格/行/左填充与区间收敛都是纯展示逻辑，转发到 L3 TUI 绑定。
func padCellOpts(s string, w int, noEllipsis bool) string { return tui.PadCell(s, w, noEllipsis) }

func padLine(s string, w int) string { return tui.PadLine(s, w) }

func padLeft(s string, w int) string { return tui.PadLeft(s, w) }

func clamp(v, lo, hi int) int { return tui.Clamp(v, lo, hi) }

// tableColsSubFrame builds a lightweight frame containing only the columns
// at the given indices. Used by Render when RenderOpts.TableCols is set.
func tableColsSubFrame(f *data.Frame, cols []int) *data.Frame {
	names := make([]string, len(cols))
	for i, c := range cols {
		if c < f.NumCols() {
			names[i] = f.Columns[c].Name
		}
	}
	out := data.New(names...)
	for i, c := range cols {
		if c < f.NumCols() {
			out.Columns[i].Type = f.Columns[c].Type
		}
	}
	for r := 0; r < f.NumRows(); r++ {
		row := make([]any, len(cols))
		for i, c := range cols {
			if c < f.NumCols() {
				row[i] = f.Cell(r, c)
			}
		}
		out.AppendRow(row)
	}
	return out
}

// tableColsSubFrameWindow 是 tableColsSubFrame 的**行窗口**版本（第八轮②段，报告 §13）：
// 只拷父帧的 [base, base+limit) 这几行，列选取与列序与全行版**逐字相同**。
//
// "行窗口 == 全量子帧的行前缀"这条等式**不写进代码**——它由 tableview_subframe13_test.go
// 的 TestSubFrame13WindowIsRowPrefixOfFull 独立钉住（列名/列类型/每一行每一格，含列下标
// 越界那一格的名字与类型），而不是靠这里去调全行版。
//
// 窗口外（或越界的列内行）的读**必须 panic**，这是 fail-loud，不许兜底：Cells 的长度恰好是
// win，拿绝对行号来读就是 index out of range。
func tableColsSubFrameWindow(f *data.Frame, cols []int, base, limit int) *data.Frame {
	names := make([]string, len(cols))
	for i, c := range cols {
		if c < f.NumCols() {
			names[i] = f.Columns[c].Name
		}
	}
	out := data.New(names...)
	for i, c := range cols {
		if c < f.NumCols() {
			out.Columns[i].Type = f.Columns[c].Type
		}
	}
	start, length := windowRowBounds(f.NumRows(), base, limit)
	// 预留 cap==length ⇒ AppendRow 一路不 realloc。
	out.PreallocRows(length)
	for r := start; r < start+length; r++ {
		row := make([]any, len(cols))
		for i, c := range cols {
			if c < f.NumCols() {
				row[i] = f.Cell(r, c)
			}
		}
		out.AppendRow(row)
	}
	return out
}

// windowRowBounds 是 (base, limit) → 合法窗口坐标的那一步钳位：base 进 [0, rows]，
// limit 进 [0, rows-base]。base 不钳 ⇒ 后面 `Cells[r]` 直接 index out of range；
// limit 只按 rows-base 钳 ⇒ 越界列在 AppendRow 里少给一行 ⇒ 静默错数据。两者都不许省。
func windowRowBounds(rows, base, limit int) (int, int) {
	if base < 0 {
		base = 0
	}
	if base > rows {
		base = rows
	}
	if limit < 0 {
		limit = 0
	}
	if limit > rows-base {
		limit = rows - base
	}
	return base, limit
}
