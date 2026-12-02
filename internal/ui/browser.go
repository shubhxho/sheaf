package ui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/shubhxho/sheaf/internal/db"
)

// staging holds uncommitted changes for one table.
type staging struct {
	table   db.Table
	edits   map[string]map[string]db.Value // row key -> column -> new value
	keys    map[string]map[string]db.Value // row key -> primary key values
	order   []string                       // edit order of row keys
	deletes map[string]bool
	delKeys []string
	inserts []map[string]db.Value
}

func newStaging(t db.Table) *staging {
	return &staging{table: t, edits: map[string]map[string]db.Value{}, keys: map[string]map[string]db.Value{}, deletes: map[string]bool{}}
}

func (s *staging) clone() *staging {
	c := newStaging(s.table)
	for k, m := range s.edits {
		cm := map[string]db.Value{}
		for a, b := range m {
			cm[a] = b
		}
		c.edits[k] = cm
	}
	for k, m := range s.keys {
		c.keys[k] = m
	}
	c.order = append([]string(nil), s.order...)
	for k, v := range s.deletes {
		c.deletes[k] = v
	}
	c.delKeys = append([]string(nil), s.delKeys...)
	for _, ins := range s.inserts {
		cm := map[string]db.Value{}
		for a, b := range ins {
			cm[a] = b
		}
		c.inserts = append(c.inserts, cm)
	}
	return c
}

func (s *staging) count() int {
	n := len(s.inserts) + len(s.delKeys)
	for _, k := range s.order {
		if !s.deletes[k] {
			n++
		}
	}
	return n
}

func (s *staging) setCell(key string, pk map[string]db.Value, col string, v db.Value) {
	m, ok := s.edits[key]
	if !ok {
		m = map[string]db.Value{}
		s.edits[key] = m
		s.keys[key] = pk
		s.order = append(s.order, key)
	}
	m[col] = v
}

func (s *staging) toggleDelete(key string, pk map[string]db.Value) {
	if s.deletes[key] {
		delete(s.deletes, key)
		for i, k := range s.delKeys {
			if k == key {
				s.delKeys = append(s.delKeys[:i], s.delKeys[i+1:]...)
				break
			}
		}
		return
	}
	s.deletes[key] = true
	s.keys[key] = pk
	s.delKeys = append(s.delKeys, key)
}

// changes returns updates, then inserts, then deletes.
func (s *staging) changes() []db.Change {
	var out []db.Change
	for _, k := range s.order {
		if s.deletes[k] {
			continue
		}
		out = append(out, db.Change{Kind: db.Update, Table: s.table, Key: s.keys[k], Values: s.edits[k]})
	}
	for _, ins := range s.inserts {
		out = append(out, db.Change{Kind: db.Insert, Table: s.table, Values: ins})
	}
	for _, k := range s.delKeys {
		out = append(out, db.Change{Kind: db.Delete, Table: s.table, Key: s.keys[k]})
	}
	return out
}

// browser is the data view of one table.
type browser struct {
	table    db.Table
	info     *db.TableInfo
	filters  []db.Filter
	sort     []db.Sort
	total    int64
	counted  bool
	pages    map[int][]db.Row
	inflight map[int]bool
	gen      int
	pageSize int
	grid     grid
	stage    *staging
	pkIdx    []int
	err      error
	loadedAt time.Time
	// afterLoad positions the cursor once the first page arrives.
	focusCol string
}

type pageMsg struct {
	id   string
	gen  int
	page int
	rows []db.Row
	err  error
}

type countMsg struct {
	id  string
	gen int
	n   int64
	err error
}

func newBrowser(info *db.TableInfo, stage *staging, pageSize int) *browser {
	b := &browser{table: info.Table, info: info, pageSize: pageSize, stage: stage}
	for _, c := range info.Columns {
		_, fk := info.ForeignKeyFor(c.Name)
		b.grid.cols = append(b.grid.cols, gridCol{name: c.Name, typ: c.Type, kind: db.KindOf(c.Type), pk: c.PK, fk: fk, width: max(minColWidth, len(c.Name)+2)})
	}
	for _, k := range info.PrimaryKey() {
		b.pkIdx = append(b.pkIdx, info.ColumnIndex(k))
	}
	b.reset()
	return b
}

func (b *browser) id() string { return b.table.ID() }

// reset drops loaded data; the next ensure() refetches.
func (b *browser) reset() {
	b.gen++
	b.pages = map[int][]db.Row{}
	b.inflight = map[int]bool{}
	b.counted = false
	b.total = 0
	b.err = nil
	for i := range b.grid.cols {
		b.grid.cols[i].sort = 0
		for _, s := range b.sort {
			if s.Column == b.grid.cols[i].name {
				b.grid.cols[i].sort = 1
				if s.Desc {
					b.grid.cols[i].sort = -1
				}
			}
		}
	}
}

func (b *browser) browse() db.Browse { return db.Browse{Filters: b.filters, Sort: b.sort} }

func (b *browser) editable() bool { return b.table.Kind == "table" && len(b.pkIdx) > 0 }

// rowCount includes staged inserts, shown at the top.
func (b *browser) rowCount() int {
	n := len(b.stage.inserts)
	if b.counted {
		return n + int(b.total)
	}
	loaded := 0
	for p, rows := range b.pages {
		if e := p*b.pageSize + len(rows); e > loaded {
			loaded = e
		}
	}
	return n + loaded
}

func (b *browser) dbRow(r int) (db.Row, bool) {
	r -= len(b.stage.inserts)
	if r < 0 {
		return nil, false
	}
	rows, ok := b.pages[r/b.pageSize]
	if !ok || r%b.pageSize >= len(rows) {
		return nil, false
	}
	return rows[r%b.pageSize], true
}

