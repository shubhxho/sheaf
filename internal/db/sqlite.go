package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type sqlite struct{}

func (sqlite) Name() string                { return "sqlite" }
func (sqlite) Quote(s string) string       { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func (sqlite) Placeholder(int) string      { return "?" }
func (sqlite) TextCast(expr string) string { return expr }
func (sqlite) ILike() string               { return "LIKE" }

func (s sqlite) ListTables(ctx context.Context, q Querier) ([]Table, error) {
	rows, err := q.QueryContext(ctx, `SELECT name, type FROM sqlite_master
		WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []Table
	for rows.Next() {
		var t Table
		if err := rows.Scan(&t.Name, &t.Kind); err != nil {
			rows.Close()
			return nil, err
		}
		t.Schema = "main"
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// SQLite has no cheap statistics, but count(*) on a local file is fast
	// enough for the sizes people browse interactively.
	for i := range out {
		var n int64
		err := scanOne(ctx, q, fmt.Sprintf("SELECT count(*) FROM %s", s.Quote(out[i].Name)), &n)
		if err == nil {
			out[i].Rows, out[i].RowsExact = n, true
		} else {
			out[i].Rows = -1
		}
	}
	return out, nil
}

func (s sqlite) Describe(ctx context.Context, q Querier, t Table) (*TableInfo, error) {
	ti := &TableInfo{Table: t}
	rows, err := q.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", s.Quote(t.Name)))
	if err != nil {
		return nil, err
	}
	var pkCount int
	for rows.Next() {
		var (
			cid, notnull, pk int
			name, typ        string
			dflt             sql.NullString
		)
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			return nil, err
		}
		c := Column{Name: name, Type: typ, Nullable: notnull == 0 && pk == 0, PK: pk > 0}
		if dflt.Valid {
			v := dflt.String
			c.Default = &v
		}
		if pk > 0 {
			pkCount++
		}
		ti.Columns = append(ti.Columns, c)
	}
	rows.Close()
	if len(ti.Columns) == 0 {
		return nil, fmt.Errorf("table %s not found", t.Name)
	}
	// A lone INTEGER PRIMARY KEY is an alias for rowid and auto-assigned.
	if pkCount == 1 {
		for i, c := range ti.Columns {
			if c.PK && strings.EqualFold(c.Type, "integer") {
				ti.Columns[i].AutoIncrement = true
			}
		}
	}

	// Indexes.
	idxRows, err := q.QueryContext(ctx, fmt.Sprintf("PRAGMA index_list(%s)", s.Quote(t.Name)))
	if err != nil {
		return nil, err
	}
	type idx struct {
		name   string
		unique bool
		origin string
	}
	var idxs []idx
	for idxRows.Next() {
		var (
			seq, unique, partial int
			name, origin         string
		)
		if err := idxRows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			idxRows.Close()
			return nil, err
		}
		idxs = append(idxs, idx{name, unique == 1, origin})
	}
	idxRows.Close()
	for _, ix := range idxs {
		cr, err := q.QueryContext(ctx, fmt.Sprintf("PRAGMA index_info(%s)", s.Quote(ix.name)))
		if err != nil {
			return nil, err
		}
		in := Index{Name: ix.name, Unique: ix.unique, Primary: ix.origin == "pk"}
		for cr.Next() {
			var seqno, cid int
			var name sql.NullString
			if err := cr.Scan(&seqno, &cid, &name); err != nil {
				cr.Close()
				return nil, err
			}
			in.Columns = append(in.Columns, name.String)
		}
		cr.Close()
		ti.Indexes = append(ti.Indexes, in)
	}
	if pk := ti.PrimaryKey(); len(pk) > 0 && !hasPrimary(ti.Indexes) {
		ti.Indexes = append([]Index{{Name: "PRIMARY KEY", Columns: pk, Unique: true, Primary: true}}, ti.Indexes...)
	}

	// Foreign keys.
	fkRows, err := q.QueryContext(ctx, fmt.Sprintf("PRAGMA foreign_key_list(%s)", s.Quote(t.Name)))
	if err != nil {
		return nil, err
	}
	byID := map[int]*ForeignKey{}
	var order []int
	for fkRows.Next() {
		var (
			id, seq                   int
			table, from               string
			to                        sql.NullString
			onUpdate, onDelete, match string
		)
		if err := fkRows.Scan(&id, &seq, &table, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			fkRows.Close()
			return nil, err
		}
		fk, ok := byID[id]
		if !ok {
			fk = &ForeignKey{
				Name:     fmt.Sprintf("fk_%s_%d", t.Name, id),
				Table:    t,
				RefTable: Table{Schema: "main", Name: table, Kind: "table"},
				OnUpdate: onUpdate, OnDelete: onDelete,
			}
			byID[id] = fk
			order = append(order, id)
		}
		fk.Columns = append(fk.Columns, from)
		fk.RefColumns = append(fk.RefColumns, to.String)
	}
	fkRows.Close()
	for i := len(order) - 1; i >= 0; i-- { // pragma lists them newest first
		fk := byID[order[i]]
		// "REFERENCES t" without columns means the referenced primary key.
		if len(fk.RefColumns) == 1 && fk.RefColumns[0] == "" {
			if rti, err := s.Describe(ctx, q, fk.RefTable); err == nil {
				fk.RefColumns = rti.PrimaryKey()
			}
		}
		ti.ForeignKeys = append(ti.ForeignKeys, *fk)
	}
	return ti, nil
}

func hasPrimary(ix []Index) bool {
	for _, i := range ix {
		if i.Primary {
			return true
		}
	}
	return false
}

func scanOne(ctx context.Context, q Querier, query string, dest any, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	return rows.Scan(dest)
}
