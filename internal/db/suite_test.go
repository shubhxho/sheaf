package db

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// fixture DDL per dialect. Every dialect gets the same logical schema so one
// suite can run against all of them.
var fixtures = map[string][]string{
	"sqlite": {
		`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, email TEXT, age INTEGER, active BOOLEAN NOT NULL DEFAULT 1, meta JSON)`,
		`CREATE INDEX users_name_idx ON users(name)`,
		`CREATE TABLE posts (id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, title TEXT NOT NULL)`,
		`CREATE TABLE memberships (user_id INTEGER NOT NULL REFERENCES users(id), team TEXT NOT NULL, role TEXT, PRIMARY KEY (user_id, team))`,
		`CREATE VIEW adults AS SELECT * FROM users WHERE age >= 18`,
	},
	"postgres": {
		`CREATE TABLE users (id SERIAL PRIMARY KEY, name TEXT NOT NULL, email TEXT, age INTEGER, active BOOLEAN NOT NULL DEFAULT true, meta JSONB)`,
		`CREATE INDEX users_name_idx ON users(name)`,
		`CREATE TABLE posts (id SERIAL PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, title TEXT NOT NULL)`,
		`CREATE TABLE memberships (user_id INTEGER NOT NULL REFERENCES users(id), team TEXT NOT NULL, role TEXT, PRIMARY KEY (user_id, team))`,
		`CREATE VIEW adults AS SELECT * FROM users WHERE age >= 18`,
	},
	"mysql": {
		"CREATE TABLE users (id INT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(100) NOT NULL, email VARCHAR(200), age INT, active BOOLEAN NOT NULL DEFAULT true, meta JSON)",
		"CREATE INDEX users_name_idx ON users(name)",
		"CREATE TABLE posts (id INT AUTO_INCREMENT PRIMARY KEY, user_id INT NOT NULL, title VARCHAR(200) NOT NULL, FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE)",
		"CREATE TABLE memberships (user_id INT NOT NULL, team VARCHAR(50) NOT NULL, role VARCHAR(50), PRIMARY KEY (user_id, team), FOREIGN KEY (user_id) REFERENCES users(id))",
		"CREATE VIEW adults AS SELECT * FROM users WHERE age >= 18",
	},
}

var seed = []string{
	`INSERT INTO users (name, email, age, active, meta) VALUES ('Ada', 'ada@example.com', 36, true, '{"lang":"en","n":1}')`,
	`INSERT INTO users (name, email, age, active, meta) VALUES ('Linus', NULL, 17, false, NULL)`,
	`INSERT INTO users (name, email, age, active, meta) VALUES ('Grace', 'grace@navy.mil', 85, true, '{"rank":"admiral"}')`,
	`INSERT INTO users (name, email, age, active, meta) VALUES ('alan', 'alan@example.com', NULL, true, NULL)`,
	`INSERT INTO posts (user_id, title) VALUES (1, 'Notes on the engine')`,
	`INSERT INTO posts (user_id, title) VALUES (1, 'Bernoulli numbers')`,
	`INSERT INTO posts (user_id, title) VALUES (3, 'Debugging')`,
	`INSERT INTO memberships (user_id, team, role) VALUES (1, 'math', 'lead')`,
	`INSERT INTO memberships (user_id, team, role) VALUES (1, 'eng', NULL)`,
}

