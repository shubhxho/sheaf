package db

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// ChangeKind is the type of a staged change.
type ChangeKind int

const (
	Update ChangeKind = iota
	Insert
	Delete
)

func (k ChangeKind) String() string {
	return [...]string{"update", "insert", "delete"}[k]
}

// Change is one staged modification. Key holds primary key values that
// identify the row (Update and Delete); Values holds the new column values
// (Update and Insert). Columns left out of an insert get their default.
type Change struct {
	Kind   ChangeKind
	Table  Table
	Key    map[string]Value
	Values map[string]Value
}

func sortedKeys(m map[string]Value, order []Column) []string {
	pos := map[string]int{}
	for i, c := range order {
		pos[c.Name] = i
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return pos[keys[i]] < pos[keys[j]] })
	return keys
}

func arg(v Value) any {
	if v.Null {
		return nil
	}
	return v.Text
}

// Statement renders a change as SQL with bind arguments.
func (d *DB) Statement(ti *TableInfo, c Change) (string, []any, error) {
	name := d.QualifiedName(ti.Table)
	var args []any
	ph := func(v Value) string {
		args = append(args, arg(v))
		return d.Dialect.Placeholder(len(args))
	}
	keyClause := func() (string, error) {
		pk := ti.PrimaryKey()
		if len(pk) == 0 {
			return "", fmt.Errorf("%s has no primary key; sheaf can't safely identify rows", ti.Table.Name)
		}
		var parts []string
		for _, k := range pk {
			v, ok := c.Key[k]
			if !ok {
				return "", fmt.Errorf("missing key column %s", k)
			}
			if v.Null {
				parts = append(parts, d.Dialect.Quote(k)+" IS NULL")
				continue
			}
			parts = append(parts, d.Dialect.Quote(k)+" = "+ph(v))
		}
		return strings.Join(parts, " AND "), nil
	}
	switch c.Kind {
	case Update:
		if len(c.Values) == 0 {
			return "", nil, fmt.Errorf("update without values")
		}
		var sets []string
		for _, k := range sortedKeys(c.Values, ti.Columns) {
			sets = append(sets, d.Dialect.Quote(k)+" = "+ph(c.Values[k]))
		}
		w, err := keyClause()
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("UPDATE %s SET %s WHERE %s", name, strings.Join(sets, ", "), w), args, nil
	case Delete:
		w, err := keyClause()
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("DELETE FROM %s WHERE %s", name, w), args, nil
	case Insert:
		if len(c.Values) == 0 {
			if d.Dialect.Name() == "mysql" {
				return fmt.Sprintf("INSERT INTO %s () VALUES ()", name), nil, nil
			}
			return fmt.Sprintf("INSERT INTO %s DEFAULT VALUES", name), nil, nil
		}
		var cols, vals []string
		for _, k := range sortedKeys(c.Values, ti.Columns) {
			cols = append(cols, d.Dialect.Quote(k))
			vals = append(vals, ph(c.Values[k]))
		}
		return fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", name, strings.Join(cols, ", "), strings.Join(vals, ", ")), args, nil
	}
	return "", nil, fmt.Errorf("unknown change")
}

// Preview renders a change as SQL with literal values, for humans only.
func (d *DB) Preview(ti *TableInfo, c Change) string {
	q, args, err := d.Statement(ti, c)
	if err != nil {
		return "-- " + err.Error()
	}
	lit := func(a any) string {
		if a == nil {
			return "NULL"
		}
		return "'" + strings.ReplaceAll(fmt.Sprint(a), "'", "''") + "'"
	}
	if d.Dialect.Name() == "postgres" {
		for i := len(args); i >= 1; i-- {
			q = strings.ReplaceAll(q, fmt.Sprintf("$%d", i), lit(args[i-1]))
		}
		return q
	}
	var b strings.Builder
	i := 0
	for _, r := range q {
		if r == '?' && i < len(args) {
			b.WriteString(lit(args[i]))
			i++
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Apply runs all changes in one transaction. Updates and deletes must hit
// exactly one row, otherwise everything is rolled back: that catches rows
// that were changed or removed by someone else in the meantime.
func (d *DB) Apply(ctx context.Context, changes []Change) error {
	if d.ReadOnly {
		return ErrReadOnly
	}
	if len(changes) == 0 {
		return nil
	}
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	for i, c := range changes {
		ti, err := d.Describe(ctx, c.Table)
		if err != nil {
			return err
		}
		q, args, err := d.Statement(ti, c)
		if err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return fmt.Errorf("change %d (%s %s): %w", i+1, c.Kind, c.Table.Name, err)
		}
		if c.Kind != Insert {
			n, err := r.RowsAffected()
			if err == nil && n != 1 {
				return fmt.Errorf("change %d (%s %s) matched %d rows, expected 1; nothing was saved", i+1, c.Kind, c.Table.Name, n)
			}
		}
	}
	return tx.Commit()
}
