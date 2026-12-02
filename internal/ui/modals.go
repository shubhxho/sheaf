package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sahilm/fuzzy"
	"github.com/shubhxho/sheaf/internal/db"
)

// ---------- row detail ----------

type detailField struct {
	name string
	typ  string
	kind db.Kind
	val  db.Value
	mark cellMark
	fk   string
}

type detailState struct {
	title   string
	fields  []detailField
	cursor  int
	offset  int
	fromSQL bool
	row     int
}

func (m *Model) openDetail() tea.Cmd {
	var ds detailState
	if m.tab == tabSQL {
		cols, kinds, row, ok := m.sql.currentRow()
		if !ok {
			return nil
		}
		ds = detailState{title: fmt.Sprintf("Result row %d", m.sql.grid.row+1), fromSQL: true, cursor: m.sql.grid.col}
		for i, c := range cols {
			typ := ""
			if i < len(m.sql.res.Types) {
				typ = strings.ToLower(m.sql.res.Types[i])
			}
			ds.fields = append(ds.fields, detailField{name: c, typ: typ, kind: kinds[i], val: row[i]})
		}
	} else {
		b := m.cur
		if b == nil || b.rowCount() == 0 {
			return nil
		}
		ds = detailState{title: fmt.Sprintf("%s · row %s", b.table.Name, b.rowLabel(b.grid.row)), cursor: b.grid.col, row: b.grid.row}
		for i, c := range b.grid.cols {
			v, mark := b.value(b.grid.row, i)
			if mark == markLoading {
				return nil
			}
			f := detailField{name: c.name, typ: c.typ, kind: c.kind, val: v, mark: mark}
			if fk, ok := b.info.ForeignKeyFor(c.name); ok {
				f.fk = fk.RefTable.Name + "." + fk.RefColumns[0]
			}
			ds.fields = append(ds.fields, f)
		}
	}
	m.detail = ds
	m.modal = modalDetail
	return nil
}

func (m *Model) modalSize() (int, int) {
	return min(m.w-4, 110), max(6, m.h-4)
}

// detailLines renders all fields; it returns lines and the first line of each field.
func (m *Model) detailLines(width int) ([]string, []int) {
	ds := &m.detail
	nameW := 8
	for _, f := range ds.fields {
		nameW = max(nameW, min(24, len(f.name)))
	}
	valW := max(10, width-nameW-4)
	var lines []string
	starts := make([]int, len(ds.fields))
	for i, f := range ds.fields {
		starts[i] = len(lines)
		var body []string
		switch {
		case f.mark == markDefault:
			body = []string{m.st.defaultVal.Render("DEFAULT")}
		case f.val.Null:
			body = []string{m.st.null.Render("NULL")}
		default:
			if pj, ok := prettyJSON(&m.st, f.val.Text); ok {
				body = strings.Split(pj, "\n")
			} else {
				t, s, _ := formatCell(&m.st, f.kind, db.Text(f.val.Text))
				if f.kind == db.KindText {
					t = f.val.Text
				}
				wrapped := lipgloss.NewStyle().Width(valW).Render(t)
				for _, l := range strings.Split(wrapped, "\n") {
					body = append(body, s.Render(strings.TrimRight(l, " ")))
				}
			}
		}
		switch f.mark {
		case markEdited:
			body[0] += "  " + m.st.edited.Render(" edited ")
		case markInserted, markDefault:
			body[0] += "  " + m.st.inserted.Render(" new ")
		case markDeleted:
			body[0] += "  " + m.st.deleted.UnsetStrikethrough().Render(" deleted ")
		}
		if f.fk != "" {
			body[0] += "  " + m.st.uuidVal.Render("↗ "+f.fk)
		}
		gutter := "  "
		ns := m.st.modalDim
		if i == ds.cursor {
			gutter = m.st.sideMatch.Render("▌ ")
			ns = m.st.header
		}
		for j, l := range body {
			name := strings.Repeat(" ", nameW)
			if j == 0 {
				name = fitRight(f.name, nameW)
			}
			g := "  "
			if i == ds.cursor {
				g = gutter
			}
			lines = append(lines, g+ns.Render(name)+"  "+l)
		}
		if j := len(body); j == 1 && f.typ != "" {
			lines[len(lines)-1] = fitANSI(lines[len(lines)-1], width-len(shortType(f.typ))-1) + " " + m.st.headerType.Render(shortType(f.typ))
		}
	}
	return lines, starts
}