func (b *browser) insertIndex(r int) int {
	if r < len(b.stage.inserts) {
		return r
	}
	return -1
}

func (b *browser) rowKey(row db.Row) (string, map[string]db.Value) {
	parts := make([]string, len(b.pkIdx))
	m := map[string]db.Value{}
	for i, ci := range b.pkIdx {
		parts[i] = row[ci].Text
		if row[ci].Null {
			parts[i] = "\x00null"
		}
		m[b.info.Columns[ci].Name] = row[ci]
	}
	return strings.Join(parts, "\x1f"), m
}

// value returns the effective (staged-or-stored) value of a cell.
func (b *browser) value(r, c int) (db.Value, cellMark) {
	if i := b.insertIndex(r); i >= 0 {
		v, ok := b.stage.inserts[i][b.grid.cols[c].name]
		if !ok {
			return db.Value{}, markDefault
		}
		return v, markInserted
	}
	row, ok := b.dbRow(r)
	if !ok {
		return db.Value{}, markLoading
	}
	if len(b.pkIdx) > 0 {
		key, _ := b.rowKey(row)
		if b.stage.deletes[key] {
			return row[c], markDeleted
		}
		if e, ok := b.stage.edits[key]; ok {
			if v, ok := e[b.grid.cols[c].name]; ok {
				return v, markEdited
			}
		}
	}
	return row[c], markNone
}

// gridSource implementation.
func (b *browser) cell(r, c int) (db.Value, cellMark) { return b.value(r, c) }
func (b *browser) rowMark(r int) cellMark {
	if b.insertIndex(r) >= 0 {
		return markInserted
	}
	if row, ok := b.dbRow(r); ok && len(b.pkIdx) > 0 {
		key, _ := b.rowKey(row)
		if b.stage.deletes[key] {
			return markDeleted
		}
	}
	return markNone
}
func (b *browser) rowLabel(r int) string {
	n := r - len(b.stage.inserts) + 1
	if n < 1 {
		return "+"
	}
	return itoa(int64(n))
}

// ensure returns commands fetching any page needed to draw the screen.
func (b *browser) ensure(d *db.DB) tea.Cmd {
	var cmds []tea.Cmd
	if !b.counted && b.gen > 0 && !b.inflight[-1] {
		b.inflight[-1] = true
		cmds = append(cmds, b.countCmd(d))
	}
	from, to := b.grid.visibleRows(b)
	from -= len(b.stage.inserts)
	to -= len(b.stage.inserts)
	first := max(0, from) / b.pageSize
	last := max(0, to+b.pageSize/4) / b.pageSize
	if !b.counted {
		// Unknown total: always make sure the page after the cursor loads.
		last = max(last, (max(0, b.grid.row-len(b.stage.inserts)))/b.pageSize)
	} else if b.total > 0 {
		last = min(last, int((b.total-1)/int64(b.pageSize)))
	}
	if len(b.pages) == 0 {
		last = max(last, 0)
	}
	for p := first; p <= last; p++ {
		if _, ok := b.pages[p]; ok || b.inflight[p] {
			continue
		}
		if b.counted && int64(p*b.pageSize) >= b.total && p > 0 {
			continue
		}
		b.inflight[p] = true
		cmds = append(cmds, b.pageCmd(d, p))
	}
	// Keep memory bounded on huge tables.
	if len(b.pages) > 24 {
		for p := range b.pages {
			if p < first-8 || p > last+8 {
				delete(b.pages, p)
			}
		}
	}
	return tea.Batch(cmds...)
}

func (b *browser) pageCmd(d *db.DB, page int) tea.Cmd {
	id, gen, info, br := b.id(), b.gen, b.info, b.browse()
	br.Limit, br.Offset = b.pageSize, page*b.pageSize
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := d.Select(ctx, info, br)
		m := pageMsg{id: id, gen: gen, page: page, err: err}
		if res != nil {
			m.rows = res.Rows
		}
		return m
	}
}

func (b *browser) countCmd(d *db.DB) tea.Cmd {
	id, gen, info, f := b.id(), b.gen, b.info, b.filters
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		n, err := d.Count(ctx, info, f)
		return countMsg{id: id, gen: gen, n: n, err: err}
	}
}

func (b *browser) onPage(m pageMsg) {
	if m.gen != b.gen {
		return
	}
	delete(b.inflight, m.page)
	if m.err != nil {
		b.err = m.err
		return
	}
	first := len(b.pages) == 0
	b.pages[m.page] = m.rows
	if !b.counted && len(m.rows) < b.pageSize {
		b.total, b.counted = int64(m.page*b.pageSize+len(m.rows)), true
	}
	if first && m.page == 0 {
		b.loadedAt = time.Now()
		b.grid.autosize(m.rows)
		if b.focusCol != "" {
			if i := b.info.ColumnIndex(b.focusCol); i >= 0 {
				b.grid.col = i
			}
			b.focusCol = ""
		}
	}
}

func (b *browser) onCount(m countMsg) {
	if m.gen != b.gen {
		return
	}
	delete(b.inflight, -1)
	if m.err != nil {
		b.err = m.err
		return
	}
	b.total, b.counted = m.n, true
}

// currentRow returns the effective values of the cursor row.
func (b *browser) currentRow() (db.Row, bool) {
	r := b.grid.row
	if r < 0 || r >= b.rowCount() {
		return nil, false
	}
	row := make(db.Row, len(b.grid.cols))
	for c := range b.grid.cols {
		v, mark := b.value(r, c)
		if mark == markLoading {
			return nil, false
		}
		if mark == markDefault {
			v = db.Null
		}
		row[c] = v
	}
	return row, true
}

func (b *browser) loading() bool { return len(b.inflight) > 0 }
