package ui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/shubhxho/sheaf/internal/db"
	"github.com/shubhxho/sheaf/internal/demo"
)

var templateDB string

// Seeding the demo database takes a moment, so do it once and copy it per test.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "sheaf-ui-test")
	if err != nil {
		panic(err)
	}
	templateDB = filepath.Join(dir, "template.db")
	if err := demo.Create(templateDB); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// harness drives the Bubble Tea model without a terminal: commands returned
// from Update are executed (batches included) and their messages fed back in.
type harness struct {
	t     *testing.T
	m     *Model
	depth int
	last  tea.Msg
}

func newHarness(t *testing.T, readOnly bool) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "demo.db")
	data, err := os.ReadFile(templateDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(context.Background(), path, readOnly)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	h := &harness{t: t, m: New(Options{DB: d, ReadOnly: readOnly})}
	h.send(tea.WindowSizeMsg{Width: 120, Height: 36})
	h.run(h.m.loadTables())
	return h
}

func (h *harness) send(msg tea.Msg) {
	_, cmd := h.m.Update(msg)
	h.run(cmd)
}

func (h *harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	h.depth++
	defer func() { h.depth-- }()
	if h.depth > 200 {
		h.t.Fatalf("command loop; last msg %T", h.last)
	}
	// Timers (flash-message expiry, blink, spinner) just sleep; a command that
	// hasn't answered quickly is one of those, so leave it.
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-ch:
	case <-time.After(150 * time.Millisecond):
		return
	}
	h.last = msg
	switch msg := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			h.run(c)
		}
	default:
		// Skip timers/blinkers: they never resolve in a test.
		if name := strings.ToLower(reflect.TypeOf(msg).String()); strings.Contains(name, "tick") || strings.Contains(name, "blink") || strings.Contains(name, "clearmsg") {
			return
		}
		h.send(msg)
	}
}

func (h *harness) keys(s ...string) {
	for _, k := range s {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEscape}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "ctrl+s":
			msg = tea.KeyMsg{Type: tea.KeyCtrlS}
		case "ctrl+l":
			msg = tea.KeyMsg{Type: tea.KeyCtrlL}
		case "ctrl+r":
			msg = tea.KeyMsg{Type: tea.KeyCtrlR}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		h.send(msg)
	}
}

