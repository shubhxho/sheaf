package config

import "testing"

func TestRoundTrip(t *testing.T) {
	t.Setenv("SHEAF_CONFIG_DIR", t.TempDir())
	f, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if f.PageSize != 200 || len(f.Connections) != 0 {
		t.Fatalf("defaults = %+v", f)
	}
	f.Upsert(Connection{Name: "prod", DSN: "postgres://x/y", ReadOnly: true})
	f.Upsert(Connection{Name: "local", DSN: "app.db"})
	f.Upsert(Connection{Name: "PROD", DSN: "postgres://x/z", ReadOnly: true})
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	g, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Connections) != 2 || g.Connections[0].Name != "local" {
		t.Fatalf("loaded = %+v", g.Connections)
	}
	c, ok := g.Find("prod")
	if !ok || c.DSN != "postgres://x/z" || !c.ReadOnly {
		t.Fatalf("find = %+v %v", c, ok)
	}
	if !g.Remove("local") || g.Remove("local") {
		t.Fatal("remove")
	}
}

func TestHistory(t *testing.T) {
	t.Setenv("SHEAF_CONFIG_DIR", t.TempDir())
	h := LoadHistory()
	h.Add("select 1")
	h.Add("select\n  2")
	h.Add("select 1")
	h2 := LoadHistory()
	if len(h2.Items) != 2 || h2.Items[1] != "select 1" || h2.Items[0] != "select\n  2" {
		t.Fatalf("history = %q", h2.Items)
	}
}
