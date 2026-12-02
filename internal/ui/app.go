// Package ui is the terminal interface of sheaf, built on Bubble Tea.
package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/shubhxho/sheaf/internal/config"
	"github.com/shubhxho/sheaf/internal/db"
)

type tabKind int

const (
	tabData tabKind = iota
	tabStructure
	tabSQL
)

type focusKind int

const (
	focusSidebar focusKind = iota
	focusMain
)

type modalKind int

const (
	modalNone modalKind = iota
	modalDetail
	modalRelated
	modalCommit
	modalHelp
	modalHistory
	modalQuit
	modalDiscard
)

type msgKind int

const (
	msgInfo msgKind = iota
	msgOK
	msgErr
)

// Options configures the UI.
type Options struct {
	DB          *db.DB // nil shows the connection picker
	Connections []config.Connection
	ReadOnly    bool
	PageSize    int
	History     *config.History
	Table       string // table to open first
}

type undoEntry struct {
	id   string
	prev *staging
}

// Model is the root Bubble Tea model.
type Model struct {
	opt   Options
	d     *db.DB
	st    styles
	w, h  int
	tab   tabKind
	focus focusKind

	side     sidebar
	showSide bool

	cur    *browser
	back   []*browser
	stages map[string]*staging
	undo   []undoEntry

	editing  bool
	edit     textinput.Model
	editRow  int
	editCol  int
	editNext int // 0 stay, 1 right, -1 left after commit

	filtering bool
	filterIn  textinput.Model

	commanding bool
	cmdIn      textinput.Model

	pending string // multi-key sequence like "g" or "d"
	count   string // numeric prefix

	structVP   viewport.Model
	structFor  string
	structRefs []db.ForeignKey

	sql sqlPane

	modal   modalKind
	detail  detailState
	related relatedState
	commit  commitState
	hist    historyPicker

	msg     string
	msgKind msgKind
	msgID   int

	spin    spinner.Model
	busy    int
	connect connectState
}

// New builds the model.
func New(opt Options) *Model {
	if opt.PageSize <= 0 {
		opt.PageSize = 200
	}
	if opt.History == nil {
		opt.History = &config.History{}
	}
	m := &Model{opt: opt, d: opt.DB, st: newStyles(), side: newSidebar(), showSide: true, stages: map[string]*staging{}, focus: focusSidebar}
	m.edit = newInput("", "")
	m.filterIn = newInput("filter › ", "column op value   e.g. total > 100, email ~ gmail, notes is null")
	m.filterIn.ShowSuggestions = true
	m.cmdIn = newInput(":", "")
	m.spin = spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(lipgloss.NewStyle().Foreground(cPink)))
	m.sql = newSQLPane()
	m.connect = newConnectState(opt.Connections)
	return m
}

func newInput(prompt, placeholder string) textinput.Model {
	ti := textinput.New()
	ti.Prompt = prompt
	ti.Placeholder = placeholder
	ti.PromptStyle = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	ti.TextStyle = lipgloss.NewStyle().Foreground(cBright)
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(cMuted)
	ti.CompletionStyle = lipgloss.NewStyle().Foreground(cMuted)
	ti.Cursor.Style = lipgloss.NewStyle().Foreground(cPink)
	return ti
}

// Messages.
type (
	tablesMsg struct {
		tables []db.Table
		err    error
	}
	openedMsg struct {
		info     *db.TableInfo
		filters  []db.Filter
		focusCol string
		push     bool
		err      error
	}
	committedMsg struct {
		n   int
		err error
	}
	refsMsg struct {
		id   string
		refs []db.ForeignKey
		err  error
	}
	exportedMsg struct {
		path string
		n    int
		err  error
	}
	connectedMsg struct {
		d   *db.DB
		err error
	}
	clearMsg struct{ id int }
)

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spin.Tick, textinput.Blink}
	if m.d != nil {
		cmds = append(cmds, m.loadTables())
	}
	return tea.Batch(cmds...)
}

