package main

import (
	"strings"
	"testing"
)

func TestParseAllowsFlagsAnywhere(t *testing.T) {
	o, pos, err := parse([]string{"app.db", "-r", "--table", "users", "--page-size", "50"})
	if err != nil {
		t.Fatal(err)
	}
	if !o.readOnly || o.table != "users" || o.pageSize != 50 {
		t.Fatalf("opts = %+v", o)
	}
	if len(pos) != 1 || pos[0] != "app.db" {
		t.Fatalf("pos = %v", pos)
	}
}

func TestFlagDSN(t *testing.T) {
	t.Setenv("SHEAF_PASSWORD", "p@ss/word")
	got := flagDSN(opts{driver: "postgres", host: "db.example", port: "6543", user: "me", dbname: "shop"})
	if !strings.HasPrefix(got, "postgres://me:p%40ss%2Fword@db.example:6543/shop") {
		t.Fatalf("dsn = %s", got)
	}
	if got := flagDSN(opts{driver: "sqlite", dbname: "/tmp/x.db"}); got != "sqlite:///tmp/x.db" {
		t.Fatalf("sqlite dsn = %s", got)
	}
}

func TestRedactHidesPasswords(t *testing.T) {
	got := redact("postgres://me:hunter2@host/db")
	if strings.Contains(got, "hunter2") {
		t.Fatalf("password leaked: %s", got)
	}
	if got := redact("sqlite:///tmp/x.db"); got != "sqlite:///tmp/x.db" {
		t.Fatalf("redact changed a plain dsn: %s", got)
	}
}