func (m *Model) detailView() string {
	w, h := m.modalSize()
	inner := w - 4
	lines, starts := m.detailLines(inner)
	bodyH := min(h-4, len(lines))
	ds := &m.detail
	// Keep the selected field on screen.
	start := starts[min(ds.cursor, len(starts)-1)]
	end := len(lines)
	if ds.cursor+1 < len(starts) {
		end = starts[ds.cursor+1]
	}
	if start < ds.offset {
		ds.offset = start
	}
	if end > ds.offset+bodyH {
		ds.offset = min(start, end-bodyH)
	}
	ds.offset = max(0, min(ds.offset, max(0, len(lines)-bodyH)))
	view := lines[ds.offset:min(len(lines), ds.offset+bodyH)]
	for i := range view {
		view[i] = fitANSI(view[i], inner)
	}
	for len(view) < bodyH {
		view = append(view, strings.Repeat(" ", inner))
	}
	title := m.st.modalTitle.Render(ds.title)
	help := "j/k field · y copy value · Y copy row · esc close"
	if !ds.fromSQL {
		help = "j/k field · e edit · ] follow FK · y copy · Y copy row · esc close"
	}
	foot := m.st.modalDim.Render(help)
	return m.st.modal.Width(w - 2).Render(lipgloss.JoinVertical(lipgloss.Left, title, "", strings.Join(view, "\n"), foot))
}

func (m *Model) detailKey(msg tea.KeyMsg) tea.Cmd {
	ds := &m.detail
	switch msg.String() {
	case "esc", "q", "enter", " ":
		m.modal = modalNone
	case "j", "down", "tab":
		ds.cursor = min(ds.cursor+1, len(ds.fields)-1)
	case "k", "up", "shift+tab":
		ds.cursor = max(ds.cursor-1, 0)
	case "g", "home":
		ds.cursor = 0
	case "G", "end":
		ds.cursor = len(ds.fields) - 1
	case "y":
		f := ds.fields[ds.cursor]
		text := f.val.Text
		if f.val.Null {
			text = "NULL"
		}
		return m.copy(text, f.name)
	case "Y":
		if ds.fromSQL {
			return m.copyRow()
		}
		return m.copyRow()
	case "e", "i":
		if ds.fromSQL {
			return nil
		}
		m.modal = modalNone
		m.cur.grid.col = ds.cursor
		m.cur.grid.clamp(m.cur)
		return m.startEdit(false)
	case "]", "f":
		if ds.fromSQL {
			return nil
		}
		return m.followFKFor(ds.fields[ds.cursor].name, ds.row)
	}
	return nil
}

// ---------- related rows ----------

type relatedItem struct {
	fk      db.ForeignKey
	filters []db.Filter
	count   int64
	err     error
}

type relatedState struct {
	items   []relatedItem
	cursor  int
	loading bool
	title   string
}

type relatedMsg struct {
	items []relatedItem
	err   error
}

func (m *Model) openRelated() tea.Cmd {
	b := m.cur
	if b == nil || b.insertIndex(b.grid.row) >= 0 {
		return nil
	}
	row, ok := b.dbRow(b.grid.row)
	if !ok {
		return nil
	}
	m.related = relatedState{loading: true, title: fmt.Sprintf("Rows pointing at %s %s", b.table.Name, b.rowLabel(b.grid.row))}
	m.modal = modalRelated
	d, t, info := m.d, b.table, b.info
	m.busy++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		refs, err := d.Referencing(ctx, t)
		if err != nil {
			return relatedMsg{err: err}
		}
		var items []relatedItem
		for _, fk := range refs {
			it := relatedItem{fk: fk}
			skip := false
			for i, rc := range fk.RefColumns {
				ci := info.ColumnIndex(rc)
				if ci < 0 || row[ci].Null {
					skip = true
					break
				}
				it.filters = append(it.filters, db.Filter{Column: fk.Columns[i], Op: db.OpEq, Value: row[ci].Text})
			}
			if skip {
				continue
			}
			if ti, err := d.Describe(ctx, fk.Table); err == nil {
				it.count, it.err = d.Count(ctx, ti, it.filters)
			} else {
				it.err = err
			}
			items = append(items, it)
		}
		return relatedMsg{items: items}
	}
}

