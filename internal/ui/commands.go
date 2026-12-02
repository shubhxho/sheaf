package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/shubhxho/sheaf/internal/db"
)

func (m *Model) runCommand(line string) tea.Cmd {
	line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), ":"))
	if line == "" {
		return nil
	}
	name, arg, _ := strings.Cut(line, " ")
	arg = strings.TrimSpace(arg)
	if n, err := strconv.Atoi(name); err == nil && m.cur != nil && m.tab == tabData {
		m.cur.grid.row = n - 1 + len(m.cur.stage.inserts)
		m.cur.grid.clamp(m.cur)
		return nil
	}
	switch name {
	case "q", "quit":
		return m.quit()
	case "q!", "quit!":
		return tea.Quit
	case "w", "write", "save", "commit":
		return m.reviewChanges()
	case "wq":
		if m.pendingCount() == 0 {
			return tea.Quit
		}
		return m.reviewChanges()
	case "discard":
		if m.pendingCount() > 0 {
			m.modal = modalDiscard
		}
		return nil
	case "e", "open", "table":
		for _, t := range m.side.tables {
			if strings.EqualFold(t.Name, arg) || strings.EqualFold(t.ID(), arg) {
				m.tab = tabData
				m.focus = focusMain
				m.back = nil
				return m.openTable(t, nil, "", false)
			}
		}
		return m.flash(msgErr, "no table %q", arg)
	case "filter", "where":
		if m.cur == nil {
			return nil
		}
		return m.addFilter(arg)
	case "nofilter", "clear":
		if m.cur != nil {
			m.cur.filters = nil
			m.cur.reset()
		}
		return nil
	case "sort", "order":
		if m.cur == nil {
			return nil
		}
		fields := strings.Fields(arg)
		if len(fields) == 0 {
			m.cur.sort = nil
			m.cur.reset()
			return nil
		}
		col := ""
		for _, c := range m.cur.grid.cols {
			if strings.EqualFold(c.name, fields[0]) {
				col = c.name
			}
		}
		if col == "" {
			return m.flash(msgErr, "no column %q", fields[0])
		}
		desc := len(fields) > 1 && strings.EqualFold(fields[1], "desc")
		m.cur.sort = []db.Sort{{Column: col, Desc: desc}}
		m.cur.reset()
		m.cur.grid.row, m.cur.grid.rowOff = 0, 0
		return nil
	case "reload", "refresh", "r":
		if m.cur != nil {
			m.cur.reset()
		}
		m.d.Forget()
		return m.loadTables()
	case "export":
		return m.export(arg)
	case "sql":
		cmd := m.setTab(tabSQL)
		if arg != "" {
			m.sql.editor.SetValue(arg)
			return tea.Batch(cmd, m.runSQL())
		}
		return cmd
	case "data":
		return m.setTab(tabData)
	case "structure", "schema":
		return m.setTab(tabStructure)
	case "help", "h":
		m.modal = modalHelp
		return nil
	case "history":
		m.setTab(tabSQL)
		return m.openHistory()
	}
	return m.flash(msgErr, "unknown command %q (try :help)", name)
}

// export writes the current table (with filters and sort) or the SQL
// results to a file. Usage: export csv|json [path]
func (m *Model) export(arg string) tea.Cmd {
	fields := strings.Fields(arg)
	format := "csv"
	path := ""
	if len(fields) > 0 {
		switch strings.ToLower(fields[0]) {
		case "csv", "json":
			format = strings.ToLower(fields[0])
			fields = fields[1:]
		}
	}
	if len(fields) > 0 {
		path = strings.Join(fields, " ")
	}
	if path == "" {
		base := "results"
		if m.tab != tabSQL && m.cur != nil {
			base = m.cur.table.Name
		}
		path = base + "." + format
	}
	if strings.HasSuffix(strings.ToLower(path), ".json") {
		format = "json"
	}
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, path[2:])
	}
	abs, _ := filepath.Abs(path)

	if m.tab == tabSQL {
		res := m.sql.res
		if res == nil {
			return m.flash(msgErr, "run a query first")
		}
		kinds := make([]db.Kind, len(m.sql.grid.cols))
		for i, c := range m.sql.grid.cols {
			kinds[i] = c.kind
		}
		m.busy++
		return func() tea.Msg {
			n, err := writeExport(abs, format, res.Columns, kinds, func(fn func(db.Row) error) error {
				for _, r := range res.Rows {
					if err := fn(r); err != nil {
						return err
					}
				}
				return nil
			})
			return exportedMsg{path: abs, n: n, err: err}
		}
	}
	if m.cur == nil {
		return m.flash(msgErr, "open a table first")
	}
	b, d := m.cur, m.d
	info, br := b.info, b.browse()
	cols := make([]string, len(info.Columns))
	kinds := make([]db.Kind, len(info.Columns))
	for i, c := range info.Columns {
		cols[i], kinds[i] = c.Name, db.KindOf(c.Type)
	}
	m.busy++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		n, err := writeExport(abs, format, cols, kinds, func(fn func(db.Row) error) error {
			return d.Each(ctx, info, br, fn)
		})
		return exportedMsg{path: abs, n: n, err: err}
	}
}

func writeExport(path, format string, cols []string, kinds []db.Kind, each func(func(db.Row) error) error) (int, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	e := db.NewExporter(format, f)
	if err := e.Begin(cols, kinds); err != nil {
		f.Close()
		return 0, err
	}
	n := 0
	err = each(func(r db.Row) error {
		n++
		return e.Row(r)
	})
	if err == nil {
		err = e.End()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return n, fmt.Errorf("%s: %w", path, err)
	}
	return n, nil
}