func (m *Model) loadTables() tea.Cmd {
	d := m.d
	m.busy++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		t, err := d.Tables(ctx)
		return tablesMsg{t, err}
	}
}

func (m *Model) openTable(t db.Table, filters []db.Filter, focusCol string, push bool) tea.Cmd {
	d := m.d
	m.busy++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		info, err := d.Describe(ctx, t)
		return openedMsg{info: info, filters: filters, focusCol: focusCol, push: push, err: err}
	}
}

func (m *Model) flash(kind msgKind, format string, args ...any) tea.Cmd {
	m.msg = fmt.Sprintf(format, args...)
	m.msgKind = kind
	m.msgID++
	id := m.msgID
	d := 4 * time.Second
	if kind == msgErr {
		d = 8 * time.Second
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return clearMsg{id} })
}

func (m *Model) stageFor(t db.Table) *staging {
	s, ok := m.stages[t.ID()]
	if !ok {
		s = newStaging(t)
		m.stages[t.ID()] = s
	}
	return s
}

func (m *Model) pendingCount() int {
	n := 0
	for _, s := range m.stages {
		n += s.count()
	}
	return n
}

// Layout.
func (m *Model) sideWidth() int {
	if !m.showSide {
		return 0
	}
	w := 30
	if m.w < 90 {
		w = 24
	}
	if m.w < 60 {
		return 0
	}
	return w
}

func (m *Model) mainWidth() int { return m.w - m.sideWidth() }
func (m *Model) bodyHeight() int {
	return max(3, m.h-3)
}

