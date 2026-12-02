package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/shubhxho/sheaf/internal/db"
)

const sqlRowLimit = 10000

type sqlPane struct {
	editor      textarea.Model
	focusEditor bool
	res         *db.Result
	grid        grid
	err         error
	info        string
	running     bool
	histIdx     int
	draft       string
	width       int
	height      int
	ran         int
}

type sqlDoneMsg struct {
	text string
	res  *db.Result
	err  error
	dur  time.Duration
	n    int
	ddl  bool
}

func newSQLPane() sqlPane {
	ta := textarea.New()
	ta.Placeholder = "SELECT * FROM …"
	ta.ShowLineNumbers = true
	ta.Prompt = " "
	ta.CharLimit = 0
	ta.MaxHeight = 0
	ta.KeyMap.LineNext = key.NewBinding(key.WithKeys("down"))
	ta.KeyMap.LinePrevious = key.NewBinding(key.WithKeys("up"))
	focused := textarea.Style{
		Base:             lipgloss.NewStyle(),
		CursorLine:       lipgloss.NewStyle().Background(cSurface),
		CursorLineNumber: lipgloss.NewStyle().Foreground(cPeach).Background(cSurface),
		LineNumber:       lipgloss.NewStyle().Foreground(cLine),
		EndOfBuffer:      lipgloss.NewStyle().Foreground(cLine),
		Placeholder:      lipgloss.NewStyle().Foreground(cMuted),
		Prompt:           lipgloss.NewStyle().Foreground(cPeach),
		Text:             lipgloss.NewStyle().Foreground(cText),
	}
	ta.FocusedStyle = focused
	blurred := focused
	blurred.CursorLine = lipgloss.NewStyle()
	blurred.CursorLineNumber = lipgloss.NewStyle().Foreground(cLine)
	ta.BlurredStyle = blurred
	ta.Cursor.Style = lipgloss.NewStyle().Foreground(cPink)
	return sqlPane{editor: ta, histIdx: -1}
}

func (p *sqlPane) editorHeight() int { return max(3, p.height*2/5-2) }

func (p *sqlPane) resize(w, h int) {
	p.width, p.height = w, h
	p.editor.SetWidth(w - 2)
	p.editor.SetHeight(p.editorHeight())
	p.grid.width = w
	p.grid.height = max(4, h-p.editorHeight()-3)
	if p.res != nil {
		p.grid.clamp(p.src())
	}
}

func (p *sqlPane) focus(editor bool) tea.Cmd {
	p.focusEditor = editor
	if editor {
		return p.editor.Focus()
	}
	p.editor.Blur()
	return nil
}

type resultSource struct{ res *db.Result }

func (r resultSource) rowCount() int {
	if r.res == nil {
		return 0
	}
	return len(r.res.Rows)
}
func (r resultSource) cell(row, col int) (db.Value, cellMark) { return r.res.Rows[row][col], markNone }
func (r resultSource) rowMark(int) cellMark                   { return markNone }
func (r resultSource) rowLabel(row int) string                { return itoa(int64(row + 1)) }

func (p *sqlPane) src() resultSource { return resultSource{p.res} }

func (p *sqlPane) done(msg sqlDoneMsg) {
	p.running = false
	p.err = msg.err
	if msg.err != nil {
		p.info = ""
		return
	}
	dur := msg.dur.Round(time.Millisecond)
	if dur == 0 {
		dur = msg.dur.Round(time.Microsecond)
	}
	stmts := ""
	if msg.n > 1 {
		stmts = fmt.Sprintf(" · %d statements", msg.n)
	}
	if msg.res.IsQuery {
		p.res = msg.res
		p.grid = grid{width: p.grid.width, height: p.grid.height}
		for i, c := range msg.res.Columns {
			typ := ""
			if i < len(msg.res.Types) {
				typ = strings.ToLower(msg.res.Types[i])
			}
			p.grid.cols = append(p.grid.cols, gridCol{name: c, typ: typ, kind: guessKind(typ, msg.res, i)})
		}
		p.grid.autosize(msg.res.Rows[:min(len(msg.res.Rows), 200)])
		n := int64(len(msg.res.Rows))
		p.info = fmt.Sprintf("%s %s in %s%s", humanCount(n), plural(n, "row", "rows"), dur, stmts)
		if n >= sqlRowLimit {
			p.info += fmt.Sprintf(" (stopped at %s)", humanCount(sqlRowLimit))
		}
		p.focus(false)
	} else {
		p.info = fmt.Sprintf("✓ %s %s affected in %s%s", humanCount(msg.res.Affected), plural(msg.res.Affected, "row", "rows"), dur, stmts)
	}
	p.ran++
}

