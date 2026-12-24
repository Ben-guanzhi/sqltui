// Package popup contains the modal overlays that plug into the app via the
// ui.Factories registry.
package popup

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sahilm/fuzzy"

	"github.com/LinPr/sqltui/internal/theme"
	"github.com/LinPr/sqltui/internal/ui"
)

// Command describes one palette entry. The table is exported so the help
// overlay can render the full command reference.
type Command struct {
	Name        string   // canonical name dispatched in ui.RunCommandMsg
	Aliases     []string // alternative spellings accepted in the palette
	Description string
}

// Commands is the palette command table, in display order.
var Commands = []Command{
	{Name: "query", Aliases: []string{"q"}, Description: "full SQL editor with completion"},
	{Name: "select", Aliases: []string{"s"}, Description: "inline SELECT column list"},
	{Name: "filter", Aliases: []string{"f"}, Description: "inline WHERE clause"},
	{Name: "order", Aliases: []string{"o", "sort"}, Description: "inline ORDER BY clause"},
	{Name: "search", Aliases: nil, Description: "exact text search"},
	{Name: "fuzzysearch", Aliases: nil, Description: "fuzzy text search"},
	{Name: "schema", Aliases: nil, Description: "browse loaded tables / schemas"},
	{Name: "info", Aliases: nil, Description: "table info and column stats"},
	{Name: "export", Aliases: nil, Description: "export current frame to a file"},
	{Name: "import", Aliases: nil, Description: "import a data file as a new tab"},
	{Name: "cast", Aliases: nil, Description: "cast a column to another type"},
	{Name: "register", Aliases: nil, Description: "register current frame as a SQL table"},
	{Name: "histogram", Aliases: nil, Description: "build a histogram of a column"},
	{Name: "scatterplot", Aliases: nil, Description: "build a scatter plot of two columns"},
	{Name: "edit", Aliases: nil, Description: "edit frame in $EDITOR, reimport on save"},
	{Name: "theme", Aliases: []string{"themeselector"}, Description: "theme selector with live preview"},
	{Name: "toggleborders", Aliases: nil, Description: "toggle table borders"},
	{Name: "togglerownumbers", Aliases: nil, Description: "toggle row-number gutter"},
	{Name: "reset", Aliases: nil, Description: "reset current tab to its base frame"},
	{Name: "reloadconfig", Aliases: nil, Description: "reload configuration from disk"},
	{Name: "help", Aliases: nil, Description: "show help overlay"},
	{Name: "tabs", Aliases: nil, Description: "open the tab switcher"},
	{Name: "goto", Aliases: nil, Description: "jump to a row number"},
	{Name: "quit", Aliases: nil, Description: "quit the application"},
}

func registerPalette() {
	ui.Factories["palette"] = func(ctx ui.AppContext, arg string) (ui.Overlay, error) {
		return newPalette(arg), nil
	}
}

// RegisterCommand wires one palette-visible command into both registries at
// once: the ui.Factories dispatch map and the palette Commands table (added
// idempotently by name). Use it instead of a raw Factories assignment plus a
// separate Commands append, so dispatch and the palette entry cannot drift.
func RegisterCommand(c Command, f func(ctx ui.AppContext, arg string) (ui.Overlay, error)) {
	ui.Factories[c.Name] = f
	registerPaletteOnly(c)
}

// registerPaletteOnly lists a palette-visible command whose dispatch is
// registered separately (the confirm overlays register their Factories entry
// right beside this call). It exists so the Commands table has exactly one
// append site: the corpus cache keys on len(Commands) and relies on every
// append being duplicate-free and nothing ever shrinking the table.
func registerPaletteOnly(c Command) {
	for _, x := range Commands {
		if x.Name == c.Name {
			return
		}
	}
	Commands = append(Commands, c)
}

// paletteEntry is one fuzzy-matchable string mapped back to its command.
type paletteEntry struct {
	text string
	cmd  int // index into Commands
}

// corpusCache memoizes buildPaletteCorpus between keystrokes: the corpus is a
// pure function of the Commands table, whose only append site is
// registerPaletteOnly (RegisterCommand's palette half, idempotent by name) — so
// len(Commands) is a complete version key. First keystroke pays the build;
// later ones reuse the slice. A shrinking table is impossible (nothing
// unregisters or edits an entry), so a length key cannot serve a stale corpus.
var corpusCache = struct {
	n     int
	ready bool
	es    []paletteEntry
}{n: -1}