func (m *Model) layout() {
	m.side.width = m.sideWidth()
	m.side.height = m.bodyHeight()
	mw := m.mainWidth()
	if m.cur != nil {
		m.cur.grid.width = mw
		m.cur.grid.height = max(4, m.bodyHeight()-2)
		m.cur.grid.clamp(m.cur)
	}
	m.structVP.Width = mw
	m.structVP.Height = m.bodyHeight()
	m.sql.resize(mw, m.bodyHeight())
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.layout()
		return m, m.ensure()
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case clearMsg:
		if msg.id == m.msgID {
			m.msg = ""
		}
		return m, nil
	case connectedMsg:
		m.connect.busy = false
		if msg.err != nil {
			m.connect.err = msg.err.Error()
			return m, nil
		}
		m.d = msg.d
		return m, m.loadTables()
	case tablesMsg:
		m.busy--
		if msg.err != nil {
			return m, m.flash(msgErr, "listing tables: %v", msg.err)
		}
		m.side.setTables(msg.tables)
		if m.cur == nil {
			want := m.opt.Table
			for _, t := range msg.tables {
				if want == "" || strings.EqualFold(t.Name, want) || strings.EqualFold(t.ID(), want) {
					m.side.selectID(t.ID())
					m.focus = focusMain
					if want == "" {
						m.focus = focusSidebar
					}
					return m, m.openTable(t, nil, "", false)
				}
			}
			if want != "" {
				return m, m.flash(msgErr, "no table named %q", want)
			}
		} else {
			m.side.active = m.cur.id()
		}
		return m, nil
	case openedMsg:
		m.busy--
		if msg.err != nil {
			return m, m.flash(msgErr, "%v", msg.err)
		}
		if msg.push && m.cur != nil {
			m.back = append(m.back, m.cur)
			if len(m.back) > 50 {
				m.back = m.back[1:]
			}
		}
		b := newBrowser(msg.info, m.stageFor(msg.info.Table), m.opt.PageSize)
		b.filters = msg.filters
		b.focusCol = msg.focusCol
		b.reset()
		m.cur = b
		m.side.active = b.id()
		m.side.selectID(b.id())
		m.structFor = ""
		m.layout()
		if m.tab == tabStructure {
			return m, tea.Batch(m.ensure(), m.loadStructure())
		}
		return m, m.ensure()
	case pageMsg:
		if m.cur != nil && m.cur.id() == msg.id {
			m.cur.onPage(msg)
			if msg.err != nil {
				return m, m.flash(msgErr, "%v", msg.err)
			}
			m.cur.grid.clamp(m.cur)
			return m, m.ensure()
		}
		return m, nil
	case countMsg:
		if m.cur != nil && m.cur.id() == msg.id {
			m.cur.onCount(msg)
			m.cur.grid.clamp(m.cur)
			return m, m.ensure()
		}
		return m, nil
	case committedMsg:
		m.commit.busy = false
		if msg.err != nil {
			m.commit.err = msg.err.Error()
			return m, nil
		}
		m.modal = modalNone
		m.stages = map[string]*staging{}
		m.undo = nil
		cmds := []tea.Cmd{m.flash(msgOK, "✓ saved %d %s", msg.n, plural(int64(msg.n), "change", "changes")), m.loadTables()}
		if m.cur != nil {
			m.cur.stage = m.stageFor(m.cur.table)
			m.cur.reset()
			cmds = append(cmds, m.ensure())
		}
		for _, b := range m.back {
			b.stage = m.stageFor(b.table)
			b.reset()
		}
		return m, tea.Batch(cmds...)
	case refsMsg:
		m.busy--
		if msg.err == nil && m.cur != nil && m.cur.id() == msg.id {
			m.structRefs = msg.refs
			m.structFor = msg.id
			m.structVP.SetContent(renderStructure(&m.st, m.cur.info, m.structRefs, m.mainWidth()))
		}
		return m, nil
	case relatedMsg:
		m.busy--
		if msg.err != nil {
			m.modal = modalNone
			return m, m.flash(msgErr, "%v", msg.err)
		}
		m.related.items = msg.items
		m.related.loading = false
		return m, nil
	case sqlDoneMsg:
		m.busy--
		m.sql.done(msg)
		if msg.err == nil {
			m.opt.History.Add(msg.text)
			m.sql.histIdx = -1
			if msg.ddl {
				m.d.Forget()
				return m, m.loadTables()
			}
		}
		return m, nil
	case exportedMsg:
		m.busy--
		if msg.err != nil {
			return m, m.flash(msgErr, "export failed: %v", msg.err)
		}
		return m, m.flash(msgOK, "✓ exported %s %s to %s", humanCount(int64(msg.n)), plural(int64(msg.n), "row", "rows"), msg.path)
	case tea.MouseMsg:
		return m, m.mouse(msg)
	case tea.KeyMsg:
		if m.d == nil {
			return m, m.connectKey(msg)
		}
		// Fast typing can deliver several runes in one message; in normal
		// mode each one is its own command.
		if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 && !msg.Paste && !m.typing() {
			var cmds []tea.Cmd
			for _, r := range msg.Runes {
				cmds = append(cmds, m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}))
			}
			return m, tea.Batch(append(cmds, m.ensure())...)
		}
		cmd := m.key(msg)
		return m, tea.Batch(cmd, m.ensure())
	}
	// Forward blink and other messages to whatever input is focused.
	return m, m.forward(msg)
}

// typing reports whether a text input has the keyboard.
func (m *Model) typing() bool {
	return m.editing || m.filtering || m.commanding || m.side.searching || m.modal == modalHistory ||
		(m.tab == tabSQL && m.sql.focusEditor && m.modal == modalNone)
}

func (m *Model) forward(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch {
	case m.d == nil:
		m.connect.input, cmd = m.connect.input.Update(msg)
	case m.editing:
		m.edit, cmd = m.edit.Update(msg)
	case m.filtering:
		m.filterIn, cmd = m.filterIn.Update(msg)
	case m.commanding:
		m.cmdIn, cmd = m.cmdIn.Update(msg)
	case m.side.searching:
		m.side.search, cmd = m.side.search.Update(msg)
	case m.modal == modalHistory:
		m.hist.input, cmd = m.hist.input.Update(msg)
	case m.tab == tabSQL && m.sql.focusEditor:
		m.sql.editor, cmd = m.sql.editor.Update(msg)
	}
	return cmd
}

