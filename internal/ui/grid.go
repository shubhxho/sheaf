package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"github.com/shubhxho/sheaf/internal/db"
)

type cellMark int

const (
	markNone cellMark = iota
	markEdited
	markInserted
	markDeleted
	markDefault // an insert column left to the database default
	markLoading
)

type gridCol struct {
	name  string
	typ   string
	kind  db.Kind
	width int
	pk    bool
	fk    bool
	sort  int // 0 none, 1 asc, -1 desc
}

// gridSource feeds cells to the grid.
type gridSource interface {
	rowCount() int
	cell(row, col int) (db.Value, cellMark)
	rowMark(row int) cellMark
	rowLabel(row int) string
}

// grid is a spreadsheet-like table view with a cell cursor.
type grid struct {
	cols           []gridCol
	row, col       int
	rowOff, colOff int
	width, height  int
}

const (
	minColWidth = 4
	maxColWidth = 40
)

// autosize sets column widths from the header and a sample of values.
func (g *grid) autosize(sample []db.Row) {
	for i := range g.cols {
		c := &g.cols[i]
		w := runewidth.StringWidth(c.name) + 2 // room for key/sort markers
		if tw := runewidth.StringWidth(shortType(c.typ)); tw > w {
			w = tw
		}
		for _, r := range sample {
			if i >= len(r) {
				continue
			}
			v := r[i]
			vw := 4 // NULL
			if !v.Null {
				vw = runewidth.StringWidth(oneLine(displayText(c.kind, v.Text)))
			}
			if vw > w {
				w = vw
			}
		}
		c.width = min(max(w, minColWidth), maxColWidth)
	}
}

func shortType(t string) string {
	t = strings.ToLower(t)
	r := strings.NewReplacer("character varying", "varchar", "timestamp without time zone", "timestamp",
		"timestamp with time zone", "timestamptz", "double precision", "float8", "time without time zone", "time")
	return r.Replace(t)
}

func (g *grid) gutterWidth(src gridSource) int {
	n := src.rowCount()
	w := len(itoa(int64(n)))
	if l := src.rowLabel(max(0, n-1)); len(l) > w {
		w = len(l)
	}
	return max(w, 2) + 1
}

func (g *grid) bodyHeight() int { return max(1, g.height-3) }

// clamp keeps the cursor in range and visible.
func (g *grid) clamp(src gridSource) {
	n := src.rowCount()
	if g.row >= n {
		g.row = n - 1
	}
	if g.row < 0 {
		g.row = 0
	}
	if g.col >= len(g.cols) {
		g.col = len(g.cols) - 1
	}
	if g.col < 0 {
		g.col = 0
	}
	h := g.bodyHeight()
	if g.row < g.rowOff {
		g.rowOff = g.row
	}
	if g.row >= g.rowOff+h {
		g.rowOff = g.row - h + 1
	}
	if g.rowOff > max(0, n-h) {
		g.rowOff = max(0, n-h)
	}
	if g.rowOff < 0 {
		g.rowOff = 0
	}
	if g.col < g.colOff {
		g.colOff = g.col
	}
	avail := g.width - g.gutterWidth(src) - 1
	for g.colOff < g.col {
		used := 0
		for c := g.colOff; c <= g.col; c++ {
			used += g.cols[c].width + 3
		}
		if used <= avail {
			break
		}
		g.colOff++
	}
}

// visibleRows returns the first and one-past-last row on screen.
func (g *grid) visibleRows(src gridSource) (int, int) {
	return g.rowOff, min(src.rowCount(), g.rowOff+g.bodyHeight())
}

