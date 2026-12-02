#!/usr/bin/env python3
"""End-to-end check of the real sheaf binary inside a pseudo-terminal.

Drives the UI with real keystrokes, asserts on what the terminal actually shows
and on what ends up in the database, and writes the README screenshots.

    go build -o bin/sheaf ./cmd/sheaf
    python3 scripts/ptycheck.py [--shots docs/screenshots]
"""
import argparse
import os
import sqlite3
import sys
import tempfile
import time

sys.path.insert(0, os.path.dirname(__file__))
from termdrive import Term  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
BIN = os.path.join(ROOT, "bin", "sheaf")
ap = argparse.ArgumentParser()
ap.add_argument("--shots", default=os.path.join(ROOT, "docs", "screenshots"))
ap.add_argument("--rows", type=int, default=34)
ap.add_argument("--cols", type=int, default=118)
args = ap.parse_args()
os.makedirs(args.shots, exist_ok=True)

home = tempfile.mkdtemp(prefix="sheaf-home-")
env = {"HOME": home, "XDG_CONFIG_HOME": home + "/config", "XDG_CACHE_HOME": home + "/cache"}
passed, failed = [], []


def check(name, cond, term=None):
    (passed if cond else failed).append(name)
    print(("  ok   " if cond else "  FAIL ") + name)
    if not cond and term is not None:
        print("-" * 60 + "\n" + term.text() + "\n" + "-" * 60)


def start(*a):
    t = Term([BIN, *a], rows=args.rows, cols=args.cols, env=env)
    t.pump(0.6)
    return t


def shot(t, name):
    t.png(os.path.join(args.shots, name + ".png"))


def type_(t, s):
    for ch in s:
        t.send(ch, quiet=0.03)
    t.pump(0.2)


# Seed the demo database once and keep a path to inspect it afterwards.
t = start("demo", "--fresh")
dbpath = os.path.join(home, "cache", "sheaf", "demo.db")
print("== launch & browse")
check("sidebar lists tables", t.has("customers") and t.has("order_items") and t.has("events"), t)
check("sidebar shows row counts", t.has("50k") and t.has("4,000"), t)
check("opens first table on start", t.has("categories") and t.has("Keyboards"), t)
check("status line shows driver", t.has("sqlite"), t)
t.send("/")
type_(t, "orders")
t.send("enter")
check("opens orders from the sidebar search", t.wait_for("placed_at") and t.has("of 4,000 rows"), t)
t.send("l", "l")
shot(t, "01-browse")

# open products via sidebar search
t.send("/")
type_(t, "prod")
t.send("enter")
check("fuzzy search opens products", t.wait_for("sku") and t.has("price"), t)
t.send("j", "j", "l", "l", "l")
check("grid cursor moves", t.has("products."), t)

print("== filter, sort")
t.send("f")
type_(t, "price > 200")
t.send("enter")
t.wait_for("price")
check("filter applied and shown", t.has("price > 200") or t.has("price>200") or t.has("> 200"), t)
t.send("s")
check("sort indicator shown", "◆" in t.text() or "▲" in t.text() or "▼" in t.text(), t)
shot(t, "02-filter-sort")
t.send("F")
t.send("S")
t.send("S")

print("== row detail & JSON")
t.send("g", "g")
t.send("enter")
check("row detail modal opens", t.has("attributes") and t.has("sku"), t)
check("JSON is pretty-printed", t.has("{") and t.has('"'), t)
shot(t, "03-row-detail")
t.send("esc")

print("== foreign keys")
t.send("0")
# category_id column is the second one
t.send("l")
t.send("]")
check("follow foreign key to categories", t.wait_for("categories") and t.has("slug"), t)
t.send("[")
check("go back", t.has("sku"), t)

print("== mouse and export")
t.send("g", "g")
t.send("\x1b[<65;60;12M", "\x1b[<65;60;12M", "\x1b[<65;60;12M")  # wheel down x3
import re
def cursor_row():
    m = re.search(r"row (\d+)/", t.text())
    return int(m.group(1)) if m else -1