func (m *Model) ensure() tea.Cmd {
	if m.cur == nil || m.d == nil || m.tab != tabData {
		return nil
	}
	return m.cur.ensure(m.d)
}

func (m *Model) loadStructure() tea.Cmd {
	if m.cur == nil {
		return nil
	}
	m.structVP.SetContent(renderStructure(&m.st, m.cur.info, nil, m.mainWidth()))
	m.structVP.GotoTop()
	d, t, id := m.d, m.cur.table, m.cur.id()
	m.busy++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		refs, err := d.Referencing(ctx, t)
		return refsMsg{id: id, refs: refs, err: err}
	}
}

func (m *Model) setTab(t tabKind) tea.Cmd {
	m.tab = t
	m.pending, m.count = "", ""
	switch t {
	case tabStructure:
		if m.cur != nil && m.structFor != m.cur.id() {
			return m.loadStructure()
		}
	case tabSQL:
		m.focus = focusMain
		if m.sql.editor.Value() == "" && m.cur != nil {
			m.sql.editor.SetValue(fmt.Sprintf("SELECT *\nFROM %s\nLIMIT 100;", m.d.QualifiedName(m.cur.table)))
		}
		if m.sql.res == nil {
			return m.sql.focus(true)
		}
	}
	return nil
}

// ---------- View ----------

// View implements tea.Model.
func (m *Model) View() string {
	if m.w == 0 {
		return ""
	}
	if m.d == nil {
		return m.connectView()
	}
	top := m.topBar()
	var body string
	mainW := m.mainWidth()
	var main string
	switch m.tab {
	case tabData:
		main = m.dataView(mainW)
	case tabStructure:
		main = m.structureView(mainW)
	case tabSQL:
		main = m.sql.view(&m.st, m.d, mainW, m.bodyHeight())
	}
	if sw := m.sideWidth(); sw > 0 {
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.side.render(&m.st, m.focus == focusSidebar), main)
	} else {
		body = main
	}
	view := lipgloss.JoinVertical(lipgloss.Left, top, body, m.statusBar(), m.helpBar())
	if m.modal != modalNone {
		view = overlay(view, m.modalView(), m.w, m.h)
	}
	return view
}

func (m *Model) topBar() string {
	logo := m.st.logo.Render("❖ sheaf")
	tabs := []string{"Data", "Structure", "SQL"}
	var parts []string
	for i, t := range tabs {
		label := fmt.Sprintf("%d %s", i+1, t)
		if tabKind(i) == m.tab {
			parts = append(parts, m.st.tabActive.Render(label))
		} else {
			parts = append(parts, m.st.tab.Render(label))
		}
	}
	left := logo + " " + strings.Join(parts, "")
	right := m.st.topInfo.Render(m.d.Label + " ")
	if m.d.ReadOnly {
		right = m.st.pillRO.Render("READ-ONLY") + " " + right
	}
	gap := max(1, m.w-lipgloss.Width(left)-lipgloss.Width(right))
	return fitANSI(left+strings.Repeat(" ", gap)+right, m.w)
}

func (m *Model) dataView(w int) string {
	h := m.bodyHeight()
	if m.cur == nil {
		msg := "pick a table on the left"
		if len(m.side.tables) == 0 && m.busy == 0 {
			msg = "this database has no tables yet. Try the SQL tab (3)."
		}
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.st.modalDim.Render(msg))
	}
	b := m.cur
	return lipgloss.JoinVertical(lipgloss.Left, m.cellBar(w), m.chipBar(w), b.grid.render(b, &m.st, m.focus == focusMain, m.editing))
}

