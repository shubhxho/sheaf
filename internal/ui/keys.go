package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/shubhxho/sheaf/internal/db"
)

func (m *Model) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		if m.pendingCount() > 0 && m.modal != modalQuit {
			m.modal = modalQuit
			return nil
		}
		return tea.Quit
	}
	switch {
	case m.modal != modalNone:
		return m.modalKey(msg)
	case m.editing:
		return m.editKey(msg)
	case m.filtering:
		return m.filterKey(msg)
	case m.commanding:
		return m.commandKey(msg)
	case m.side.searching:
		return m.searchKey(msg)
	}

	if m.tab == tabSQL && m.sql.focusEditor {
		return m.sqlEditorKey(msg)
	}

	// Global keys in normal mode.
	switch k {
	case "?":
		m.modal = modalHelp
		return nil
	case ":":
		return m.startCommand("")
	case "q":
		return m.quit()
	case "1":
		if m.count == "" {
			return m.setTab(tabData)
		}
	case "2":
		if m.count == "" {
			return m.setTab(tabStructure)
		}
	case "3":
		if m.count == "" {
			return m.setTab(tabSQL)
		}
	case "tab":
		if m.sideWidth() > 0 {
			if m.focus == focusSidebar {
				m.focus = focusMain
			} else {
				m.focus = focusSidebar
			}
		}
		return nil
	case "ctrl+b":
		m.showSide = !m.showSide
		if !m.showSide {
			m.focus = focusMain
		}
		m.layout()
		return nil
	case "/":
		m.showSide = true
		m.layout()
		m.focus = focusSidebar
		m.side.searching = true
		return m.side.search.Focus()
	case "ctrl+s":
		return m.reviewChanges()
	}

	if m.focus == focusSidebar {
		return m.sidebarKey(msg)
	}
	switch m.tab {
	case tabData:
		return m.dataKey(msg)
	case tabStructure:
		switch k {
		case "j", "down":
			m.structVP.ScrollDown(1)
		case "k", "up":
			m.structVP.ScrollUp(1)
		case "ctrl+d", "pgdown", " ":
			m.structVP.HalfPageDown()
		case "ctrl+u", "pgup":
			m.structVP.HalfPageUp()
		case "g", "home":
			m.structVP.GotoTop()
		case "G", "end":
			m.structVP.GotoBottom()
		}
	case tabSQL:
		return m.sqlResultKey(msg)
	}
	return nil
}

func (m *Model) quit() tea.Cmd {
	if m.pendingCount() > 0 {
		m.modal = modalQuit
		return nil
	}
	return tea.Quit
}

func (m *Model) sidebarKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "j", "down":
		m.side.move(1)
	case "k", "up":
		m.side.move(-1)
	case "g", "home":
		m.side.cursor = 0
	case "G", "end":
		m.side.cursor = max(0, len(m.side.entries)-1)
	case "ctrl+d", "pgdown":
		m.side.move(m.side.height / 2)
	case "ctrl+u", "pgup":
		m.side.move(-m.side.height / 2)
	case "enter", "l", "right":
		return m.openSelected()
	case "esc":
		if m.side.search.Value() != "" {
			m.side.search.SetValue("")
			m.side.refilter()
		}
	case "R":
		return m.loadTables()
	}
	return nil
}

func (m *Model) openSelected() tea.Cmd {
	t, ok := m.side.selected()
	if !ok {
		return nil
	}
	m.focus = focusMain
	if m.tab == tabSQL {
		m.tab = tabData
	}
	if m.cur != nil && m.cur.id() == t.ID() {
		return nil
	}
	m.back = nil
	return m.openTable(t, nil, "", false)
}

func (m *Model) searchKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.side.searching = false
		m.side.search.Blur()
		return nil
	case "enter":
		m.side.searching = false
		m.side.search.Blur()
		cmd := m.openSelected()
		m.side.search.SetValue("")
		m.side.refilter()
		if m.cur != nil {
			m.side.selectID(m.cur.id())
		}
		return cmd
	case "down", "ctrl+n", "ctrl+j":
		m.side.move(1)
		return nil
	case "up", "ctrl+p", "ctrl+k":
		m.side.move(-1)
		return nil
	}
	var cmd tea.Cmd
	m.side.search, cmd = m.side.search.Update(msg)
	m.side.refilter()
	return cmd
}

