package db

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Dialect captures what differs between database engines.
type Dialect interface {
	// Name is "postgres", "mysql" or "sqlite".
	Name() string
	// Quote quotes an identifier.
	Quote(ident string) string
	// Placeholder returns the n-th (1-based) bind placeholder.
	Placeholder(n int) string
	// TextCast wraps a column expression so it can be compared with LIKE.
	TextCast(expr string) string
	// ILike returns the case-insensitive LIKE operator.
	ILike() string
	ListTables(ctx context.Context, q Querier) ([]Table, error)
	Describe(ctx context.Context, q Querier, t Table) (*TableInfo, error)
}

// Querier is satisfied by *sql.DB and *sql.Tx.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// DB is an open connection plus the dialect that goes with it.
type DB struct {
	SQL      *sql.DB
	Dialect  Dialect
	ReadOnly bool
	// Label is a short human description (driver and database name).
	Label string

	mu    sync.Mutex
	infos map[string]*TableInfo
}

// ErrReadOnly is returned for writes on a read-only connection.
var ErrReadOnly = errors.New("connection is read-only")

// Open connects using a DSN understood by ParseDSN.
func Open(ctx context.Context, dsn string, readOnly bool) (*DB, error) {
	cfg, err := ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	return OpenConfig(ctx, cfg, readOnly)
}

// OpenConfig connects using an already parsed config.
func OpenConfig(ctx context.Context, cfg Config, readOnly bool) (*DB, error) {
	driver, dsn, dialect := cfg.driverDSN(readOnly)
	sqldb, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, err
	}
	if cfg.Driver == "sqlite" {
		// One writer at a time; keeps transactions and pragmas predictable.
		sqldb.SetMaxOpenConns(1)
	} else {
		sqldb.SetMaxOpenConns(4)
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := sqldb.PingContext(pctx); err != nil {
		sqldb.Close()
		return nil, fmt.Errorf("connect: %w", err)
	}
	d := &DB{SQL: sqldb, Dialect: dialect, ReadOnly: readOnly, Label: cfg.Label(), infos: map[string]*TableInfo{}}
	if cfg.Driver == "sqlite" {
		_, _ = sqldb.ExecContext(ctx, "PRAGMA foreign_keys = ON")
	}
	return d, nil
}

// Close closes the connection.
func (d *DB) Close() error { return d.SQL.Close() }

// Tables lists tables and views.
func (d *DB) Tables(ctx context.Context) ([]Table, error) {
	return d.Dialect.ListTables(ctx, d.SQL)
}

// Describe returns (cached) table structure.
func (d *DB) Describe(ctx context.Context, t Table) (*TableInfo, error) {
	d.mu.Lock()
	if ti, ok := d.infos[t.ID()]; ok {
		d.mu.Unlock()
		return ti, nil
	}
	d.mu.Unlock()
	ti, err := d.Dialect.Describe(ctx, d.SQL, t)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	d.infos[t.ID()] = ti
	d.mu.Unlock()
	return ti, nil
}

// Forget drops cached structure, e.g. after DDL in the SQL editor.
func (d *DB) Forget() {
	d.mu.Lock()
	d.infos = map[string]*TableInfo{}
	d.mu.Unlock()
}

// QualifiedName returns the quoted schema.table name.
func (d *DB) QualifiedName(t Table) string {
	if t.Schema == "" {
		return d.Dialect.Quote(t.Name)
	}
	return d.Dialect.Quote(t.Schema) + "." + d.Dialect.Quote(t.Name)
}

// Referencing returns foreign keys in other tables that point at t.
func (d *DB) Referencing(ctx context.Context, t Table) ([]ForeignKey, error) {
	tables, err := d.Tables(ctx)
	if err != nil {
		return nil, err
	}
	var out []ForeignKey
	for _, other := range tables {
		if other.Kind != "table" {
			continue
		}
		ti, err := d.Describe(ctx, other)
		if err != nil {
			return nil, err
		}
		for _, fk := range ti.ForeignKeys {
			if fk.RefTable.Name == t.Name && (fk.RefTable.Schema == t.Schema || fk.RefTable.Schema == "") {
				out = append(out, fk)
			}
		}
	}
	return out, nil
}

