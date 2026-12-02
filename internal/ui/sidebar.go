package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/sahilm/fuzzy"
	"github.com/shubhxho/sheaf/internal/db"
)

type sideEntry struct {
	table   db.Table
	matches []int
}

type sidebar struct {
	tables    []db.Table
	entries   []sideEntry
	cursor    int
	offset    int
	searching bool
	search    textinput.Model
	active    string
	width     int
	height    int
}

func newSidebar() sidebar {
	ti := textinput.New()
	ti.Prompt = "/ "
	ti.Placeholder = "find table"
	ti.PromptStyle = lipgloss.NewStyle().Foreground(cPink).Bold(true)
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(cMuted)
	ti.TextStyle = lipgloss.NewStyle().Foreground(cText)
	ti.Cursor.Style = lipgloss.NewStyle().Foreground(cPink)
	return sidebar{search: ti, width: 30}
}

func (s *sidebar) setTables(t []db.Table) {
	s.tables = t
	s.refilter()
}

func (s *sidebar) refilter() {
	q := strings.TrimSpace(s.search.Value())
	s.entries = s.entries[:0]
	if q == "" {
		for _, t := range s.tables {
			s.entries = append(s.entries, sideEntry{table: t})
		}
	} else {
		names := make([]string, len(s.tables))
		for i, t := range s.tables {
			names[i] = t.Name
		}
		for _, m := range fuzzy.Find(q, names) {
			s.entries = append(s.entries, sideEntry{table: s.tables[m.Index], matches: m.MatchedIndexes})
		}
	}
	if s.cursor >= len(s.entries) {
		s.cursor = max(0, len(s.entries)-1)
	}
	if q != "" {
		s.cursor = 0
	}
}

func (s *sidebar) selected() (db.Table, bool) {
	if s.cursor < 0 || s.cursor >= len(s.entries) {
		return db.Table{}, false
	}
	return s.entries[s.cursor].table, true
}

func (s *sidebar) move(d int) {
	s.cursor = min(max(0, s.cursor+d), max(0, len(s.entries)-1))
}

func (s *sidebar) selectID(id string) {
	for i, e := range s.entries {
		if e.table.ID() == id {
			s.cursor = i
			return
		}
	}
}

func (s *sidebar) multiSchema() bool {
	for _, t := range s.tables {
		if t.Schema != s.tables[0].Schema {
			return true
		}
	}
	return false
}

func (s *sidebar) render(st *styles, focused bool) string {
	w := s.width - 1 // right border
	var lines []string
	title := st.paneTitle
	if focused {
		title = st.paneTitleFocused
	}
	lines = append(lines, title.Render(fit(" TABLES", w-6))+st.sideCount.Render(fitRight(itoa(int64(len(s.tables)))+" ", 6)))
	if s.searching || s.search.Value() != "" {
		s.search.Width = w - 4
		lines = append(lines, " "+fitANSI(s.search.View(), w-1))
	} else {
		lines = append(lines, st.helpDesc.Render(fit(" / to search", w)))
	}
	listH := s.height - len(lines)

	// Build display rows with schema headers when grouping makes sense.
	type drow struct {
		header string
		entry  int
	}
	var rows []drow
	group := s.multiSchema() && s.search.Value() == ""
	last := ""
	for i, e := range s.entries {
		if group && e.table.Schema != last {
			rows = append(rows, drow{header: e.table.Schema, entry: -1})
			last = e.table.Schema
		}
		rows = append(rows, drow{entry: i})
	}
	cursorRow := 0
	for i, r := range rows {
		if r.entry == s.cursor {
			cursorRow = i
		}
	}
	if cursorRow < s.offset {
		s.offset = cursorRow
	}
	if cursorRow >= s.offset+listH {
		s.offset = cursorRow - listH + 1
	}
	if s.offset > max(0, len(rows)-listH) {
		s.offset = max(0, len(rows)-listH)
	}
	for i := s.offset; i < len(rows) && len(lines) < s.height; i++ {
		r := rows[i]
		if r.entry < 0 {
			lines = append(lines, st.sideSchema.Render(fit(" "+r.header, w)))
			continue
		}
		e := s.entries[r.entry]
		icon := "▦"
		if e.table.Kind == "view" {
			icon = "◇"
		}
		count := ""
		if e.table.Rows >= 0 {
			count = shortCount(e.table.Rows)
			if !e.table.RowsExact {
				count = "~" + count
			}
		}
		nameW := w - 5 - len(count)
		name := fit(e.table.Name, nameW)
		isCursor := r.entry == s.cursor && focused
		isActive := e.table.ID() == s.active
		var line string
		switch {
		case isCursor:
			line = st.sideItemCursor.Render(" " + icon + " " + name + " " + count + " ")
		case isActive:
			line = st.sideItemActive.Render(" "+icon+" "+name) + st.sideCount.Render(" "+count+" ")
		default:
			iconStyle := st.sideCount
			nm := highlight(strings.TrimRight(name, " "), e.matches, st.sideItem, st.sideMatch)
			pad := strings.Repeat(" ", max(0, nameW-lipgloss.Width(nm)))
			line = iconStyle.Render(" "+icon+" ") + nm + pad + st.sideCount.Render(" "+count+" ")
		}
		lines = append(lines, fitANSI(line, w))
	}
	if len(s.entries) == 0 {
		lines = append(lines, st.helpDesc.Render(fit("  no matches", w)))
	}
	for len(lines) < s.height {
		lines = append(lines, strings.Repeat(" ", w))
	}
	border := st.grid.Render("│")
	for i := range lines {
		lines[i] = fitANSI(lines[i], w) + border
	}
	return strings.Join(lines[:s.height], "\n")
}