// ---------- data grid ----------

func (m *Model) dataKey(msg tea.KeyMsg) tea.Cmd {
	b := m.cur
	if b == nil {
		return nil
	}
	g := &b.grid
	k := msg.String()

	// Numeric prefix (5G, 10j).
	if len(k) == 1 && k[0] >= '0' && k[0] <= '9' && (m.count != "" || k != "0") {
		m.count += k
		return nil
	}
	n := 1
	if m.count != "" {
		n, _ = strconv.Atoi(m.count)
	}
	hadCount := m.count != ""
	m.count = ""

	// Two-key sequences.
	if m.pending != "" {
		seq := m.pending + k
		m.pending = ""
		switch seq {
		case "gg":
			g.row = 0
		case "dd":
			return m.toggleDelete()
		case "gf":
			return m.followFK()
		case "zz":
			g.rowOff = max(0, g.row-g.bodyHeight()/2)
		case "zt":
			g.rowOff = g.row
		}
		g.clamp(b)
		return nil
	}

	page := g.bodyHeight()
	switch k {
	case "g", "d", "z":
		m.pending = k
		return nil
	case "j", "down":
		g.row += n
	case "k", "up":
		g.row -= n
	case "h", "left":
		g.col -= n
	case "l", "right":
		g.col += n
	case "w":
		g.col += n
	case "b":
		g.col -= n
	case "0", "home", "^":
		g.col = 0
	case "$", "end":
		g.col = len(g.cols) - 1
	case "G":
		if hadCount {
			g.row = n - 1 + len(b.stage.inserts)
		} else {
			g.row = b.rowCount() - 1
		}
	case "ctrl+d":
		g.row += page / 2
	case "ctrl+u":
		g.row -= page / 2
	case "pgdown", "ctrl+f":
		g.row += page
		g.rowOff += page
	case "pgup":
		g.row -= page
		g.rowOff -= page
	case "H":
		g.row = g.rowOff
	case "M":
		g.row = g.rowOff + min(page, b.rowCount()-g.rowOff)/2
	case "L":
		g.row = g.rowOff + min(page, b.rowCount()-g.rowOff) - 1
	case ">", "+":
		g.cols[g.col].width = min(g.cols[g.col].width+4, 120)
	case "<", "-":
		g.cols[g.col].width = max(g.cols[g.col].width-4, 3)
	case "enter", " ":
		return m.openDetail()
	case "i", "e", "f2":
		return m.startEdit(false)
	case "c":
		return m.startEdit(true)
	case "x":
		return m.setNull()
	case "o":
		return m.addRow()
	case "u":
		return m.undoLast()
	case "U":
		if m.pendingCount() > 0 {
			m.modal = modalDiscard
		}
		return nil
	case "f":
		return m.startFilter()
	case "F":
		if len(b.filters) > 0 {
			b.filters = nil
			b.reset()
			return m.flash(msgInfo, "filters cleared")
		}
	case "=", "!":
		return m.quickFilter(k == "!")
	case "s":
		return m.cycleSort()
	case "S":
		if len(b.sort) > 0 {
			b.sort = nil
			b.reset()
		}
	case "]":
		return m.followFK()
	case "[", "ctrl+o", "backspace":
		return m.goBack()
	case "r":
		return m.openRelated()
	case "R", "ctrl+r":
		b.reset()
		return m.loadTables()
	case "y":
		return m.copyCell()
	case "Y":
		return m.copyRow()
	case "E":
		return m.startCommand("export csv " + b.table.Name + ".csv")
	}
	g.clamp(b)
	return nil
}