// buildPaletteCorpus lists every registered name and alias once, memoized on
// the Commands length (K-3). Rebuilt lazily rather than frozen in a
// package-level var: dbmode registers "connect"/"opentable" at RUNTIME
// (dbmode.Run, after all package init), and a var initializer snapshot
// predating those left the palette unable to fuzzy-find them even though help
// listed them. Memoization preserves that lazy semantics — the cache is empty
// until the first use after each registration, and RegisterCommand's
// idempotency means a no-op register never invalidates.
func buildPaletteCorpus() []paletteEntry {
	if corpusCache.ready && corpusCache.n == len(Commands) {
		return corpusCache.es
	}
	es := make([]paletteEntry, 0, len(Commands))
	for i, c := range Commands {
		es = append(es, paletteEntry{text: c.Name, cmd: i})
		for _, a := range c.Aliases {
			es = append(es, paletteEntry{text: a, cmd: i})
		}
	}
	corpusCache = struct {
		n     int
		ready bool
		es    []paletteEntry
	}{n: len(Commands), ready: true, es: es}
	return es
}

// paletteSource adapts the corpus to the fuzzy matcher.
type paletteSource struct{ entries []paletteEntry }

func (s paletteSource) String(i int) string { return s.entries[i].text }
func (s paletteSource) Len() int            { return len(s.entries) }

// paletteResolve maps an exactly-typed name or alias (case-insensitive) to
// its canonical command name.
func paletteResolve(token string) (string, bool) {
	token = strings.ToLower(strings.TrimSpace(token))
	if token == "" {
		return "", false
	}
	for _, e := range buildPaletteCorpus() {
		if e.text == token {
			return Commands[e.cmd].Name, true
		}
	}
	return "", false
}

// paletteFilter returns the indices of Commands matching pattern, best match
// first. An empty pattern lists every command in table order.
func paletteFilter(pattern string) []int {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		all := make([]int, len(Commands))
		for i := range all {
			all[i] = i
		}
		return all
	}
	corpus := buildPaletteCorpus()
	matches := fuzzy.FindFrom(pattern, paletteSource{corpus})
	seen := make(map[int]bool, len(matches))
	var out []int
	for _, m := range matches {
		ci := corpus[m.Index].cmd
		if !seen[ci] {
			seen[ci] = true
			out = append(out, ci)
		}
	}
	return out
}

// palette is the command palette overlay: an input line plus a fuzzy-filtered
// command list.
type palette struct {
	input    ui.LineInput
	filtered []int // indices into Commands
	sel      int   // selection within filtered
	offset   int   // list scroll offset
}

func newPalette(prefill string) *palette {
	p := &palette{input: ui.NewLineInput(prefill)}
	p.input.Placeholder = "type a command"
	p.refilter()
	return p
}

func (p *palette) refilter() {
	// Filter on the command token only, so "filter age > 30" keeps the
	// filter command highlighted while the argument is typed.
	token := p.input.String()
	if i := strings.IndexByte(token, ' '); i >= 0 {
		token = token[:i]
	}
	p.filtered = paletteFilter(token)
	p.sel = 0
	p.offset = 0
}

// dispatchTarget computes what pressing enter would run: the resolved first
// token (with the remainder as the argument) or the current list selection.
func (p *palette) dispatchTarget() (name, arg string, ok bool) {
	text := p.input.String()
	token, rest := text, ""
	if i := strings.IndexByte(text, ' '); i >= 0 {
		token, rest = text[:i], strings.TrimSpace(text[i+1:])
	}
	if n, found := paletteResolve(token); found {
		return n, rest, true
	}
	if len(p.filtered) > 0 {
		return Commands[p.filtered[p.sel]].Name, rest, true
	}
	if strings.TrimSpace(token) != "" {
		// Let the app report the unknown command.
		return strings.TrimSpace(token), rest, true
	}
	return "", "", false
}

// paletteDispatch closes the palette, then delivers the command. Sequence
// (not Batch) so the palette is popped before any follow-up overlay opens.
func paletteDispatch(name, arg string) tea.Cmd {
	return tea.Sequence(ui.CloseOverlay, func() tea.Msg {
		return ui.RunCommandMsg{Name: name, Arg: arg}
	})
}