func (m *Model) relatedView() string {
	w, _ := m.modalSize()
	w = min(w, 72)
	rs := &m.related
	var lines []string
	if rs.loading {
		lines = append(lines, m.spin.View()+" looking for references…")
	} else if len(rs.items) == 0 {
		lines = append(lines, m.st.modalDim.Render("No foreign keys point at this table."))
	}
	for i, it := range rs.items {
		cnt := humanCount(it.count) + " " + plural(it.count, "row", "rows")
		if it.err != nil {
			cnt = "error"
		}
		label := it.fk.Table.Name + "." + strings.Join(it.fk.Columns, ",")
		cs := m.st.number
		if it.count == 0 {
			cs = m.st.modalDim
		}
		line := fit(label, w-20) + cs.Render(fitRight(cnt, 14))
		if i == rs.cursor {
			line = m.st.sideItemCursor.Render(" ▸ "+fit(label, w-20)) + m.st.sideItemCursor.Render(fitRight(cnt, 14)+" ")
		} else {
			line = "   " + line
		}
		lines = append(lines, line)
	}
	foot := m.st.modalDim.Render("enter open · j/k move · esc close")
	return m.st.modal.Width(w).Render(lipgloss.JoinVertical(lipgloss.Left, m.st.modalTitle.Render(rs.title), "", strings.Join(lines, "\n"), "", foot))
}

func (m *Model) relatedKey(msg tea.KeyMsg) tea.Cmd {
	rs := &m.related
	switch msg.String() {
	case "esc", "q", "r":
		m.modal = modalNone
	case "j", "down":
		rs.cursor = min(rs.cursor+1, max(0, len(rs.items)-1))
	case "k", "up":
		rs.cursor = max(rs.cursor-1, 0)
	case "enter", "l":
		if rs.cursor < len(rs.items) {
			it := rs.items[rs.cursor]
			m.modal = modalNone
			return m.openTable(it.fk.Table, it.filters, it.fk.Columns[0], true)
		}
	}
	return nil
}

// ---------- commit review ----------

type commitState struct {
	busy   bool
	err    string
	offset int
}

func (m *Model) commitView() string {
	w, h := m.modalSize()
	inner := w - 4
	var lines []string
	n := m.pendingCount()
	for _, id := range m.sortedStageIDs() {
		s := m.stages[id]
		ti, err := m.d.Describe(context.Background(), s.table)
		if err != nil {
			continue
		}
		lines = append(lines, m.st.header.Render(id)+m.st.modalDim.Render(fmt.Sprintf("  %d %s", s.count(), plural(int64(s.count()), "change", "changes"))))
		for _, c := range s.changes() {
			var badge string
			switch c.Kind {
			case db.Update:
				badge = m.st.edited.Render(" UPDATE ")
			case db.Insert:
				badge = m.st.inserted.Render(" INSERT ")
			case db.Delete:
				badge = m.st.deleted.UnsetStrikethrough().Render(" DELETE ")
			}
			sqlText := m.d.Preview(ti, c)
			wrapped := lipgloss.NewStyle().Width(inner - 10).Render(sqlText)
			for j, l := range strings.Split(wrapped, "\n") {
				prefix := "         "
				if j == 0 {
					prefix = badge + " "
				}
				lines = append(lines, prefix+highlightSQL(&m.st, strings.TrimRight(l, " ")))
			}
		}
		lines = append(lines, "")
	}
	bodyH := h - 7
	cs := &m.commit
	cs.offset = max(0, min(cs.offset, len(lines)-bodyH))
	view := lines[cs.offset:min(len(lines), cs.offset+bodyH)]
	title := m.st.modalTitle.Render(fmt.Sprintf("Review %d %s", n, plural(int64(n), "change", "changes"))) +
		m.st.modalDim.Render("  all of them run in one transaction")
	var foot string
	switch {
	case cs.busy:
		foot = m.spin.View() + " saving…"
	case cs.err != "":
		foot = m.st.msgError.Render("✗ "+cs.err) + "\n" + m.st.modalDim.Render("nothing was saved · esc back · enter retry")
	default:
		foot = m.st.helpKey.Render("enter") + m.st.modalDim.Render(" commit · ") + m.st.helpKey.Render("esc") + m.st.modalDim.Render(" keep editing · j/k scroll")
	}
	foot = lipgloss.NewStyle().Width(inner).Render(foot)
	return m.st.modal.Width(w - 2).Render(lipgloss.JoinVertical(lipgloss.Left, title, "", strings.Join(view, "\n"), "", foot))
}