func (m *Model) startCommand(v string) tea.Cmd {
	m.commanding = true
	m.cmdIn.SetValue(v)
	m.cmdIn.CursorEnd()
	return m.cmdIn.Focus()
}

func (m *Model) commandKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.commanding = false
		m.cmdIn.Blur()
		return nil
	case "enter":
		m.commanding = false
		m.cmdIn.Blur()
		return m.runCommand(m.cmdIn.Value())
	}
	var cmd tea.Cmd
	m.cmdIn, cmd = m.cmdIn.Update(msg)
	return cmd
}

// ---------- editing ----------

func (m *Model) canEdit() (bool, tea.Cmd) {
	b := m.cur
	if m.d.ReadOnly {
		return false, m.flash(msgErr, "read-only connection")
	}
	if b.table.Kind != "table" {
		return false, m.flash(msgErr, "%s is a view", b.table.Name)
	}
	if len(b.pkIdx) == 0 {
		return false, m.flash(msgErr, "%s has no primary key, so rows can't be edited safely", b.table.Name)
	}
	return true, nil
}

func (m *Model) startEdit(clear bool) tea.Cmd {
	b := m.cur
	if b.rowCount() == 0 || len(b.grid.cols) == 0 {
		return nil
	}
	if ok, cmd := m.canEdit(); !ok {
		return cmd
	}
	v, mark := b.value(b.grid.row, b.grid.col)
	if mark == markLoading || mark == markDeleted {
		return nil
	}
	m.editing = true
	m.editRow, m.editCol = b.grid.row, b.grid.col
	val := v.Text
	if clear || v.Null || mark == markDefault {
		val = ""
	}
	if b.grid.cols[b.grid.col].kind == db.KindJSON && !clear {
		// Compact JSON so it fits on one line.
		var x any
		if json.Unmarshal([]byte(val), &x) == nil {
			if c, err := json.Marshal(x); err == nil {
				val = string(c)
			}
		}
	}
	m.edit.SetValue(val)
	m.edit.CursorEnd()
	m.edit.Placeholder = ""
	if v.Null && !clear {
		m.edit.Placeholder = "NULL"
	}
	return m.edit.Focus()
}

func (m *Model) editKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.editing = false
		m.edit.Blur()
		return nil
	case "enter":
		return m.finishEdit(db.Text(m.edit.Value()), 0)
	case "tab":
		return m.finishEdit(db.Text(m.edit.Value()), 1)
	case "shift+tab":
		return m.finishEdit(db.Text(m.edit.Value()), -1)
	case "ctrl+n":
		return m.finishEdit(db.Null, 0)
	case "ctrl+d":
		if m.cur.insertIndex(m.editRow) >= 0 {
			m.snapshot()
			delete(m.cur.stage.inserts[m.editRow], m.cur.grid.cols[m.editCol].name)
			m.editing = false
			m.edit.Blur()
			return nil
		}
		return m.flash(msgErr, "DEFAULT only applies to new rows")
	}
	var cmd tea.Cmd
	m.edit, cmd = m.edit.Update(msg)
	return cmd
}

// normalize validates and converts typed input for the column type.
func (m *Model) normalize(c gridCol, col db.Column, v db.Value) (db.Value, error) {
	if v.Null {
		if !col.Nullable {
			return v, fmt.Errorf("%s can't be NULL", c.name)
		}
		return v, nil
	}
	s := strings.TrimSpace(v.Text)
	switch c.kind {
	case db.KindInt:
		if _, err := strconv.ParseInt(s, 10, 64); err != nil {
			return v, fmt.Errorf("%s expects a whole number", c.name)
		}
		return db.Text(s), nil
	case db.KindFloat:
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return v, fmt.Errorf("%s expects a number", c.name)
		}
		return db.Text(s), nil
	case db.KindBool:
		var b bool
		switch strings.ToLower(s) {
		case "1", "t", "true", "y", "yes", "on":
			b = true
		case "0", "f", "false", "n", "no", "off":
		default:
			return v, fmt.Errorf("%s expects true or false", c.name)
		}
		if m.d.Dialect.Name() == "postgres" {
			return db.Text(strconv.FormatBool(b)), nil
		}
		if b {
			return db.Text("1"), nil
		}
		return db.Text("0"), nil
	case db.KindJSON:
		if !json.Valid([]byte(s)) {
			return v, fmt.Errorf("%s expects valid JSON", c.name)
		}
	}
	return v, nil
}

