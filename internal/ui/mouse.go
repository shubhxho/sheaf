package ui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// mouse handles wheel scrolling and clicks on tables and cells.
func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.d == nil || m.modal != modalNone || m.editing {
		return nil
	}
	sw := m.sideWidth()
	inSide := msg.X < sw
	ev := tea.MouseEvent(msg)
	switch {
	case ev.Button == tea.MouseButtonWheelDown || ev.Button == tea.MouseButtonWheelUp:
		d := 3
		if ev.Button == tea.MouseButtonWheelUp {
			d = -3
		}
		switch {
		case inSide:
			m.side.move(d)
		case m.tab == tabData && m.cur != nil:
			m.cur.grid.row += d
			m.cur.grid.clamp(m.cur)
			return m.ensure()
		case m.tab == tabSQL && m.sql.res != nil:
			m.sql.grid.row += d
			m.sql.grid.clamp(m.sql.src())
		case m.tab == tabStructure:
			if d > 0 {
				m.structVP.ScrollDown(d)
			} else {
				m.structVP.ScrollUp(-d)
			}
		}
		return nil
	case ev.Action != tea.MouseActionPress || ev.Button != tea.MouseButtonLeft:
		return nil
	}
	// Top bar tabs.
	if msg.Y == 0 {
		switch {
		case msg.X >= 10 && msg.X < 18:
			return m.setTab(tabData)
		case msg.X >= 18 && msg.X < 31:
			return m.setTab(tabStructure)
		case msg.X >= 31 && msg.X < 38:
			return m.setTab(tabSQL)
		}
		return nil
	}
	if inSide {
		// Rows 1 and 2 of the sidebar are the title and search line.
		row := msg.Y - 1 - 2
		if row < 0 {
			return nil
		}
		m.focus = focusSidebar
		idx := m.side.entryAtRow(row)
		if idx >= 0 {
			m.side.cursor = idx
			return m.openSelected()
		}
		return nil
	}
	if m.tab != tabData || m.cur == nil {
		return nil
	}
	m.focus = focusMain
	g := &m.cur.grid
	// 1 top bar + cell bar + chip bar + 3 header lines.
	row := msg.Y - 1 - 2 - 3
	if row < 0 {
		return nil
	}
	r := g.rowOff + row
	if r >= m.cur.rowCount() {
		return nil
	}
	x := msg.X - sw - g.gutterWidth(m.cur) - 1
	c := g.colOff
	for x >= 0 && c < len(g.cols) {
		w := g.cols[c].width + 3
		if x < w {
			break
		}
		x -= w
		c++
	}
	if c >= len(g.cols) {
		return nil
	}
	if r == g.row && c == g.col {
		return m.openDetail()
	}
	g.row, g.col = r, c
	g.clamp(m.cur)
	return m.ensure()
}

// entryAtRow maps a visible list row to an entry index (-1 for headers).
func (s *sidebar) entryAtRow(row int) int {
	group := s.multiSchema() && s.search.Value() == ""
	i := 0
	last := ""
	visible := 0
	for idx, e := range s.entries {
		if group && e.table.Schema != last {
			last = e.table.Schema
			if i >= s.offset {
				if visible == row {
					return -1
				}
				visible++
			}
			i++
		}
		if i >= s.offset {
			if visible == row {
				return idx
			}
			visible++
		}
		i++
	}
	return -1
}