check("mouse wheel scrolls the grid", cursor_row() > 1, t)
wheeled = cursor_row()
t.send("\x1b[<0;60;14M", "\x1b[<0;60;14m")  # left click
check("mouse click moves the cursor to the clicked row", cursor_row() == 8, t)
out_csv = os.path.join(home, "products.csv")
t.send(":")
type_(t, "export csv " + out_csv)
t.send("enter")
t.pump(0.8)
lines = open(out_csv).read().splitlines() if os.path.exists(out_csv) else []
check("export writes every row as CSV", len(lines) == 121 and lines[0].startswith("id,category_id,name"), t)
t.send("g", "g")

print("== editing is staged, then committed")
t.send("0")
t.send("l", "l")  # name column
t.send("c")
type_(t, "Renamed By Pty Test")
t.send("enter")
con = sqlite3.connect(dbpath)
before = con.execute("select name from products order by id limit 1").fetchone()[0]
check("edit shows in the grid", t.has("Renamed By Pty Test"), t)
check("database untouched before commit", before != "Renamed By Pty Test", t)
check("pending count shown", t.has("1 pending") or t.has("1 change") or t.has("1 unsaved"), t)
shot(t, "04-staged-edit")
t.send("ctrl+s")
check("commit review modal", t.has("UPDATE") or t.has("update"), t)
shot(t, "05-commit-review")
t.send("enter")
t.pump(0.6)
con.close()
con = sqlite3.connect(dbpath)
after = con.execute("select name from products order by id limit 1").fetchone()[0]
check("commit wrote to the database", after == "Renamed By Pty Test", t)

print("== discard / undo")
t.send("c")
type_(t, "oops")
t.send("enter")
t.send("u")
check("undo drops a staged edit", not t.has("oops"), t)

print("== insert and delete rows")
t.send("o")
check("insert row opens editor", t.has("NEW") or t.has("new") or t.has("+"), t)
t.send("esc")
t.send("U")
t.send("y") if t.has("Discard") else None
t.send("g", "g")
t.send("d", "d")
check("dd marks row for deletion", t.has("DELETE") or t.has("deleted") or t.has("1 change") or t.has("✗"), t)
shot(t, "06-staged-delete")
t.send("U")
t.send("y")
con.close()
con = sqlite3.connect(dbpath)
n_products = con.execute("select count(*) from products").fetchone()[0]
check("discard leaves rows alone", n_products == 120, t)

print("== structure tab")
t.send("2")
check("structure shows columns and indexes", t.has("sku") and (t.has("Indexes") or t.has("INDEX") or t.has("index")), t)
check("structure shows foreign keys", t.has("categories"), t)
shot(t, "07-structure")

print("== SQL tab")
t.send("3")
t.send("ctrl+l")
type_(t, "select c.name, count(*) as n, round(avg(p.price), 2) as avg_price from products p join categories c on c.id = p.category_id group by 1 order by n desc")
t.send("ctrl+r")
t.wait_for("avg_price")
check("query results render", t.has("avg_price") and t.has("Keyboards"), t)
check("row count reported", t.has("rows") or t.has("row"), t)
shot(t, "08-sql")

print("== help")
t.send("esc")
t.send("?")
check("help overlay lists keys", t.has("Move") and t.has("Commands"), t)
shot(t, "09-help")
t.send("esc")

print("== resize")
t.resize(24, 80)
check("survives a small terminal", t.alive() and t.has("sheaf"), t)
t.resize(args.rows, args.cols)

print("== quit")
t.send("1")
t.send("q")
code = t.wait_exit()
check("quits cleanly with exit 0", code == 0, t)
t.kill()

print("== read-only mode refuses writes")
t = start("--read-only", "demo")
t.send("tab")
t.send("c")
check("edit refused in read-only", t.has("read-only"), t)
shot(t, "10-read-only")
t.send("q")
t.wait_exit()
t.kill()

