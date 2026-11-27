// Package db is the database layer for sheaf. It hides the differences
// between Postgres, MySQL and SQLite behind a small Dialect interface and
// offers table browsing, filtering, staged changes and raw queries on top.
package db

import (
	"strings"
)

// Table identifies a table or view.
type Table struct {
	Schema string
	Name   string
	Kind   string // "table" or "view"
	// Rows is a row count. For Postgres and MySQL this comes from catalog
	// statistics and is an estimate (RowsExact is false).
	Rows      int64
	RowsExact bool
}

// ID returns "schema.name".
func (t Table) ID() string {
	if t.Schema == "" {
		return t.Name
	}
	return t.Schema + "." + t.Name
}

// Column describes one column of a table.
type Column struct {
	Name     string
	Type     string
	Nullable bool
	Default  *string
	PK       bool
	// AutoIncrement is true for serial/identity/autoincrement columns.
	AutoIncrement bool
}

// Index describes an index on a table.
type Index struct {
	Name    string
	Columns []string
	Unique  bool
	Primary bool
}

// ForeignKey describes a foreign key from Table.Columns to RefTable.RefColumns.
type ForeignKey struct {
	Name       string
	Table      Table
	Columns    []string
	RefTable   Table
	RefColumns []string
	OnDelete   string
	OnUpdate   string
}

// TableInfo is the structure of one table.
type TableInfo struct {
	Table       Table
	Columns     []Column
	Indexes     []Index
	ForeignKeys []ForeignKey
}

// PrimaryKey returns the primary key column names in order.
func (ti *TableInfo) PrimaryKey() []string {
	var pk []string
	for _, c := range ti.Columns {
		if c.PK {
			pk = append(pk, c.Name)
		}
	}
	return pk
}

// Column returns the column with the given name.
func (ti *TableInfo) Column(name string) (Column, bool) {
	for _, c := range ti.Columns {
		if c.Name == name {
			return c, true
		}
	}
	return Column{}, false
}

// ColumnIndex returns the position of the named column or -1.
func (ti *TableInfo) ColumnIndex(name string) int {
	for i, c := range ti.Columns {
		if c.Name == name {
			return i
		}
	}
	return -1
}

// ForeignKeyFor returns the single-column foreign key on column, if any.
func (ti *TableInfo) ForeignKeyFor(column string) (ForeignKey, bool) {
	for _, fk := range ti.ForeignKeys {
		if len(fk.Columns) == 1 && fk.Columns[0] == column {
			return fk, true
		}
	}
	return ForeignKey{}, false
}

// Kind is a coarse category of a column type, used for rendering and
// filtering.
type Kind int

const (
	KindText Kind = iota
	KindInt
	KindFloat
	KindBool
	KindTime
	KindJSON
	KindBytes
	KindUUID
)

// KindOf guesses a Kind from a declared SQL type name.
func KindOf(typ string) Kind {
	t := strings.ToLower(typ)
	switch {
	case strings.Contains(t, "json"):
		return KindJSON
	case strings.Contains(t, "bool") || t == "tinyint(1)":
		return KindBool
	case strings.Contains(t, "uuid"):
		return KindUUID
	case strings.Contains(t, "int") || t == "serial" || t == "bigserial":
		return KindInt
	case strings.Contains(t, "numeric") || strings.Contains(t, "decimal") ||
		strings.Contains(t, "real") || strings.Contains(t, "double") ||
		strings.Contains(t, "float") || strings.Contains(t, "money"):
		return KindFloat
	case strings.Contains(t, "time") || strings.Contains(t, "date"):
		return KindTime
	case strings.Contains(t, "blob") || strings.Contains(t, "bytea") ||
		strings.Contains(t, "binary"):
		return KindBytes
	}
	return KindText
}

// Value is one cell. A nil pointer-free representation keeps rendering simple:
// Null tells NULL apart from the empty string, Text is the display form.
type Value struct {
	Null bool
	Text string
}

// Null is the NULL value.
var Null = Value{Null: true}

// Text makes a non-null value.
func Text(s string) Value { return Value{Text: s} }

// Row is one result row.
type Row []Value

// Result is a set of rows with column names.
type Result struct {
	Columns []string
	Types   []string
	Rows    []Row
	// Affected is set for statements that don't return rows.
	Affected int64
	// IsQuery is true when the statement returned a row set.
	IsQuery bool
}
