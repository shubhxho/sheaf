package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	d, err := Open(context.Background(), path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	runSuite(t, d)
}

func TestSQLiteReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ro.db")
	d, err := Open(context.Background(), path, false)
	if err != nil {
		t.Fatal(err)
	}
	setup(t, d)
	d.Close()

	ro, err := Open(context.Background(), path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	ctx := context.Background()
	if _, err := ro.Query(ctx, "SELECT count(*) FROM users", 0); err != nil {
		t.Fatalf("read should work: %v", err)
	}
	if _, err := ro.Query(ctx, "DELETE FROM users", 0); err == nil {
		t.Fatal("delete should fail on a read-only connection")
	}
	if err := ro.Apply(ctx, []Change{{Kind: Delete}}); err != ErrReadOnly {
		t.Fatalf("apply err = %v", err)
	}
}

// Postgres and MySQL run when a DSN is provided, e.g. by CI service
// containers or `make test-integration`.
func TestPostgres(t *testing.T) { integration(t, "SHEAF_TEST_POSTGRES") }
func TestMySQL(t *testing.T)    { integration(t, "SHEAF_TEST_MYSQL") }

func integration(t *testing.T, env string) {
	dsn := os.Getenv(env)
	if dsn == "" {
		t.Skipf("%s not set", env)
	}
	d, err := Open(context.Background(), dsn, false)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	runSuite(t, d)
}

func TestParseDSN(t *testing.T) {
	cases := []struct {
		in, driver, db, host, user string
	}{
		{"postgres://bob:pw@db.local:5433/shop?sslmode=disable", "postgres", "shop", "db.local", "bob"},
		{"postgresql://localhost/app", "postgres", "app", "localhost", ""},
		{"mysql://root:secret@127.0.0.1:3306/shop", "mysql", "shop", "127.0.0.1", "root"},
		{"sqlite:///tmp/x.db", "sqlite", "/tmp/x.db", "", ""},
		{"sqlite://rel.db", "sqlite", "rel.db", "", ""},
		{"./data/app.sqlite3", "sqlite", "./data/app.sqlite3", "", ""},
		{"file:foo.db?cache=shared", "sqlite", "foo.db", "", ""},
	}
	for _, c := range cases {
		cfg, err := ParseDSN(c.in)
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if cfg.Driver != c.driver || cfg.Database != c.db || cfg.Host != c.host || cfg.User != c.user {
			t.Errorf("%s: got %+v", c.in, cfg)
		}
	}
	for _, bad := range []string{"", "redis://x", "nonsense"} {
		if _, err := ParseDSN(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
	cfg, _ := ParseDSN("postgres://bob:hunter2@h/db")
	if l := cfg.Label(); l != "postgres · h/db" {
		t.Errorf("label = %q", l)
	}
}

func TestParseFilter(t *testing.T) {
	cols := []string{"Name", "price"}
	cases := map[string]Filter{
		"name = Bob":       {Column: "Name", Op: OpEq, Value: "Bob"},
		"price>=10":        {Column: "price", Op: OpGe, Value: "10"},
		"price != 3":       {Column: "price", Op: OpNe, Value: "3"},
		"name ~ 'a b'":     {Column: "Name", Op: OpContains, Value: "a b"},
		"name is null":     {Column: "Name", Op: OpIsNull},
		"name is not null": {Column: "Name", Op: OpNotNull},
		"name like foo":    {Column: "Name", Op: OpContains, Value: "foo"},
		"name !~ x":        {Column: "Name", Op: OpNotContain, Value: "x"},
	}
	for in, want := range cases {
		got, err := ParseFilter(in, cols)
		if err != nil || got != want {
			t.Errorf("%q: got %+v, %v", in, got, err)
		}
	}
	if _, err := ParseFilter("nope = 1", cols); err == nil {
		t.Error("unknown column should fail")
	}
	if _, err := ParseFilter("price ?? 1", cols); err == nil {
		t.Error("unknown op should fail")
	}
}

func TestKindOf(t *testing.T) {
	cases := map[string]Kind{
		"INTEGER": KindInt, "bigint": KindInt, "numeric(10,2)": KindFloat, "jsonb": KindJSON,
		"timestamp with time zone": KindTime, "boolean": KindBool, "tinyint(1)": KindBool,
		"varchar(20)": KindText, "uuid": KindUUID, "bytea": KindBytes,
	}
	for in, want := range cases {
		if got := KindOf(in); got != want {
			t.Errorf("%s = %v, want %v", in, got, want)
		}
	}
}