func setup(t *testing.T, d *DB) {
	t.Helper()
	ctx := context.Background()
	for _, s := range []string{"DROP VIEW IF EXISTS adults", "DROP TABLE IF EXISTS memberships", "DROP TABLE IF EXISTS posts", "DROP TABLE IF EXISTS users"} {
		if _, err := d.SQL.ExecContext(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	for _, s := range append(append([]string{}, fixtures[d.Dialect.Name()]...), seed...) {
		if _, err := d.SQL.ExecContext(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	d.Forget()
}

func findTable(t *testing.T, d *DB, name string) Table {
	t.Helper()
	tables, err := d.Tables(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tb := range tables {
		if tb.Name == name {
			return tb
		}
	}
	t.Fatalf("table %s not found in %v", name, tables)
	return Table{}
}

func col(t *testing.T, res *Result, row int, name string) Value {
	t.Helper()
	for i, c := range res.Columns {
		if c == name {
			return res.Rows[row][i]
		}
	}
	t.Fatalf("no column %s", name)
	return Value{}
}

func names(res *Result, t *testing.T) []string {
	var out []string
	for i := range res.Rows {
		out = append(out, col(t, res, i, "name").Text)
	}
	return out
}

// runSuite exercises the whole DB layer against an open connection.
func runSuite(t *testing.T, d *DB) {
	ctx := context.Background()
	setup(t, d)

	t.Run("tables", func(t *testing.T) {
		users := findTable(t, d, "users")
		if users.Kind != "table" {
			t.Errorf("users kind = %q", users.Kind)
		}
		if v := findTable(t, d, "adults"); v.Kind != "view" {
			t.Errorf("adults kind = %q", v.Kind)
		}
		if users.RowsExact && users.Rows != 4 {
			t.Errorf("users rows = %d", users.Rows)
		}
	})

	t.Run("describe", func(t *testing.T) {
		ti, err := d.Describe(ctx, findTable(t, d, "users"))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(ti.PrimaryKey(), ","); got != "id" {
			t.Errorf("pk = %q", got)
		}
		id, _ := ti.Column("id")
		if !id.AutoIncrement {
			t.Errorf("id should be auto increment")
		}
		email, _ := ti.Column("email")
		name, _ := ti.Column("name")
		if !email.Nullable || name.Nullable {
			t.Errorf("nullability wrong: email=%v name=%v", email.Nullable, name.Nullable)
		}
		active, _ := ti.Column("active")
		if active.Default == nil {
			t.Errorf("active should have a default")
		}
		var hasNameIdx, hasPK bool
		for _, ix := range ti.Indexes {
			hasNameIdx = hasNameIdx || (ix.Name == "users_name_idx" && len(ix.Columns) == 1 && ix.Columns[0] == "name")
			hasPK = hasPK || ix.Primary
		}
		if !hasNameIdx || !hasPK {
			t.Errorf("indexes = %+v", ti.Indexes)
		}

		pt, err := d.Describe(ctx, findTable(t, d, "posts"))
		if err != nil {
			t.Fatal(err)
		}
		fk, ok := pt.ForeignKeyFor("user_id")
		if !ok || fk.RefTable.Name != "users" || fk.RefColumns[0] != "id" {
			t.Fatalf("fk = %+v", pt.ForeignKeys)
		}
		if fk.OnDelete != "CASCADE" {
			t.Errorf("on delete = %q", fk.OnDelete)
		}
		mt, err := d.Describe(ctx, findTable(t, d, "memberships"))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(mt.PrimaryKey(), ","); got != "user_id,team" {
			t.Errorf("composite pk = %q", got)
		}
	})

	users, _ := d.Describe(ctx, findTable(t, d, "users"))

	t.Run("select filter sort page", func(t *testing.T) {
		res, err := d.Select(ctx, users, Browse{Sort: []Sort{{Column: "name"}}})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Rows) != 4 {
			t.Fatalf("rows = %d", len(res.Rows))
		}
		res, err = d.Select(ctx, users, Browse{Sort: []Sort{{Column: "age", Desc: true}}, Filters: []Filter{{Column: "age", Op: OpNotNull}}})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(names(res, t), ","); got != "Grace,Ada,Linus" {
			t.Errorf("sorted = %s", got)
		}
		res, err = d.Select(ctx, users, Browse{Limit: 2, Offset: 2})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(names(res, t), ","); got != "Grace,alan" {
			t.Errorf("page = %s", got)
		}
		res, err = d.Select(ctx, users, Browse{Offset: 3})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Rows) != 1 {
			t.Errorf("offset without limit = %d rows", len(res.Rows))
		}

		cases := []struct {
			f    string
			want string
		}{
			{"age >= 36", "Ada,Grace"},
			{"age < 36", "Linus"},
			{"email is null", "Linus"},
			{"email not null", "Ada,Grace,alan"},
			{"name ~ AL", "alan"},
			{"email ~ example", "Ada,alan"},
			{"email !~ example", "Linus,Grace"},
			{"name ^ gr", "Grace"},
			{"name != Ada", "Linus,Grace,alan"},
			{"id = 2", "Linus"},
			{"age ~ 8", "Grace"},
		}
		for _, c := range cases {
			f, err := ParseFilter(c.f, []string{"id", "name", "email", "age"})
			if err != nil {
				t.Fatal(err)
			}
			res, err := d.Select(ctx, users, Browse{Filters: []Filter{f}})
			if err != nil {
				t.Fatalf("%s: %v", c.f, err)
			}
			if got := strings.Join(names(res, t), ","); got != c.want {
				t.Errorf("%s: got %s want %s", c.f, got, c.want)
			}
			n, err := d.Count(ctx, users, []Filter{f})
			if err != nil {
				t.Fatal(err)
			}
			if int(n) != len(res.Rows) {
				t.Errorf("%s: count %d != %d", c.f, n, len(res.Rows))
			}
		}
	})

	t.Run("values", func(t *testing.T) {
		res, err := d.Select(ctx, users, Browse{Filters: []Filter{{Column: "id", Op: OpEq, Value: "2"}}})
		if err != nil {
			t.Fatal(err)
		}
		if v := col(t, res, 0, "email"); !v.Null {
			t.Errorf("email should be NULL, got %+v", v)
		}
		if v := col(t, res, 0, "age"); v.Text != "17" {
			t.Errorf("age = %+v", v)
		}
		res, _ = d.Select(ctx, users, Browse{Filters: []Filter{{Column: "id", Op: OpEq, Value: "1"}}})
		var m map[string]any
		if err := json.Unmarshal([]byte(col(t, res, 0, "meta").Text), &m); err != nil || m["lang"] != "en" {
			t.Errorf("meta = %q (%v)", col(t, res, 0, "meta").Text, err)
		}
	})

	t.Run("apply", func(t *testing.T) {
		changes := []Change{
			{Kind: Update, Table: users.Table, Key: map[string]Value{"id": Text("2")}, Values: map[string]Value{"email": Text("linus@kernel.org"), "age": Text("18")}},
			{Kind: Update, Table: users.Table, Key: map[string]Value{"id": Text("1")}, Values: map[string]Value{"meta": Null}},
			{Kind: Insert, Table: users.Table, Values: map[string]Value{"name": Text("Barbara"), "age": Text("40")}},
			{Kind: Delete, Table: users.Table, Key: map[string]Value{"id": Text("4")}},
		}
		if err := d.Apply(ctx, changes); err != nil {
			t.Fatal(err)
		}
		res, err := d.Select(ctx, users, Browse{})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(names(res, t), ","); got != "Ada,Linus,Grace,Barbara" {
			t.Errorf("after apply = %s", got)
		}
		if v := col(t, res, 1, "email"); v.Text != "linus@kernel.org" {
			t.Errorf("email = %+v", v)
		}
		if v := col(t, res, 0, "meta"); !v.Null {
			t.Errorf("meta should be NULL now")
		}
		if v := col(t, res, 3, "active"); v.Null {
			t.Errorf("insert should take the default for active")
		}

		// A change that matches nothing rolls the whole batch back.
		bad := []Change{
			{Kind: Update, Table: users.Table, Key: map[string]Value{"id": Text("1")}, Values: map[string]Value{"name": Text("Augusta")}},
			{Kind: Delete, Table: users.Table, Key: map[string]Value{"id": Text("999")}},
		}
		if err := d.Apply(ctx, bad); err == nil {
			t.Fatal("expected error")
		}
		res, _ = d.Select(ctx, users, Browse{Filters: []Filter{{Column: "id", Op: OpEq, Value: "1"}}})
		if v := col(t, res, 0, "name"); v.Text != "Ada" {
			t.Errorf("rollback failed, name = %q", v.Text)
		}

		// Composite keys.
		mt, _ := d.Describe(ctx, findTable(t, d, "memberships"))
		err = d.Apply(ctx, []Change{{Kind: Update, Table: mt.Table,
			Key: map[string]Value{"user_id": Text("1"), "team": Text("eng")}, Values: map[string]Value{"role": Text("ic")}}})
		if err != nil {
			t.Fatal(err)
		}
		res, _ = d.Select(ctx, mt, Browse{Filters: []Filter{{Column: "team", Op: OpEq, Value: "eng"}}})
		if v := col(t, res, 0, "role"); v.Text != "ic" {
			t.Errorf("role = %+v", v)
		}
	})

	t.Run("preview", func(t *testing.T) {
		p := d.Preview(users, Change{Kind: Update, Table: users.Table, Key: map[string]Value{"id": Text("1")}, Values: map[string]Value{"name": Text("O'Brien"), "email": Null}})
		if !strings.Contains(p, "'O''Brien'") || !strings.Contains(p, "NULL") || !strings.HasPrefix(p, "UPDATE") {
			t.Errorf("preview = %s", p)
		}
	})

	t.Run("referencing", func(t *testing.T) {
		refs, err := d.Referencing(ctx, users.Table)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, r := range refs {
			got[r.Table.Name+"."+r.Columns[0]] = true
		}
		if !got["posts.user_id"] || !got["memberships.user_id"] || len(got) != 2 {
			t.Errorf("referencing = %v", got)
		}
	})

	t.Run("query", func(t *testing.T) {
		res, err := d.Query(ctx, "SELECT name, age FROM users WHERE age > 30 ORDER BY age;", 0)
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsQuery || len(res.Rows) != 3 || res.Rows[0][0].Text != "Ada" {
			t.Errorf("query = %+v", res)
		}
		res, err = d.Query(ctx, "UPDATE posts SET title = 'x' WHERE user_id = 1", 0)
		if err != nil {
			t.Fatal(err)
		}
		if res.IsQuery || res.Affected != 2 {
			t.Errorf("affected = %d", res.Affected)
		}
		res, err = d.Query(ctx, "SELECT * FROM posts", 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Rows) != 1 {
			t.Errorf("limit ignored: %d rows", len(res.Rows))
		}
		if _, err := d.Query(ctx, "SELECT * FROM nope", 0); err == nil {
			t.Error("expected error for missing table")
		}
	})

	t.Run("export", func(t *testing.T) {
		var buf bytes.Buffer
		e := NewExporter("json", &buf)
		kinds := make([]Kind, len(users.Columns))
		cols := make([]string, len(users.Columns))
		for i, c := range users.Columns {
			kinds[i], cols[i] = KindOf(c.Type), c.Name
		}
		if err := e.Begin(cols, kinds); err != nil {
			t.Fatal(err)
		}
		err := d.Each(ctx, users, Browse{Filters: []Filter{{Column: "name", Op: OpEq, Value: "Grace"}}}, e.Row)
		if err != nil {
			t.Fatal(err)
		}
		e.End()
		var out []map[string]any
		if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
			t.Fatalf("%v: %s", err, buf.String())
		}
		if len(out) != 1 || out[0]["age"] != float64(85) {
			t.Errorf("json = %s", buf.String())
		}
		if m, ok := out[0]["meta"].(map[string]any); !ok || m["rank"] != "admiral" {
			t.Errorf("meta not embedded: %s", buf.String())
		}

		buf.Reset()
		e = NewExporter("csv", &buf)
		e.Begin([]string{"a", "b"}, nil)
		e.Row(Row{Text("x,y"), Null})
		e.End()
		if buf.String() != "a,b\n\"x,y\",\n" {
			t.Errorf("csv = %q", buf.String())
		}
	})
}
