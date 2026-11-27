package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Op is a filter operator.
type Op string

const (
	OpEq         Op = "="
	OpNe         Op = "!="
	OpGt         Op = ">"
	OpGe         Op = ">="
	OpLt         Op = "<"
	OpLe         Op = "<="
	OpContains   Op = "~"
	OpNotContain Op = "!~"
	OpPrefix     Op = "^"
	OpIsNull     Op = "is null"
	OpNotNull    Op = "not null"
)

// Ops lists the operators in the order the UI offers them.
var Ops = []Op{OpEq, OpNe, OpGt, OpGe, OpLt, OpLe, OpContains, OpNotContain, OpPrefix, OpIsNull, OpNotNull}

// NeedsValue reports whether the operator takes an operand.
func (o Op) NeedsValue() bool { return o != OpIsNull && o != OpNotNull }

// Filter is one condition. Filters are ANDed together.
type Filter struct {
	Column string
	Op     Op
	Value  string
}

func (f Filter) String() string {
	if !f.Op.NeedsValue() {
		return f.Column + " " + string(f.Op)
	}
	return fmt.Sprintf("%s %s %s", f.Column, f.Op, f.Value)
}

// ParseFilter parses "column op value", e.g. "price >= 10", "name ~ ann",
// "email is null". Column names are matched case-insensitively against
// columns when it is non-nil.
func ParseFilter(s string, columns []string) (Filter, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Filter{}, fmt.Errorf("empty filter")
	}
	col, rest, _ := strings.Cut(s, " ")
	rest = strings.TrimSpace(rest)
	// Allow "price>=10" without spaces.
	if rest == "" {
		for _, op := range []Op{OpNe, OpGe, OpLe, OpNotContain, OpEq, OpGt, OpLt, OpContains, OpPrefix} {
			if i := strings.Index(s, string(op)); i > 0 {
				col, rest = s[:i], s[i:]
				break
			}
		}
	}
	if columns != nil {
		found := false
		for _, c := range columns {
			if strings.EqualFold(c, col) {
				col, found = c, true
				break
			}
		}
		if !found {
			return Filter{}, fmt.Errorf("no column %q", col)
		}
	}
	lower := strings.ToLower(rest)
	switch {
	case lower == "is null" || lower == "null":
		return Filter{Column: col, Op: OpIsNull}, nil
	case lower == "is not null" || lower == "not null" || lower == "!null":
		return Filter{Column: col, Op: OpNotNull}, nil
	}
	// Longest operators first so ">=" isn't read as ">".
	for _, op := range []Op{OpNe, OpGe, OpLe, OpNotContain, OpEq, OpGt, OpLt, OpContains, OpPrefix} {
		if strings.HasPrefix(rest, string(op)) {
			v := strings.TrimSpace(rest[len(op):])
			v = unquote(v)
			return Filter{Column: col, Op: op, Value: v}, nil
		}
	}
	if strings.HasPrefix(lower, "like ") {
		return Filter{Column: col, Op: OpContains, Value: unquote(strings.TrimSpace(rest[5:]))}, nil
	}
	return Filter{}, fmt.Errorf("unknown operator in %q (use = != > >= < <= ~ !~ ^ \"is null\" \"not null\")", s)
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '\'' || v[0] == '"') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

// Sort orders by one column.
type Sort struct {
	Column string
	Desc   bool
}

// Browse describes a page of a table.
type Browse struct {
	Filters []Filter
	Sort    []Sort
	Limit   int
	Offset  int
}

func (d *DB) where(ti *TableInfo, filters []Filter, argStart int) (string, []any, error) {
	if len(filters) == 0 {
		return "", nil, nil
	}
	var parts []string
	var args []any
	n := argStart
	for _, f := range filters {
		if _, ok := ti.Column(f.Column); !ok {
			return "", nil, fmt.Errorf("no column %q", f.Column)
		}
		col := d.Dialect.Quote(f.Column)
		ph := func() string { n++; return d.Dialect.Placeholder(n) }
		switch f.Op {
		case OpIsNull:
			parts = append(parts, col+" IS NULL")
		case OpNotNull:
			parts = append(parts, col+" IS NOT NULL")
		case OpContains:
			parts = append(parts, fmt.Sprintf("%s %s %s", d.Dialect.TextCast(col), d.Dialect.ILike(), ph()))
			args = append(args, "%"+escapeLike(f.Value)+"%")
		case OpNotContain:
			parts = append(parts, fmt.Sprintf("(%s IS NULL OR %s NOT %s %s)", col, d.Dialect.TextCast(col), d.Dialect.ILike(), ph()))
			args = append(args, "%"+escapeLike(f.Value)+"%")
		case OpPrefix:
			parts = append(parts, fmt.Sprintf("%s %s %s", d.Dialect.TextCast(col), d.Dialect.ILike(), ph()))
			args = append(args, escapeLike(f.Value)+"%")
		case OpEq, OpNe, OpGt, OpGe, OpLt, OpLe:
			op := string(f.Op)
			if f.Op == OpNe {
				op = "<>"
			}
			parts = append(parts, fmt.Sprintf("%s %s %s", col, op, ph()))
			args = append(args, f.Value)
		default:
			return "", nil, fmt.Errorf("unknown operator %q", f.Op)
		}
	}
	return " WHERE " + strings.Join(parts, " AND "), args, nil
}