func (m *Model) snapshot() {
	b := m.cur
	m.undo = append(m.undo, undoEntry{id: b.id(), prev: b.stage.clone()})
	if len(m.undo) > 200 {
		m.undo = m.undo[1:]
	}
}

func (m *Model) finishEdit(v db.Value, move int) tea.Cmd {
	b := m.cur
	c := b.grid.cols[m.editCol]
	col, _ := b.info.Column(c.name)
	v, err := m.normalize(c, col, v)
	if err != nil {
		return m.flash(msgErr, "%v", err)
	}
	m.editing = false
	m.edit.Blur()
	if cmd := m.stageValue(m.editRow, m.editCol, v); cmd != nil {
		return cmd
	}
	if move != 0 {
		b.grid.col += move
		if b.grid.col >= 0 && b.grid.col < len(b.grid.cols) {
			b.grid.clamp(b)
			return m.startEdit(false)
		}
		b.grid.clamp(b)
	}
	return nil
}

func (m *Model) stageValue(r, c int, v db.Value) tea.Cmd {
	b := m.cur
	name := b.grid.cols[c].name
	if i := b.insertIndex(r); i >= 0 {
		m.snapshot()
		b.stage.inserts[i][name] = v
		return nil
	}
	row, ok := b.dbRow(r)
	if !ok {
		return nil
	}
	key, pk := b.rowKey(row)
	orig := row[c]
	m.snapshot()
	if orig == v {
		// Back to the stored value: drop the edit.
		if e, ok := b.stage.edits[key]; ok {
			delete(e, name)
			if len(e) == 0 {
				delete(b.stage.edits, key)
				for i, k := range b.stage.order {
					if k == key {
						b.stage.order = append(b.stage.order[:i], b.stage.order[i+1:]...)
						break
					}
				}
			}
		}
		return nil
	}
	b.stage.setCell(key, pk, name, v)
	return nil
}

func (m *Model) setNull() tea.Cmd {
	b := m.cur
	if ok, cmd := m.canEdit(); !ok {
		return cmd
	}
	c := b.grid.cols[b.grid.col]
	col, _ := b.info.Column(c.name)
	if !col.Nullable {
		return m.flash(msgErr, "%s is NOT NULL", c.name)
	}
	return m.stageValue(b.grid.row, b.grid.col, db.Null)
}

func (m *Model) addRow() tea.Cmd {
	b := m.cur
	if ok, cmd := m.canEdit(); !ok {
		return cmd
	}
	m.snapshot()
	b.stage.inserts = append([]map[string]db.Value{{}}, b.stage.inserts...)
	b.grid.row = 0
	// Start on the first column the user likely has to fill in.
	b.grid.col = 0
	for i, c := range b.info.Columns {
		if !c.AutoIncrement && c.Default == nil {
			b.grid.col = i
			break
		}
	}
	b.grid.clamp(b)
	return m.startEdit(false)
}

func (m *Model) toggleDelete() tea.Cmd {
	b := m.cur
	if ok, cmd := m.canEdit(); !ok {
		return cmd
	}
	r := b.grid.row
	m.snapshot()
	if i := b.insertIndex(r); i >= 0 {
		b.stage.inserts = append(b.stage.inserts[:i], b.stage.inserts[i+1:]...)
		b.grid.clamp(b)
		return nil
	}
	row, ok := b.dbRow(r)
	if !ok {
		m.undo = m.undo[:len(m.undo)-1]
		return nil
	}
	key, pk := b.rowKey(row)
	b.stage.toggleDelete(key, pk)
	if b.stage.deletes[key] {
		b.grid.row++
		b.grid.clamp(b)
	}
	return nil
}