// insertText inserts printable input at the cursor. Typing a space right
// after a single-letter alias ("q", "s", "f", "o") hands off to the inline
// prompt immediately for a fluid feel; the returned command is non-nil in
// that case.
func (p *palette) insertText(text string) tea.Cmd {
	if text == " " && p.input.Cursor() == p.input.Len() {
		if tok := p.input.String(); len([]rune(tok)) == 1 {
			if name, ok := paletteResolve(tok); ok {
				return paletteDispatch(name, "")
			}
		}
	}
	p.input.Insert(text)
	p.refilter()
	return nil
}

// paste inserts pasted text at the cursor, flattened to a single line. It
// deliberately bypasses insertText's alias-space dispatch: a paste is one
// edit, never an implicit enter.
func (p *palette) paste(content string) {
	if !p.input.Paste(content) {
		return
	}
	p.refilter()
}

func (p *palette) Update(msg tea.Msg) (ui.Overlay, tea.Cmd) {
	if pm, ok := msg.(tea.PasteMsg); ok {
		p.paste(pm.Content)
		return p, nil
	}
	key, isKey := msg.(tea.KeyPressMsg)
	if !isKey {
		return p, nil
	}
	switch key.String() {
	case "esc", "ctrl+c":
		return p, ui.CloseOverlay
	case "enter":
		if name, arg, ok := p.dispatchTarget(); ok {
			return p, paletteDispatch(name, arg)
		}
		return p, ui.CloseOverlay
	case "up", "ctrl+p":
		if p.sel > 0 {
			p.sel--
		}
		return p, nil
	case "down", "ctrl+n":
		if p.sel < len(p.filtered)-1 {
			p.sel++
		}
		return p, nil
	case "backspace":
		if p.input.Backspace() {
			p.refilter()
		}
		return p, nil
	case "delete":
		if p.input.Delete() {
			p.refilter()
		}
		return p, nil
	case "left":
		p.input.Left()
		return p, nil
	case "right":
		p.input.Right()
		return p, nil
	case "home", "ctrl+a":
		p.input.Home()
		return p, nil
	case "end", "ctrl+e":
		p.input.End()
		return p, nil
	case "ctrl+u":
		p.input.CtrlU()
		p.refilter()
		return p, nil
	}
	if key.Text != "" {
		return p, p.insertText(key.Text)
	}
	return p, nil
}

func (p *palette) View(width, height int, th *theme.Theme) string {
	w := paletteClamp(width-4, 24, 70)
	inner := w - 2

	// Input line with a block cursor (placeholder shows while empty).
	var in strings.Builder
	in.WriteString(th.Subtle.Render(" > "))
	in.WriteString(p.input.Render(th))

	// Visible list window.
	listH := paletteClamp(height-8, 3, 12)
	if listH > len(p.filtered) {
		listH = len(p.filtered)
	}
	if p.sel < p.offset {
		p.offset = p.sel
	}
	if listH > 0 && p.sel >= p.offset+listH {
		p.offset = p.sel - listH + 1
	}
	if p.offset > len(p.filtered)-listH {
		p.offset = paletteMax(0, len(p.filtered)-listH)
	}

	lines := []string{in.String()}
	if len(p.filtered) == 0 {
		lines = append(lines, th.Placeholder.Render(" no matching command"))
	}
	nameW := 20
	for i := p.offset; i < p.offset+listH; i++ {
		c := Commands[p.filtered[i]]
		label := c.Name
		if len(c.Aliases) > 0 {
			label += " (" + strings.Join(c.Aliases, ", ") + ")"
		}
		label = ansi.Truncate(label, nameW, "…")
		pad := strings.Repeat(" ", paletteMax(0, nameW-ansi.StringWidth(label)))
		if i == p.sel {
			row := " " + label + pad + " " + c.Description
			if extra := inner - ansi.StringWidth(row); extra > 0 {
				row += strings.Repeat(" ", extra)
			}
			lines = append(lines, th.ListSelected.Render(ansi.Truncate(row, inner, "…")))
		} else {
			lines = append(lines, th.ListItem.Render(" "+label+pad+" ")+th.Subtle.Render(c.Description))
		}
	}
	lines = append(lines, th.Placeholder.Render(" enter run · esc close"))

	return ui.Box("commands", strings.Join(lines, "\n"), w, th)
}

func paletteClamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func paletteMax(a, b int) int {
	if a > b {
		return a
	}
	return b
}