// cellBar is the formula-bar style line above the grid: it shows the full
// value of the active cell, and turns into the editor in insert mode.
func (m *Model) cellBar(w int) string {
	b := m.cur
	if len(b.grid.cols) == 0 {
		return ""
	}
	c := b.grid.cols[b.grid.col]
	ref := m.st.chipLabel.Render(" "+b.table.Name+".") + m.st.header.Render(c.name) + " "
	if m.editing {
		m.edit.Width = max(10, w-lipgloss.Width(ref)-6)
		return fitANSI(m.st.modeInsert.Render("✎")+ref+m.edit.View(), w)
	}
	v, mark := b.value(b.grid.row, b.grid.col)
	var val string
	switch {
	case mark == markLoading || b.rowCount() == 0:
		val = ""
	case mark == markDefault:
		val = m.st.defaultVal.Render("DEFAULT")
	default:
		t, s, _ := formatCell(&m.st, c.kind, v)
		val = s.Render(t)
	}
	return fitANSI(m.st.chipLabel.Render("›")+ref+val, w)
}

func (m *Model) chipBar(w int) string {
	b := m.cur
	if m.filtering {
		m.filterIn.Width = w - 12
		return fitANSI(m.filterIn.View(), w)
	}
	var chips []string
	for _, f := range b.filters {
		chips = append(chips, m.st.chip.Render("▾ "+f.String()))
	}
	for _, s := range b.sort {
		arrow := "▲"
		if s.Desc {
			arrow = "▼"
		}
		chips = append(chips, m.st.sortChip.Render(arrow+" "+s.Column))
	}
	left := strings.Join(chips, " ")
	if left == "" {
		left = m.st.helpDesc.Render(" f filter · s sort · = match cell")
	} else {
		left = " " + left
	}
	var right string
	total := b.rowCount() - len(b.stage.inserts)
	switch {
	case b.err != nil:
		right = m.st.msgError.Render(oneLine(b.err.Error()))
	case !b.counted:
		right = m.st.helpDesc.Render("counting…")
	default:
		from, to := b.grid.visibleRows(b)
		right = m.st.helpDesc.Render(fmt.Sprintf("%s %s", humanCount(int64(total)), plural(int64(total), "row", "rows")))
		if total > 0 {
			right = m.st.helpDesc.Render(fmt.Sprintf("%s–%s of ", humanCount(int64(max(1, from-len(b.stage.inserts)+1))), humanCount(int64(max(0, to-len(b.stage.inserts)))))) + right
		}
	}
	if !b.editable() && b.table.Kind == "table" {
		right = m.st.timeVal.Render("no primary key · read only ") + right
	}
	right += " "
	gap := max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
	return fitANSI(left+strings.Repeat(" ", gap)+right, w)
}

func (m *Model) structureView(w int) string {
	if m.cur == nil {
		return lipgloss.Place(w, m.bodyHeight(), lipgloss.Center, lipgloss.Center, m.st.modalDim.Render("pick a table"))
	}
	lines := strings.Split(m.structVP.View(), "\n")
	for i := range lines {
		lines[i] = fitANSI(lines[i], w)
	}
	for len(lines) < m.bodyHeight() {
		lines = append(lines, strings.Repeat(" ", w))
	}
	return strings.Join(lines[:m.bodyHeight()], "\n")
}

func (m *Model) mode() (string, lipgloss.Style) {
	switch {
	case m.editing:
		return "INSERT", m.st.modeInsert
	case m.filtering:
		return "FILTER", m.st.modeFilter
	case m.commanding:
		return "COMMAND", m.st.modeCmd
	case m.side.searching:
		return "SEARCH", m.st.modeFilter
	case m.tab == tabSQL && m.sql.focusEditor:
		return "SQL", m.st.modeSQL
	}
	return "NORMAL", m.st.modeNormal
}