func (m *Model) undoLast() tea.Cmd {
	if len(m.undo) == 0 {
		return m.flash(msgInfo, "nothing to undo")
	}
	u := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	m.stages[u.id] = u.prev
	if m.cur != nil && m.cur.id() == u.id {
		m.cur.stage = u.prev
		m.cur.grid.clamp(m.cur)
	}
	for _, b := range m.back {
		if b.id() == u.id {
			b.stage = u.prev
		}
	}
	return m.flash(msgInfo, "undone")
}

func (m *Model) discardAll() tea.Cmd {
	n := m.pendingCount()
	m.stages = map[string]*staging{}
	m.undo = nil
	if m.cur != nil {
		m.cur.stage = m.stageFor(m.cur.table)
		m.cur.grid.clamp(m.cur)
	}
	for _, b := range m.back {
		b.stage = m.stageFor(b.table)
	}
	return m.flash(msgInfo, "discarded %d %s", n, plural(int64(n), "change", "changes"))
}

// ---------- filter & sort ----------

func (m *Model) startFilter() tea.Cmd {
	b := m.cur
	m.filtering = true
	var sugg []string
	cur := b.grid.cols[b.grid.col].name
	ops := []string{"= ", "!= ", "> ", ">= ", "< ", "<= ", "~ ", "!~ ", "^ ", "is null", "not null"}
	for _, op := range ops {
		sugg = append(sugg, cur+" "+op)
	}
	for _, c := range b.grid.cols {
		if c.name == cur {
			continue
		}
		for _, op := range ops {
			sugg = append(sugg, c.name+" "+op)
		}
	}
	m.filterIn.SetSuggestions(sugg)
	m.filterIn.SetValue("")
	return m.filterIn.Focus()
}

func (m *Model) filterKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.filtering = false
		m.filterIn.Blur()
		return nil
	case "enter":
		m.filtering = false
		m.filterIn.Blur()
		return m.addFilter(m.filterIn.Value())
	}
	var cmd tea.Cmd
	m.filterIn, cmd = m.filterIn.Update(msg)
	return cmd
}

func (m *Model) addFilter(text string) tea.Cmd {
	b := m.cur
	if strings.TrimSpace(text) == "" {
		return nil
	}
	names := make([]string, len(b.grid.cols))
	for i, c := range b.grid.cols {
		names[i] = c.name
	}
	f, err := db.ParseFilter(text, names)
	if err != nil {
		return m.flash(msgErr, "%v", err)
	}
	b.filters = append(b.filters, f)
	b.reset()
	b.grid.row, b.grid.rowOff = 0, 0
	return nil
}

func (m *Model) quickFilter(exclude bool) tea.Cmd {
	b := m.cur
	v, mark := b.value(b.grid.row, b.grid.col)
	if mark == markLoading || mark == markDefault || b.insertIndex(b.grid.row) >= 0 {
		return nil
	}
	name := b.grid.cols[b.grid.col].name
	f := db.Filter{Column: name, Op: db.OpEq, Value: v.Text}
	switch {
	case v.Null && exclude:
		f = db.Filter{Column: name, Op: db.OpNotNull}
	case v.Null:
		f = db.Filter{Column: name, Op: db.OpIsNull}
	case exclude:
		f.Op = db.OpNe
	}
	b.filters = append(b.filters, f)
	b.reset()
	b.grid.row, b.grid.rowOff = 0, 0
	return nil
}

func (m *Model) cycleSort() tea.Cmd {
	b := m.cur
	name := b.grid.cols[b.grid.col].name
	switch {
	case len(b.sort) == 1 && b.sort[0].Column == name && !b.sort[0].Desc:
		b.sort = []db.Sort{{Column: name, Desc: true}}
	case len(b.sort) == 1 && b.sort[0].Column == name:
		b.sort = nil
	default:
		b.sort = []db.Sort{{Column: name}}
	}
	b.reset()
	b.grid.row, b.grid.rowOff = 0, 0
	return nil
}

// ---------- foreign keys ----------