func (m *Model) commitKey(msg tea.KeyMsg) tea.Cmd {
	if m.commit.busy {
		return nil
	}
	switch msg.String() {
	case "esc", "q":
		m.modal = modalNone
	case "enter", "y":
		m.commit.err = ""
		return m.applyChanges()
	case "j", "down":
		m.commit.offset++
	case "k", "up":
		m.commit.offset = max(0, m.commit.offset-1)
	}
	return nil
}

// ---------- help ----------

var helpSections = []struct {
	title string
	keys  [][2]string
}{
	{"Move", [][2]string{
		{"h j k l / arrows", "move the cell cursor"},
		{"gg  G  5G", "first, last, or row 5"},
		{"0  $", "first or last column"},
		{"ctrl+d  ctrl+u", "half page down / up"},
		{"H  M  L", "top, middle, bottom of screen"},
		{"tab", "switch between tables and grid"},
		{"/", "find a table"},
		{"1  2  3", "Data, Structure, SQL"},
		{"ctrl+b", "hide or show the sidebar"},
	}},
	{"Edit (staged until you save)", [][2]string{
		{"i  e", "edit cell"},
		{"c", "clear and edit cell"},
		{"x", "set cell to NULL"},
		{"o", "add a row"},
		{"dd", "mark row for deletion (again to unmark)"},
		{"u  U", "undo last change, discard all"},
		{"ctrl+s  :w", "review and commit everything"},
		{"in editor: tab", "stage and edit the next cell"},
		{"in editor: ctrl+n / ctrl+d", "NULL / DEFAULT"},
	}},
	{"Look around", [][2]string{
		{"enter", "row detail with pretty JSON"},
		{"f  F", "add a filter, clear filters"},
		{"=  !", "only / except rows with this value"},
		{"s  S", "sort by column (asc, desc, off), clear"},
		{"]  gf", "follow foreign key"},
		{"[  ctrl+o", "go back"},
		{"r", "rows in other tables pointing here"},
		{"<  >", "narrow or widen column"},
		{"R", "reload"},
	}},
	{"Copy & export", [][2]string{
		{"y  Y", "copy cell, copy row as JSON"},
		{"E", "export table (or results) to a file"},
		{":export json out.json", "export with the current filters"},
	}},
	{"SQL tab", [][2]string{
		{"ctrl+r  F5", "run (all statements; last result shown)"},
		{"ctrl+p  ctrl+n", "previous / next query from history"},
		{"ctrl+f", "search history"},
		{"ctrl+l", "clear the editor"},
		{"esc  i", "leave / re-enter the editor"},
	}},
	{"Commands", [][2]string{
		{":w  :q  :q!", "save, quit, quit without saving"},
		{":e table", "open a table"},
		{":filter expr  :sort col desc", "same as f and s"},
		{":discard  :reload", ""},
	}},
}

func (m *Model) helpView() string {
	w, h := m.modalSize()
	colW := (w - 6) / 2
	var cols [2][]string
	for i, sec := range helpSections {
		c := 0
		if i >= 3 {
			c = 1
		}
		cols[c] = append(cols[c], m.st.modalTitle.Render(sec.title))
		for _, kv := range sec.keys {
			kw := min(22, colW/2)
			cols[c] = append(cols[c], m.st.helpKey.Render(fit(kv[0], kw))+" "+m.st.helpDesc.Render(fit(kv[1], colW-kw-1)))
		}
		cols[c] = append(cols[c], "")
	}
	left := strings.Join(cols[0], "\n")
	right := strings.Join(cols[1], "\n")
	body := lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(colW).Render(left), "  ", lipgloss.NewStyle().Width(colW).Render(right))
	lines := strings.Split(body, "\n")
	if len(lines) > h-4 {
		lines = lines[:h-4]
	}
	return m.st.modal.Width(w - 2).Render(strings.Join(lines, "\n") + "\n" + m.st.modalDim.Render("esc to close"))
}

// ---------- history picker ----------

type historyPicker struct {
	input   textinput.Model
	matches []fuzzy.Match
	items   []string
	cursor  int
}

func (m *Model) openHistory() tea.Cmd {
	items := make([]string, 0, len(m.opt.History.Items))
	for i := len(m.opt.History.Items) - 1; i >= 0; i-- {
		items = append(items, m.opt.History.Items[i])
	}
	in := newInput("history › ", "type to search")
	m.hist = historyPicker{input: in, items: items}
	m.filterHistory()
	m.modal = modalHistory
	return m.hist.input.Focus()
}