func (m *Model) statusBar() string {
	label, style := m.mode()
	left := style.Render(label)
	var mid string
	switch {
	case m.tab == tabSQL:
		mid = " " + m.sql.status()
	case m.cur != nil && m.focus == focusMain && m.tab == tabData:
		b := m.cur
		pos := ""
		if n := b.rowCount(); n > 0 {
			pos = fmt.Sprintf("row %s/%s", b.rowLabel(b.grid.row), humanCount(int64(n-len(b.stage.inserts))))
		}
		if len(b.grid.cols) > 0 {
			c := b.grid.cols[b.grid.col]
			pos += fmt.Sprintf(" · col %d/%d %s", b.grid.col+1, len(b.grid.cols), c.name)
		}
		mid = " " + b.table.ID() + "  " + pos
	case m.cur != nil:
		mid = " " + m.cur.table.ID()
	}
	if m.pending != "" || m.count != "" {
		mid += "  " + m.count + m.pending
	}
	var right []string
	if m.busy > 0 || (m.cur != nil && m.cur.loading() && m.tab == tabData) || m.sql.running {
		right = append(right, m.spin.View())
	}
	if n := m.pendingCount(); n > 0 {
		right = append(right, m.st.pillWarn.Render(fmt.Sprintf("● %d pending", n)))
	}
	if len(m.back) > 0 {
		right = append(right, m.st.statusDim.Render(fmt.Sprintf("⟲ %d", len(m.back))))
	}
	r := strings.Join(right, m.st.statusBar.Render(" "))
	midW := max(0, m.w-lipgloss.Width(left)-lipgloss.Width(r))
	return left + m.st.statusText.Render(fit(oneLine(mid), midW)) + r
}

type hint struct{ k, d string }

func (m *Model) hints() []hint {
	switch {
	case m.editing:
		return []hint{{"enter", "stage"}, {"tab", "next cell"}, {"esc", "cancel"}, {"ctrl+n", "NULL"}, {"ctrl+d", "DEFAULT"}}
	case m.filtering:
		return []hint{{"tab", "complete"}, {"enter", "apply"}, {"esc", "cancel"}}
	case m.side.searching:
		return []hint{{"enter", "open"}, {"↑↓", "move"}, {"esc", "done"}}
	case m.focus == focusSidebar:
		return []hint{{"j/k", "move"}, {"enter", "open"}, {"/", "search"}, {"tab", "grid"}, {"1-3", "tabs"}, {"?", "help"}, {"q", "quit"}}
	case m.tab == tabSQL && m.sql.focusEditor:
		return []hint{{"ctrl+r", "run"}, {"ctrl+p/n", "history"}, {"ctrl+f", "find in history"}, {"esc", "results"}}
	case m.tab == tabSQL:
		return []hint{{"i", "edit query"}, {"enter", "row"}, {"y/Y", "copy cell/row"}, {"E", "export"}, {"?", "help"}}
	case m.tab == tabStructure:
		return []hint{{"j/k", "scroll"}, {"1", "data"}, {"3", "sql"}, {"?", "help"}}
	}
	h := []hint{{"i", "edit"}, {"o", "add row"}, {"dd", "delete"}, {"f", "filter"}, {"s", "sort"}, {"]", "follow FK"}, {"r", "related"}, {"enter", "row"}}
	if m.pendingCount() > 0 {
		h = append([]hint{{"ctrl+s", "save"}, {"u", "undo"}}, h...)
	}
	return append(h, hint{"?", "help"})
}

func (m *Model) helpBar() string {
	if m.commanding {
		m.cmdIn.Width = m.w - 3
		return fitANSI(m.cmdIn.View(), m.w)
	}
	if m.msg != "" {
		s := m.st.msgInfo
		switch m.msgKind {
		case msgErr:
			s = m.st.msgError
		case msgOK:
			s = m.st.msgOK
		}
		return fitANSI(" "+s.Render(oneLine(m.msg)), m.w)
	}
	var parts []string
	for _, h := range m.hints() {
		parts = append(parts, m.st.helpKey.Render(h.k)+" "+m.st.helpDesc.Render(h.d))
	}
	return fitANSI(" "+strings.Join(parts, m.st.helpSep.Render(" • ")), m.w)
}

// sortedStageIDs returns table ids with pending changes, current table first.
func (m *Model) sortedStageIDs() []string {
	var ids []string
	for id, s := range m.stages {
		if s.count() > 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}