// guessKind uses the driver type name, falling back to sniffing values
// (SQLite expressions often report no type).
func guessKind(typ string, res *db.Result, col int) db.Kind {
	if typ != "" {
		return db.KindOf(typ)
	}
	numeric := 0
	for i, r := range res.Rows {
		if i > 50 {
			break
		}
		v := r[col]
		if v.Null {
			continue
		}
		if _, ok := parseNumber(v.Text); !ok {
			return db.KindText
		}
		numeric++
	}
	if numeric > 0 {
		return db.KindFloat
	}
	return db.KindText
}

func parseNumber(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f, err == nil
}

func (p *sqlPane) status() string {
	switch {
	case p.running:
		return "running…"
	case p.err != nil:
		return "error"
	case p.info != "":
		return p.info
	}
	return "ctrl+r to run"
}

func (p *sqlPane) currentValue() (db.Value, bool) {
	if p.res == nil || len(p.res.Rows) == 0 {
		return db.Value{}, false
	}
	return p.res.Rows[p.grid.row][p.grid.col], true
}

func (p *sqlPane) currentRow() ([]string, []db.Kind, db.Row, bool) {
	if p.res == nil || len(p.res.Rows) == 0 {
		return nil, nil, nil, false
	}
	kinds := make([]db.Kind, len(p.grid.cols))
	for i, c := range p.grid.cols {
		kinds[i] = c.kind
	}
	return p.res.Columns, kinds, p.res.Rows[p.grid.row], true
}

func (p *sqlPane) view(st *styles, d *db.DB, w, h int) string {
	title := st.paneTitle
	if p.focusEditor {
		title = st.paneTitleFocused.Foreground(cPeach)
	}
	head := title.Render(" QUERY") + st.helpDesc.Render("  "+d.Dialect.Name())
	var editor string
	if p.focusEditor {
		editor = p.editor.View()
	} else {
		// Show the query with syntax colours when not typing.
		lines := strings.Split(p.editor.Value(), "\n")
		var out []string
		for i := 0; i < p.editorHeight(); i++ {
			if i < len(lines) {
				out = append(out, st.headerType.Foreground(cLine).Render(fitRight(itoa(int64(i+1)), 3))+"  "+highlightSQL(st, lines[i]))
			} else {
				out = append(out, st.grid.Render("  ~"))
			}
		}
		if p.editor.Value() == "" {
			out[0] = st.grid.Render("  1  ") + st.helpDesc.Render("press i to write a query")
		}
		editor = strings.Join(out, "\n")
	}
	// Clamp every editor line before joining: JoinVertical pads to the widest
	// line, and one long query line would otherwise ellipsise the whole pane.
	el := strings.Split(editor, "\n")
	for i := range el {
		el[i] = fitANSI(el[i], w)
	}
	editor = strings.Join(el, "\n")
	sepTitle := st.paneTitle
	if !p.focusEditor {
		sepTitle = st.paneTitleFocused
	}
	resLabel := " RESULTS "
	sep := sepTitle.Render(resLabel) + st.grid.Render(strings.Repeat("─", max(0, w-len(resLabel)-len(p.status())-3))) + " " + st.helpDesc.Render(p.status()) + " "
	var body string
	switch {
	case p.running:
		body = lipgloss.Place(w, p.grid.height, lipgloss.Center, lipgloss.Center, st.modalDim.Render("running…"))
	case p.err != nil:
		msg := lipgloss.NewStyle().Width(w - 4).Render(st.msgError.Render("✗ ") + st.cell.Render(p.err.Error()))
		body = lipgloss.NewStyle().Padding(1, 2).Render(msg)
	case p.res != nil:
		body = p.grid.render(p.src(), st, !p.focusEditor, false)
	case p.info != "":
		body = lipgloss.Place(w, p.grid.height, lipgloss.Center, lipgloss.Center, st.msgOK.Render(p.info))
	default:
		body = lipgloss.Place(w, p.grid.height, lipgloss.Center, lipgloss.Center,
			st.modalDim.Render("Write a query above and press ctrl+r.\nResults show up here; your queries are saved to history."))
	}
	out := lipgloss.JoinVertical(lipgloss.Left, fitANSI(head, w), editor, "", fitANSI(sep, w), body)
	lines := strings.Split(out, "\n")
	for len(lines) < h {
		lines = append(lines, "")
	}
	for i := range lines {
		lines[i] = fitANSI(lines[i], w)
	}
	return strings.Join(lines[:h], "\n")
}

