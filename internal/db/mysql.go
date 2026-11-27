package db

import (
	"context"
	"database/sql"
	"strings"
)

type mysqlDialect struct{}

func (mysqlDialect) Name() string                { return "mysql" }
func (mysqlDialect) Quote(s string) string       { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
func (mysqlDialect) Placeholder(int) string      { return "?" }
func (mysqlDialect) TextCast(expr string) string { return "CAST(" + expr + " AS CHAR)" }
func (mysqlDialect) ILike() string               { return "LIKE" }

const mysqlSystemSchemas = `('mysql','information_schema','performance_schema','sys')`

func (mysqlDialect) ListTables(ctx context.Context, q Querier) ([]Table, error) {
	// When a database is selected, show just that one; otherwise all user schemas.
	rows, err := q.QueryContext(ctx, `
		SELECT table_schema, table_name, table_type, COALESCE(table_rows, -1)
		FROM information_schema.tables
		WHERE (DATABASE() IS NULL AND table_schema NOT IN `+mysqlSystemSchemas+`)
		   OR table_schema = DATABASE()
		ORDER BY table_schema, table_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Table
	for rows.Next() {
		var t Table
		var typ string
		if err := rows.Scan(&t.Schema, &t.Name, &typ, &t.Rows); err != nil {
			return nil, err
		}
		t.Kind = "table"
		if strings.Contains(typ, "VIEW") {
			t.Kind = "view"
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (mysqlDialect) Describe(ctx context.Context, q Querier, t Table) (*TableInfo, error) {
	ti := &TableInfo{Table: t}
	rows, err := q.QueryContext(ctx, `
		SELECT column_name, column_type, is_nullable, column_default, column_key, extra
		FROM information_schema.columns
		WHERE table_schema = ? AND table_name = ?
		ORDER BY ordinal_position`, t.Schema, t.Name)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c Column
		var nullable, key, extra string
		var dflt sql.NullString
		if err := rows.Scan(&c.Name, &c.Type, &nullable, &dflt, &key, &extra); err != nil {
			rows.Close()
			return nil, err
		}
		c.Nullable = nullable == "YES"
		c.PK = key == "PRI"
		c.AutoIncrement = strings.Contains(extra, "auto_increment")
		if dflt.Valid {
			v := dflt.String
			c.Default = &v
		}
		ti.Columns = append(ti.Columns, c)
	}
	rows.Close()
	markMariaDBJSON(ctx, q, ti)

	irows, err := q.QueryContext(ctx, `
		SELECT index_name, non_unique, column_name
		FROM information_schema.statistics
		WHERE table_schema = ? AND table_name = ?
		ORDER BY index_name = 'PRIMARY' DESC, index_name, seq_in_index`, t.Schema, t.Name)
	if err != nil {
		return nil, err
	}
	var cur *Index
	for irows.Next() {
		var name string
		var nonUnique int
		var col sql.NullString
		if err := irows.Scan(&name, &nonUnique, &col); err != nil {
			irows.Close()
			return nil, err
		}
		if cur == nil || cur.Name != name {
			ti.Indexes = append(ti.Indexes, Index{Name: name, Unique: nonUnique == 0, Primary: name == "PRIMARY"})
			cur = &ti.Indexes[len(ti.Indexes)-1]
		}
		c := col.String
		if !col.Valid {
			c = "(expr)"
		}
		cur.Columns = append(cur.Columns, c)
	}
	irows.Close()

	frows, err := q.QueryContext(ctx, `
		SELECT k.constraint_name, k.column_name, k.referenced_table_schema,
		       k.referenced_table_name, k.referenced_column_name,
		       r.delete_rule, r.update_rule
		FROM information_schema.key_column_usage k
		JOIN information_schema.referential_constraints r
		  ON r.constraint_schema = k.constraint_schema AND r.constraint_name = k.constraint_name
		WHERE k.table_schema = ? AND k.table_name = ? AND k.referenced_table_name IS NOT NULL
		ORDER BY k.constraint_name, k.ordinal_position`, t.Schema, t.Name)
	if err != nil {
		return nil, err
	}
	defer frows.Close()
	var fk *ForeignKey
	for frows.Next() {
		var name, col, rs, rt, rc, del, upd string
		if err := frows.Scan(&name, &col, &rs, &rt, &rc, &del, &upd); err != nil {
			return nil, err
		}
		if fk == nil || fk.Name != name {
			ti.ForeignKeys = append(ti.ForeignKeys, ForeignKey{
				Name: name, Table: t,
				RefTable: Table{Schema: rs, Name: rt, Kind: "table"},
				OnDelete: del, OnUpdate: upd,
			})
			fk = &ti.ForeignKeys[len(ti.ForeignKeys)-1]
		}
		fk.Columns = append(fk.Columns, col)
		fk.RefColumns = append(fk.RefColumns, rc)
	}
	return ti, frows.Err()
}

// MariaDB stores JSON columns as LONGTEXT with a json_valid() check. Spot
// those so they render and export as JSON. The query fails on MySQL (no
// table_name column there), which is fine: MySQL reports "json" directly.
func markMariaDBJSON(ctx context.Context, q Querier, ti *TableInfo) {
	rows, err := q.QueryContext(ctx, `SELECT check_clause FROM information_schema.check_constraints
		WHERE constraint_schema = ? AND table_name = ?`, ti.Table.Schema, ti.Table.Name)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var clause string
		if rows.Scan(&clause) != nil {
			return
		}
		c := strings.ToLower(strings.ReplaceAll(clause, "`", ""))
		for i, col := range ti.Columns {
			if c == "json_valid("+strings.ToLower(col.Name)+")" {
				ti.Columns[i].Type = "json"
			}
		}
	}
}