func (m *Model) followFK() tea.Cmd {
	b := m.cur
	if m.tab != tabData || b == nil {
		return nil
	}
	return m.followFKFor(b.grid.cols[b.grid.col].name, b.grid.row)
}

func (m *Model) followFKFor(colName string, row int) tea.Cmd {
	b := m.cur
	fk, ok := b.info.ForeignKeyFor(colName)
	if !ok {
		// Maybe it's part of a composite key.
		for _, f := range b.info.ForeignKeys {
			for _, c := range f.Columns {
				if c == colName {
					fk, ok = f, true
				}
			}
		}
	}
	if !ok {
		return m.flash(msgInfo, "%s isn't a foreign key (try r for rows that point here)", colName)
	}
	var filters []db.Filter
	for i, c := range fk.Columns {
		ci := b.info.ColumnIndex(c)
		v, mark := b.value(row, ci)
		if mark == markLoading {
			return nil
		}
		if v.Null || mark == markDefault {
			return m.flash(msgInfo, "%s is NULL, nothing to follow", c)
		}
		filters = append(filters, db.Filter{Column: fk.RefColumns[i], Op: db.OpEq, Value: v.Text})
	}
	m.modal = modalNone
	return m.openTable(fk.RefTable, filters, fk.RefColumns[0], true)
}

func (m *Model) goBack() tea.Cmd {
	if len(m.back) == 0 {
		return m.flash(msgInfo, "nothing to go back to")
	}
	prev := m.back[len(m.back)-1]
	m.back = m.back[:len(m.back)-1]
	prev.stage = m.stageFor(prev.table)
	m.cur = prev
	m.side.active = prev.id()
	m.side.selectID(prev.id())
	m.structFor = ""
	m.layout()
	return nil
}

// ---------- clipboard ----------

func (m *Model) copyCell() tea.Cmd {
	var v db.Value
	switch {
	case m.tab == tabSQL:
		var ok bool
		v, ok = m.sql.currentValue()
		if !ok {
			return nil
		}
	case m.cur != nil:
		var mark cellMark
		v, mark = m.cur.value(m.cur.grid.row, m.cur.grid.col)
		if mark == markLoading {
			return nil
		}
	default:
		return nil
	}
	text := v.Text
	if v.Null {
		text = "NULL"
	}
	return m.copy(text, "cell")
}

func (m *Model) copyRow() tea.Cmd {
	var cols []string
	var kinds []db.Kind
	var row db.Row
	if m.tab == tabSQL {
		var ok bool
		cols, kinds, row, ok = m.sql.currentRow()
		if !ok {
			return nil
		}
	} else if m.cur != nil {
		var ok bool
		row, ok = m.cur.currentRow()
		if !ok {
			return nil
		}
		for _, c := range m.cur.grid.cols {
			cols = append(cols, c.name)
			kinds = append(kinds, c.kind)
		}
	}
	out, err := json.MarshalIndent(db.RowObject(cols, kinds, row), "", "  ")
	if err != nil {
		return m.flash(msgErr, "%v", err)
	}
	return m.copy(string(out), "row as JSON")
}

func (m *Model) copy(text, what string) tea.Cmd {
	if err := copyToClipboard(text); err != nil {
		return m.flash(msgErr, "copy failed: %v", err)
	}
	return m.flash(msgOK, "✓ copied %s (%d chars)", what, len([]rune(text)))
}

// ---------- commit ----------

func (m *Model) reviewChanges() tea.Cmd {
	if m.pendingCount() == 0 {
		return m.flash(msgInfo, "no pending changes")
	}
	m.commit = commitState{}
	m.modal = modalCommit
	return nil
}

func (m *Model) applyChanges() tea.Cmd {
	var changes []db.Change
	for _, id := range m.sortedStageIDs() {
		changes = append(changes, m.stages[id].changes()...)
	}
	d := m.d
	m.commit.busy = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := d.Apply(ctx, changes)
		return committedMsg{n: len(changes), err: err}
	}
}