func (m *Model) runSQL() tea.Cmd {
	text := strings.TrimSpace(m.sql.editor.Value())
	stmts := splitStatements(text)
	if len(stmts) == 0 {
		return m.flash(msgInfo, "nothing to run")
	}
	m.sql.running = true
	m.busy++
	d := m.d
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		start := time.Now()
		var res *db.Result
		ddl := false
		for _, s := range stmts {
			var err error
			res, err = d.Query(ctx, s, sqlRowLimit)
			if err != nil {
				if len(stmts) > 1 {
					err = fmt.Errorf("%w\n\nin: %s", err, oneLine(s))
				}
				return sqlDoneMsg{text: text, err: err}
			}
			switch strings.ToLower(strings.Fields(s)[0]) {
			case "create", "drop", "alter":
				ddl = true
			}
		}
		return sqlDoneMsg{text: text, res: res, dur: time.Since(start), n: len(stmts), ddl: ddl}
	}
}

func (m *Model) sqlEditorKey(msg tea.KeyMsg) tea.Cmd {
	p := &m.sql
	switch msg.String() {
	case "ctrl+r", "f5", "ctrl+e":
		return m.runSQL()
	case "esc":
		return p.focus(false)
	case "ctrl+l":
		p.editor.SetValue("")
		return nil
	case "ctrl+f":
		return m.openHistory()
	case "ctrl+p", "ctrl+n":
		items := m.opt.History.Items
		if len(items) == 0 {
			return m.flash(msgInfo, "history is empty")
		}
		if p.histIdx == -1 {
			p.draft = p.editor.Value()
			p.histIdx = len(items)
		}
		if msg.String() == "ctrl+p" {
			p.histIdx = max(0, p.histIdx-1)
		} else {
			p.histIdx++
		}
		if p.histIdx >= len(items) {
			p.histIdx = -1
			p.editor.SetValue(p.draft)
			return nil
		}
		p.editor.SetValue(items[p.histIdx])
		return m.flash(msgInfo, "history %d/%d", p.histIdx+1, len(items))
	case "tab":
		p.editor.InsertString("  ")
		return nil
	}
	var cmd tea.Cmd
	p.editor, cmd = p.editor.Update(msg)
	return cmd
}

func (m *Model) sqlResultKey(msg tea.KeyMsg) tea.Cmd {
	p := &m.sql
	k := msg.String()
	switch k {
	case "i", "a", "e":
		return p.focus(true)
	case "ctrl+r", "f5":
		return m.runSQL()
	case "ctrl+f":
		return m.openHistory()
	}
	if p.res == nil {
		if k == "enter" {
			return p.focus(true)
		}
		return nil
	}
	g := &p.grid
	src := p.src()
	page := g.bodyHeight()
	switch k {
	case "j", "down":
		g.row++
	case "k", "up":
		if g.row == 0 {
			return p.focus(true)
		}
		g.row--
	case "h", "left":
		g.col--
	case "l", "right":
		g.col++
	case "0", "home":
		g.col = 0
	case "$", "end":
		g.col = len(g.cols) - 1
	case "g":
		g.row = 0
	case "G":
		g.row = src.rowCount() - 1
	case "ctrl+d", "pgdown":
		g.row += page / 2
	case "ctrl+u", "pgup":
		g.row -= page / 2
	case ">", "+":
		g.cols[g.col].width = min(g.cols[g.col].width+4, 120)
	case "<", "-":
		g.cols[g.col].width = max(g.cols[g.col].width-4, 3)
	case "enter", " ":
		return m.openDetail()
	case "y":
		return m.copyCell()
	case "Y":
		return m.copyRow()
	case "E":
		return m.startCommand("export csv results.csv")
	}
	g.clamp(src)
	return nil
}