func (m *Model) filterHistory() {
	h := &m.hist
	q := h.input.Value()
	h.matches = h.matches[:0]
	if q == "" {
		for i, it := range h.items {
			h.matches = append(h.matches, fuzzy.Match{Str: it, Index: i})
		}
	} else {
		flat := make([]string, len(h.items))
		for i, it := range h.items {
			flat[i] = oneLine(it)
		}
		h.matches = fuzzy.Find(q, flat)
	}
	h.cursor = min(h.cursor, max(0, len(h.matches)-1))
}

func (m *Model) historyView() string {
	w, h := m.modalSize()
	inner := w - 4
	hs := &m.hist
	hs.input.Width = inner - 12
	lines := []string{hs.input.View(), ""}
	maxRows := h - 6
	start := max(0, hs.cursor-maxRows+1)
	for i := start; i < len(hs.matches) && len(lines) < maxRows+2; i++ {
		text := oneLine(hs.items[hs.matches[i].Index])
		if i == hs.cursor {
			lines = append(lines, m.st.sideItemCursor.Render(fit(" ▸ "+text, inner)))
		} else {
			lines = append(lines, "   "+highlightSQL(&m.st, fit(text, inner-3)))
		}
	}
	if len(hs.items) == 0 {
		lines = append(lines, m.st.modalDim.Render("   no queries yet"))
	}
	return m.st.modal.Width(w - 2).Render(lipgloss.JoinVertical(lipgloss.Left, m.st.modalTitle.Render("Query history"), "", strings.Join(lines, "\n"), "", m.st.modalDim.Render("enter load · ↑↓ move · esc close")))
}

func (m *Model) historyKey(msg tea.KeyMsg) tea.Cmd {
	hs := &m.hist
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		return m.sql.focus(true)
	case "enter":
		if hs.cursor < len(hs.matches) {
			m.sql.editor.SetValue(hs.items[hs.matches[hs.cursor].Index])
		}
		m.modal = modalNone
		return m.sql.focus(true)
	case "down", "ctrl+n", "ctrl+j":
		hs.cursor = min(hs.cursor+1, max(0, len(hs.matches)-1))
		return nil
	case "up", "ctrl+p", "ctrl+k":
		hs.cursor = max(0, hs.cursor-1)
		return nil
	}
	var cmd tea.Cmd
	hs.input, cmd = hs.input.Update(msg)
	m.filterHistory()
	return cmd
}

// ---------- confirm dialogs ----------

func (m *Model) confirmView(title, body string) string {
	return m.st.modal.BorderForeground(cYellow).Width(54).Render(lipgloss.JoinVertical(lipgloss.Left,
		m.st.modalTitle.Foreground(cYellow).Render(title), "", body, "",
		m.st.helpKey.Render("y")+m.st.modalDim.Render(" yes · ")+m.st.helpKey.Render("n")+m.st.modalDim.Render(" no")))
}

func (m *Model) modalView() string {
	switch m.modal {
	case modalDetail:
		return m.detailView()
	case modalRelated:
		return m.relatedView()
	case modalCommit:
		return m.commitView()
	case modalHelp:
		return m.helpView()
	case modalHistory:
		return m.historyView()
	case modalQuit:
		n := m.pendingCount()
		return m.confirmView("Unsaved changes", fmt.Sprintf("You have %d staged %s. Quit and throw them away?", n, plural(int64(n), "change", "changes")))
	case modalDiscard:
		n := m.pendingCount()
		return m.confirmView("Discard changes", fmt.Sprintf("Throw away all %d staged %s?", n, plural(int64(n), "change", "changes")))
	}
	return ""
}

func (m *Model) modalKey(msg tea.KeyMsg) tea.Cmd {
	switch m.modal {
	case modalDetail:
		return m.detailKey(msg)
	case modalRelated:
		return m.relatedKey(msg)
	case modalCommit:
		return m.commitKey(msg)
	case modalHistory:
		return m.historyKey(msg)
	case modalHelp:
		switch msg.String() {
		case "esc", "q", "?", "enter":
			m.modal = modalNone
		}
	case modalQuit, modalDiscard:
		switch msg.String() {
		case "y", "Y":
			if m.modal == modalQuit {
				return tea.Quit
			}
			m.modal = modalNone
			return m.discardAll()
		case "n", "N", "esc", "q":
			m.modal = modalNone
		}
	}
	return nil
}