// Query runs an arbitrary statement. Statements that return columns are
// read fully up to limit rows (limit <= 0 means no limit).
func (d *DB) Query(ctx context.Context, query string, limit int) (*Result, error) {
	query = strings.TrimSpace(query)
	query = strings.TrimSuffix(query, ";")
	if query == "" {
		return nil, errors.New("empty query")
	}
	if d.ReadOnly {
		tx, err := d.SQL.BeginTx(ctx, d.readOnlyTxOptions())
		if err != nil {
			return nil, err
		}
		defer tx.Rollback() //nolint:errcheck
		return runQuery(ctx, tx, query, limit)
	}
	res, err := runQuery(ctx, d.SQL, query, limit)
	if err == nil && looksLikeDDL(query) {
		d.Forget()
	}
	return res, err
}

func (d *DB) readOnlyTxOptions() *sql.TxOptions {
	if d.Dialect.Name() == "sqlite" {
		// The sqlite connection itself is opened with mode=ro.
		return nil
	}
	return &sql.TxOptions{ReadOnly: true}
}

func looksLikeDDL(q string) bool {
	f := strings.ToLower(firstWord(q))
	return f == "create" || f == "alter" || f == "drop" || f == "rename"
}

func firstWord(q string) string {
	q = strings.TrimSpace(q)
	for i, r := range q {
		if r == ' ' || r == '\n' || r == '\t' || r == '(' {
			return q[:i]
		}
	}
	return q
}

func returnsRows(q string) bool {
	switch strings.ToLower(firstWord(q)) {
	case "select", "with", "show", "pragma", "explain", "describe", "desc", "values", "table":
		return true
	}
	return strings.Contains(strings.ToLower(q), "returning")
}

func runQuery(ctx context.Context, q Querier, query string, limit int) (*Result, error) {
	if !returnsRows(query) {
		r, err := q.ExecContext(ctx, query)
		if err != nil {
			return nil, err
		}
		n, _ := r.RowsAffected()
		return &Result{Affected: n}, nil
	}
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res, err := scanRows(rows, limit)
	if err != nil {
		return nil, err
	}
	res.IsQuery = true
	return res, nil
}

func scanRows(rows *sql.Rows, limit int) (*Result, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	res := &Result{Columns: cols}
	if cts, err := rows.ColumnTypes(); err == nil {
		for _, ct := range cts {
			res.Types = append(res.Types, ct.DatabaseTypeName())
		}
	}
	for rows.Next() {
		if limit > 0 && len(res.Rows) >= limit {
			break
		}
		raw := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(Row, len(cols))
		for i, v := range raw {
			row[i] = toValue(v)
		}
		res.Rows = append(res.Rows, row)
	}
	return res, rows.Err()
}

// toValue normalizes whatever the driver handed back into a display string.
func toValue(v any) Value {
	switch x := v.(type) {
	case nil:
		return Null
	case []byte:
		if utf8.Valid(x) {
			return Text(string(x))
		}
		return Text(`\x` + hex.EncodeToString(x))
	case string:
		return Text(x)
	case int64:
		return Text(strconv.FormatInt(x, 10))
	case int32:
		return Text(strconv.FormatInt(int64(x), 10))
	case float64:
		return Text(strconv.FormatFloat(x, 'f', -1, 64))
	case float32:
		return Text(strconv.FormatFloat(float64(x), 'f', -1, 32))
	case bool:
		return Text(strconv.FormatBool(x))
	case time.Time:
		if x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0 {
			return Text(x.Format("2006-01-02"))
		}
		if x.Location() == time.UTC {
			return Text(x.Format("2006-01-02 15:04:05"))
		}
		return Text(x.Format("2006-01-02 15:04:05 -07:00"))
	case [16]byte: // pgx uuid
		return Text(fmt.Sprintf("%x-%x-%x-%x-%x", x[0:4], x[4:6], x[6:8], x[8:10], x[10:16]))
	case fmt.Stringer:
		return Text(x.String())
	}
	return Text(fmt.Sprint(v))
}
