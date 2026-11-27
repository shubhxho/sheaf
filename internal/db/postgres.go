package db

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
)

type postgres struct{}

func (postgres) Name() string                { return "postgres" }
func (postgres) Quote(s string) string       { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func (postgres) Placeholder(n int) string    { return "$" + strconv.Itoa(n) }
func (postgres) TextCast(expr string) string { return expr + "::text" }
func (postgres) ILike() string               { return "ILIKE" }

func (postgres) ListTables(ctx context.Context, q Querier) ([]Table, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT n.nspname, c.relname, c.relkind::text, c.reltuples::bigint
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r','p','v','m','f')
		  AND n.nspname NOT IN ('pg_catalog','information_schema')
		  AND n.nspname NOT LIKE 'pg_toast%' AND n.nspname NOT LIKE 'pg_temp%'
		  AND NOT c.relispartition
		ORDER BY n.nspname, c.relname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Table
	for rows.Next() {
		var t Table
		var kind string
		if err := rows.Scan(&t.Schema, &t.Name, &kind, &t.Rows); err != nil {
			return nil, err
		}
		t.Kind = "table"
		if kind == "v" || kind == "m" {
			t.Kind = "view"
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (postgres) Describe(ctx context.Context, q Querier, t Table) (*TableInfo, error) {
	ti := &TableInfo{Table: t}
	rows, err := q.QueryContext(ctx, `
		SELECT a.attname,
		       format_type(a.atttypid, a.atttypmod),
		       NOT a.attnotnull,
		       pg_get_expr(d.adbin, d.adrelid),
		       COALESCE((SELECT true FROM pg_index i
		                 WHERE i.indrelid = c.oid AND i.indisprimary AND a.attnum = ANY(i.indkey)), false),
		       a.attidentity <> '' OR COALESCE(pg_get_expr(d.adbin, d.adrelid) LIKE 'nextval(%', false)
		FROM pg_attribute a
		JOIN pg_class c ON c.oid = a.attrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
		WHERE n.nspname = $1 AND c.relname = $2 AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY a.attnum`, t.Schema, t.Name)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c Column
		var dflt sql.NullString
		if err := rows.Scan(&c.Name, &c.Type, &c.Nullable, &dflt, &c.PK, &c.AutoIncrement); err != nil {
			rows.Close()
			return nil, err
		}
		if dflt.Valid {
			v := dflt.String
			c.Default = &v
		}
		ti.Columns = append(ti.Columns, c)
	}
	rows.Close()

	irows, err := q.QueryContext(ctx, `
		SELECT i.relname, ix.indisunique, ix.indisprimary,
		       COALESCE(array_to_string(array_agg(COALESCE(a.attname, '(expr)') ORDER BY k.ord), ','), '')
		FROM pg_index ix
		JOIN pg_class t ON t.oid = ix.indrelid
		JOIN pg_class i ON i.oid = ix.indexrelid
		JOIN pg_namespace n ON n.oid = t.relnamespace
		CROSS JOIN LATERAL unnest(ix.indkey) WITH ORDINALITY AS k(attnum, ord)
		LEFT JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k.attnum
		WHERE n.nspname = $1 AND t.relname = $2
		GROUP BY i.relname, ix.indisunique, ix.indisprimary
		ORDER BY ix.indisprimary DESC, i.relname`, t.Schema, t.Name)
	if err != nil {
		return nil, err
	}
	for irows.Next() {
		var ix Index
		var cols string
		if err := irows.Scan(&ix.Name, &ix.Unique, &ix.Primary, &cols); err != nil {
			irows.Close()
			return nil, err
		}
		ix.Columns = splitList(cols)
		ti.Indexes = append(ti.Indexes, ix)
	}
	irows.Close()

	frows, err := q.QueryContext(ctx, `
		SELECT con.conname,
		  array_to_string(array(SELECT a.attname FROM unnest(con.conkey) WITH ORDINALITY k(n, o)
		    JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = k.n ORDER BY k.o), ','),
		  fn.nspname, ft.relname,
		  array_to_string(array(SELECT a.attname FROM unnest(con.confkey) WITH ORDINALITY k(n, o)
		    JOIN pg_attribute a ON a.attrelid = con.confrelid AND a.attnum = k.n ORDER BY k.o), ','),
		  con.confdeltype::text, con.confupdtype::text
		FROM pg_constraint con
		JOIN pg_class t ON t.oid = con.conrelid
		JOIN pg_namespace n ON n.oid = t.relnamespace
		JOIN pg_class ft ON ft.oid = con.confrelid
		JOIN pg_namespace fn ON fn.oid = ft.relnamespace
		WHERE con.contype = 'f' AND n.nspname = $1 AND t.relname = $2
		ORDER BY con.conname`, t.Schema, t.Name)
	if err != nil {
		return nil, err
	}
	defer frows.Close()
	for frows.Next() {
		fk := ForeignKey{Table: t}
		var cols, refCols, del, upd string
		fk.RefTable.Kind = "table"
		if err := frows.Scan(&fk.Name, &cols, &fk.RefTable.Schema, &fk.RefTable.Name, &refCols, &del, &upd); err != nil {
			return nil, err
		}
		fk.Columns, fk.RefColumns = splitList(cols), splitList(refCols)
		fk.OnDelete, fk.OnUpdate = pgAction(del), pgAction(upd)
		ti.ForeignKeys = append(ti.ForeignKeys, fk)
	}
	return ti, frows.Err()
}

func pgAction(c string) string {
	switch c {
	case "c":
		return "CASCADE"
	case "n":
		return "SET NULL"
	case "d":
		return "SET DEFAULT"
	case "r":
		return "RESTRICT"
	}
	return "NO ACTION"
}

func splitList(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}