func (h *harness) typ(s string) {
	for _, r := range s {
		h.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func (h *harness) view() string { return h.m.View() }

func (h *harness) open(table string) {
	h.t.Helper()
	h.run(h.m.runCommand("e " + table))
	if h.m.cur == nil || h.m.cur.table.Name != table {
		h.t.Fatalf("table %s not open:\n%s", table, h.view())
	}
}

func (h *harness) mustContain(s string) {
	h.t.Helper()
	if !strings.Contains(h.view(), s) {
		h.t.Fatalf("view does not contain %q:\n%s", s, h.view())
	}
}

func (h *harness) rowCountDB(table string) int64 {
	h.t.Helper()
	res, err := h.m.d.Query(context.Background(), "SELECT count(*) FROM "+table, 0)
	if err != nil {
		h.t.Fatal(err)
	}
	var n int64
	for _, c := range res.Rows[0][0].Text {
		n = n*10 + int64(c-'0')
	}
	return n
}

func TestSidebarAndFirstTable(t *testing.T) {
	h := newHarness(t, false)
	h.mustContain("customers")
	h.mustContain("order_items")
}

func TestOpenTableShowsRows(t *testing.T) {
	h := newHarness(t, false)
	h.open("categories")
	h.mustContain("Keyboards")
	h.mustContain("slug")
}

func TestFilterAndSort(t *testing.T) {
	h := newHarness(t, false)
	h.open("products")
	h.run(h.m.runCommand("filter price > 300"))
	if got := len(h.m.cur.filters); got != 1 {
		t.Fatalf("filters = %d", got)
	}
	h.mustContain("price > 300")
	h.run(h.m.runCommand("sort price desc"))
	if len(h.m.cur.sort) != 1 || !h.m.cur.sort[0].Desc {
		t.Fatalf("sort = %+v", h.m.cur.sort)
	}
	h.run(h.m.runCommand("nofilter"))
	if len(h.m.cur.filters) != 0 {
		t.Fatal("filters not cleared")
	}
}

func TestBadFilterShowsError(t *testing.T) {
	h := newHarness(t, false)
	h.open("products")
	h.run(h.m.runCommand("filter nosuchcol = 1"))
	if len(h.m.cur.filters) != 0 {
		t.Fatal("bad filter was added")
	}
}

func TestEditIsStagedThenCommitted(t *testing.T) {
	h := newHarness(t, false)
	h.open("categories")
	h.keys("l")      // name column
	h.keys("c")      // clear & edit
	h.typ("Gadgets") // new value
	h.keys("enter")  // stage
	if n := h.m.pendingCount(); n != 1 {
		t.Fatalf("pending = %d\n%s", n, h.view())
	}
	res, _ := h.m.d.Query(context.Background(), "SELECT name FROM categories WHERE id = 1", 0)
	if res.Rows[0][0].Text == "Gadgets" {
		t.Fatal("write happened before commit")
	}
	h.keys("ctrl+s")
	if h.m.modal != modalCommit {
		t.Fatalf("modal = %v", h.m.modal)
	}
	h.mustContain("UPDATE")
	h.keys("enter")
	res, _ = h.m.d.Query(context.Background(), "SELECT name FROM categories WHERE id = 1", 0)
	if res.Rows[0][0].Text != "Gadgets" {
		t.Fatalf("not committed: %v", res.Rows[0][0])
	}
	if h.m.pendingCount() != 0 {
		t.Fatal("stage not cleared after commit")
	}
}

func TestUndoAndDiscard(t *testing.T) {
	h := newHarness(t, false)
	h.open("categories")
	h.keys("l", "c")
	h.typ("X")
	h.keys("enter")
	h.keys("u")
	if h.m.pendingCount() != 0 {
		t.Fatal("undo did not drop the edit")
	}
	h.keys("x") // NULL not allowed on a NOT NULL column
	if h.m.pendingCount() != 0 {
		t.Fatal("NOT NULL column accepted NULL")
	}
}

func TestInsertAndDeleteRows(t *testing.T) {
	h := newHarness(t, false)
	h.open("categories")
	h.keys("o")
	// The id column is auto-generated, so the editor starts on name.
	h.typ("Toys")
	h.keys("tab")
	h.typ("toys")
	h.keys("enter")
	if n := h.m.pendingCount(); n != 1 {
		t.Fatalf("pending = %d\n%s", n, h.view())
	}
	h.keys("ctrl+s", "enter")
	if n := h.rowCountDB("categories"); n != 9 {
		t.Fatalf("rows after insert = %d", n)
	}
	// Delete the first row.
	h.keys("g", "g")
	h.keys("d", "d")
	h.keys("ctrl+s")
	h.mustContain("DELETE")
	h.keys("esc")
	h.keys("U", "y")
	if h.m.pendingCount() != 0 {
		t.Fatal("discard left changes behind")
	}
}

func TestReadOnlyRefusesEdits(t *testing.T) {
	h := newHarness(t, true)
	h.open("categories")
	h.keys("c")
	if h.m.editing {
		t.Fatal("editor opened on a read-only connection")
	}
	h.mustContain("read-only")
}

func TestViewsAreNotEditable(t *testing.T) {
	h := newHarness(t, false)
	h.open("customer_totals")
	h.keys("c")
	if h.m.editing {
		t.Fatal("view should not be editable")
	}
}

func TestSQLTabRunsQueries(t *testing.T) {
	h := newHarness(t, false)
	h.keys("3")
	h.keys("ctrl+l")
	h.typ("select name from categories order by name desc")
	h.keys("ctrl+r")
	h.mustContain("Storage")
	h.mustContain("8 rows")
}

func TestSQLTabShowsErrors(t *testing.T) {
	h := newHarness(t, false)
	h.keys("3")
	h.keys("ctrl+l")
	h.typ("selct 1")
	h.keys("ctrl+r")
	h.mustContain("syntax error")
}

func TestStructureTab(t *testing.T) {
	h := newHarness(t, false)
	h.open("products")
	h.keys("2")
	h.mustContain("category_id")
	h.mustContain("Foreign keys")
}

func TestFollowForeignKey(t *testing.T) {
	h := newHarness(t, false)
	h.open("products")
	h.keys("l") // category_id
	h.keys("]")
	if h.m.cur.table.Name != "categories" {
		t.Fatalf("followed to %s", h.m.cur.table.Name)
	}
	h.keys("[")
	if h.m.cur.table.Name != "products" {
		t.Fatalf("back to %s", h.m.cur.table.Name)
	}
}

func TestQuitGuard(t *testing.T) {
	h := newHarness(t, false)
	h.open("categories")
	h.keys("l", "c")
	h.typ("Y")
	h.keys("enter")
	h.keys("q")
	if h.m.modal != modalQuit {
		t.Fatal("quit with staged changes should ask first")
	}
}

func TestTinyTerminalDoesNotPanic(t *testing.T) {
	h := newHarness(t, false)
	h.open("products")
	for _, sz := range [][2]int{{20, 6}, {40, 10}, {80, 24}, {200, 60}} {
		h.send(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		_ = h.view()
		h.keys("?")
		_ = h.view()
		h.keys("esc")
	}
}

func TestFitANSI(t *testing.T) {
	for _, tc := range []struct {
		in   string
		w    int
		want int
	}{{"abc", 6, 6}, {"abcdefgh", 4, 4}, {"日本語", 4, 4}, {"", 3, 3}} {
		if got := ansi.StringWidth(fitANSI(tc.in, tc.w)); got != tc.want {
			t.Errorf("fitANSI(%q,%d) width = %d, want %d", tc.in, tc.w, got, tc.want)
		}
	}
}

func TestOverlayKeepsSize(t *testing.T) {
	bg := strings.Repeat(strings.Repeat(".", 30)+"\n", 9) + strings.Repeat(".", 30)
	out := overlay(bg, "┌──┐\n│hi│\n└──┘", 30, 10)
	lines := strings.Split(out, "\n")
	if len(lines) != 10 {
		t.Fatalf("lines = %d", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 30 {
			t.Errorf("line %d width = %d", i, w)
		}
	}
	if !strings.Contains(out, "│hi│") {
		t.Fatal("modal missing")
	}
}