// escapeLike leaves % and _ alone on purpose: people type them as wildcards.
func escapeLike(s string) string { return s }

func (d *DB) orderBy(ti *TableInfo, sorts []Sort) (string, error) {
	var parts []string
	for _, s := range sorts {
		if _, ok := ti.Column(s.Column); !ok {
			return "", fmt.Errorf("no column %q", s.Column)
		}
		dir := "ASC"
		if s.Desc {
			dir = "DESC"
		}
		parts = append(parts, d.Dialect.Quote(s.Column)+" "+dir)
	}
	// Tie-break on the primary key so OFFSET paging is stable.
	for _, pk := range ti.PrimaryKey() {
		dup := false
		for _, s := range sorts {
			dup = dup || s.Column == pk
		}
		if !dup {
			parts = append(parts, d.Dialect.Quote(pk)+" ASC")
		}
	}
	if len(parts) == 0 {
		return "", nil
	}
	return " ORDER BY " + strings.Join(parts, ", "), nil
}

func (d *DB) selectSQL(ti *TableInfo, b Browse) (string, []any, error) {
	cols := make([]string, len(ti.Columns))
	for i, c := range ti.Columns {
		cols[i] = d.Dialect.Quote(c.Name)
	}
	where, args, err := d.where(ti, b.Filters, 0)
	if err != nil {
		return "", nil, err
	}
	order, err := d.orderBy(ti, b.Sort)
	if err != nil {
		return "", nil, err
	}
	q := "SELECT " + strings.Join(cols, ", ") + " FROM " + d.QualifiedName(ti.Table) + where + order
	if b.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", b.Limit)
	}
	if b.Offset > 0 {
		if b.Limit <= 0 && d.Dialect.Name() != "postgres" {
			// MySQL and SQLite need a LIMIT before OFFSET.
			q += " LIMIT 18446744073709551615"
			if d.Dialect.Name() == "sqlite" {
				q = strings.TrimSuffix(q, "18446744073709551615") + "-1"
			}
		}
		q += fmt.Sprintf(" OFFSET %d", b.Offset)
	}
	return q, args, nil
}

// Select fetches one page of rows.
func (d *DB) Select(ctx context.Context, ti *TableInfo, b Browse) (*Result, error) {
	q, args, err := d.selectSQL(ti, b)
	if err != nil {
		return nil, err
	}
	rows, err := d.SQL.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res, err := scanRows(rows, 0)
	if err != nil {
		return nil, err
	}
	res.IsQuery = true
	res.Types = res.Types[:0]
	for _, c := range ti.Columns {
		res.Types = append(res.Types, c.Type)
	}
	return res, nil
}

// Each streams every row matching b to fn, ignoring b.Limit/b.Offset.
func (d *DB) Each(ctx context.Context, ti *TableInfo, b Browse, fn func(Row) error) error {
	b.Limit, b.Offset = 0, 0
	q, args, err := d.selectSQL(ti, b)
	if err != nil {
		return err
	}
	rows, err := d.SQL.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	n := len(ti.Columns)
	raw := make([]any, n)
	ptrs := make([]any, n)
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		row := make(Row, n)
		for i, v := range raw {
			row[i] = toValue(v)
		}
		if err := fn(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Count returns the number of rows matching filters.
func (d *DB) Count(ctx context.Context, ti *TableInfo, filters []Filter) (int64, error) {
	where, args, err := d.where(ti, filters, 0)
	if err != nil {
		return 0, err
	}
	var n int64
	err = scanOne(ctx, d.SQL, "SELECT count(*) FROM "+d.QualifiedName(ti.Table)+where, &n, args...)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return n, err
}