func (g *grid) render(src gridSource, st *styles, focused, editing bool) string {
	if len(g.cols) == 0 {
		return lipgloss.Place(g.width, g.height, lipgloss.Center, lipgloss.Center, st.modalDim.Render("no columns"))
	}
	gw := g.gutterWidth(src)
	avail := g.width - gw - 1

	// Work out which columns fit, clipping the last one.
	type span struct{ col, width int }
	var spans []span
	used := 0
	for c := g.colOff; c < len(g.cols) && used < avail; c++ {
		w := g.cols[c].width
		if used+w+3 > avail {
			w = avail - used - 3
			if w < 1 {
				break
			}
		}
		spans = append(spans, span{c, w})
		used += w + 3
	}
	sep := st.grid.Render("│")

	var lines []string

	// Header: names.
	var hb, tb, rb strings.Builder
	hb.WriteString(strings.Repeat(" ", gw) + st.grid.Render("│"))
	tb.WriteString(strings.Repeat(" ", gw) + st.grid.Render("│"))
	rb.WriteString(st.grid.Render(strings.Repeat("─", gw) + "┼"))
	for i, sp := range spans {
		c := g.cols[sp.col]
		name := c.name
		marker := ""
		switch {
		case c.pk:
			marker = "◆"
		case c.fk:
			marker = "↗"
		}
		if c.sort > 0 {
			marker += "▲"
		} else if c.sort < 0 {
			marker += "▼"
		}
		label := name
		if marker != "" {
			label = name + " " + marker
		}
		hs := st.header
		if sp.col == g.col && focused {
			hs = st.headerActive
		}
		hb.WriteString(hs.Render(" " + fit(label, sp.width) + " "))
		tb.WriteString(st.headerType.Render(" " + fit(shortType(c.typ), sp.width) + " "))
		rb.WriteString(st.grid.Render(strings.Repeat("─", sp.width+2)))
		if i < len(spans)-1 {
			hb.WriteString(sep)
			tb.WriteString(sep)
			rb.WriteString(st.grid.Render("┼"))
		}
	}
	lines = append(lines, hb.String(), tb.String(), rb.String())

	from, to := g.visibleRows(src)
	for r := from; r < to; r++ {
		var b strings.Builder
		rm := src.rowMark(r)
		label := fitRight(src.rowLabel(r), gw-1)
		gs := st.gutter
		switch {
		case rm == markInserted:
			label = fitRight("+", gw-1)
			gs = st.inserted.UnsetBackground()
		case rm == markDeleted:
			label = fitRight("−", gw-1)
			gs = st.deleted.UnsetBackground().UnsetStrikethrough()
		case r == g.row:
			gs = st.gutterActive
		}
		b.WriteString(gs.Render(label + " "))
		b.WriteString(st.grid.Render("│"))
		for i, sp := range spans {
			c := g.cols[sp.col]
			v, mark := src.cell(r, sp.col)
			b.WriteString(g.renderCell(st, c, v, mark, rm, sp.width, r == g.row, r == g.row && sp.col == g.col, focused, editing))
			if i < len(spans)-1 {
				if r == g.row {
					b.WriteString(st.cellRow.Inherit(st.grid).Render("│"))
				} else {
					b.WriteString(sep)
				}
			}
		}
		lines = append(lines, b.String())
	}
	if src.rowCount() == 0 {
		lines = append(lines, "", lipgloss.PlaceHorizontal(g.width, lipgloss.Center, st.modalDim.Render("no rows")))
	} else if len(lines) < g.height {
		// Close the grid off under the last row.
		var bb strings.Builder
		bb.WriteString(strings.Repeat("─", gw) + "┴")
		for i, sp := range spans {
			bb.WriteString(strings.Repeat("─", sp.width+2))
			if i < len(spans)-1 {
				bb.WriteString("┴")
			}
		}
		lines = append(lines, st.grid.Render(bb.String()))
	}
	for len(lines) < g.height {
		lines = append(lines, "")
	}
	for i := range lines {
		lines[i] = fitANSI(lines[i], g.width)
	}
	return strings.Join(lines[:g.height], "\n")
}

func (g *grid) renderCell(st *styles, c gridCol, v db.Value, mark, rowMark cellMark, width int, rowActive, active, focused, editing bool) string {
	text, vs, right := formatCell(st, c.kind, v)
	switch mark {
	case markDefault:
		text, vs, right = "DEFAULT", st.defaultVal, false
	case markLoading:
		text, vs, right = "·", st.loading, false
	}
	var body string
	if right {
		body = fitRight(text, width)
	} else {
		body = fit(text, width)
	}
	cell := " " + body + " "

	switch {
	case active && editing:
		return st.modeInsert.UnsetPadding().Render(cell)
	case active && focused:
		return st.cellActive.Render(cell)
	case active:
		return st.cellRow.Inherit(st.headerActive.UnsetBackground()).Render(cell)
	}
	var base lipgloss.Style
	switch {
	case rowMark == markDeleted:
		base = st.deleted
	case mark == markEdited:
		base = st.edited
	case rowMark == markInserted:
		base = st.inserted.Inherit(vs)
		if mark == markDefault || v.Null {
			base = st.inserted.Foreground(cMuted).Italic(true)
		}
	case rowActive:
		base = vs.Inherit(st.cellRow)
	default:
		base = vs
	}
	return base.Render(cell)
}

// displayText is how a value appears in a cell (before truncation).
func displayText(k db.Kind, s string) string {
	if k == db.KindBool {
		switch strings.ToLower(s) {
		case "1", "t", "true":
			return "true"
		case "0", "f", "false":
			return "false"
		}
	}
	return s
}

// formatCell picks text, style and alignment for a value.
func formatCell(st *styles, k db.Kind, v db.Value) (string, lipgloss.Style, bool) {
	if v.Null {
		return "NULL", st.null, false
	}
	s := oneLine(displayText(k, v.Text))
	switch k {
	case db.KindInt, db.KindFloat:
		return s, st.number, true
	case db.KindBool:
		if s == "true" {
			return s, st.boolTrue, false
		}
		return s, st.boolFalse, false
	case db.KindTime:
		return s, st.timeVal, false
	case db.KindJSON:
		return s, st.jsonVal, false
	case db.KindUUID:
		return s, st.uuidVal, false
	case db.KindBytes:
		return s, st.bytesVal, false
	}
	if s == "" {
		return "", st.cell, false
	}
	return s, st.cell, false
}