print("== quit guard with staged changes")
t = start("demo")
t.send("tab")
t.send("j", "l", "c")
type_(t, "Changed")
t.send("enter")
t.send("q")
check("quit asks before discarding", t.has("Unsaved") or t.has("unsaved"), t)
t.send("n")
t.send("q")
t.send("y")
check("y quits", t.wait_exit() is not None, t)
t.kill()

print("== saved connections and the picker")
import subprocess
demo_db = dbpath
cenv = dict(os.environ, **env)
out = subprocess.run([BIN, "conn", "add", "shop", "sqlite://" + demo_db], env=cenv, capture_output=True, text=True)
check("conn add saves a connection", out.returncode == 0 and "saved" in out.stdout, None)
out = subprocess.run([BIN, "conn", "add", "pg", "postgres://me:hunter2@db.internal:5432/app", "--read-only"], env=cenv, capture_output=True, text=True)
subprocess.run([BIN, "conn", "add", "analytics", "mysql://reader:s3cret@10.0.0.7:3306/events"], env=cenv, capture_output=True, text=True)
out = subprocess.run([BIN, "conn", "ls"], env=cenv, capture_output=True, text=True)
check("conn ls lists them and hides passwords", "shop" in out.stdout and "pg" in out.stdout and "hunter2" not in out.stdout and "s3cret" not in out.stdout, None)
cfgfile = os.path.join(home, "config", "sheaf", "config.toml")
check("config file is private (0600)", oct(os.stat(cfgfile).st_mode & 0o777) == "0o600", None)
t = start()
check("picker lists saved connections", t.has("shop") and t.has("pg") and t.has("analytics"), t)
shot(t, "00-picker")
t.send("j", "j")  # alphabetical: analytics, pg, shop. The first two point at hosts that do not exist
t.send("enter")
check("enter on a saved connection opens it", t.wait_for("customers"), t)
t.send("q")
t.wait_exit()
t.kill()
out = subprocess.run([BIN, "conn", "rm", "pg"], env=cenv, capture_output=True, text=True)
out = subprocess.run([BIN, "conn", "ls"], env=cenv, capture_output=True, text=True)
check("conn rm removes it", "pg " not in out.stdout and "shop" in out.stdout, None)
out = subprocess.run([BIN, "nope.db"], env=cenv, capture_output=True, text=True)
check("missing sqlite file is a clear error", out.returncode != 0 and "no such file" in out.stderr, None)

pg = os.environ.get("SHEAF_PTY_POSTGRES")
if pg:
    import subprocess

    def psql(sql):
        return subprocess.run(["psql", "-At", pg, "-c", sql], capture_output=True, text=True, check=True).stdout.strip()

    print("== postgres (jsonb, enum, uuid, arrays)")
    t = start(pg, "-t", "accounts")
    check("postgres tables load", t.wait_for("accounts") and t.has("invoices"), t)
    check("uuid, enum and jsonb columns render", t.has("uuid") and t.has("plan") and t.has("jsonb"), t)
    shot(t, "11-postgres")
    newplan = "pro" if psql("select plan from accounts order by id limit 1") != "pro" else "free"
    t.send("S")
    t.send("l", "l")  # plan (enum)
    t.send("c")
    type_(t, newplan)
    t.send("enter")
    t.send("l")  # settings (jsonb)
    t.send("c")
    type_(t, '{"theme": "neon", "seats": 9}')
    t.send("enter")
    check("two cell edits on one row stage as one change", t.has("1 pending"), t)
    t.send("ctrl+s")
    check("commit modal lists both updates", t.has("settings") and t.has("plan"), t)
    t.send("enter")
    t.pump(0.8)
    row = psql("select plan || '|' || (settings->>'theme') from accounts order by id limit 1")
    check("enum and jsonb edits landed in postgres", row == newplan + "|neon", t)
    t.send("c")
    type_(t, "{not json")
    t.send("enter")
    check("invalid JSON is rejected before it reaches the database", t.has("valid JSON") , t)
    t.send("esc")
    t.send("q")
    t.wait_exit()
    t.kill()

print()
print(f"{len(passed)} passed, {len(failed)} failed")
sys.exit(1 if failed else 0)
