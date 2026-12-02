# sheaf

A database client for your terminal. Browse tables, edit cells, run SQL and follow
foreign keys in a fast keyboard-first UI, without leaving the shell. Postgres,
MySQL and SQLite, one static binary.

Think Prisma Studio or Drizzle Studio, but in a terminal, built with
[Bubble Tea](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss).

![Browsing a table](docs/screenshots/01-browse.png)

## Try it in ten seconds

```sh
go install github.com/shubhxho/sheaf/cmd/sheaf@latest
sheaf demo
```

`sheaf demo` seeds a small shop database (customers, orders, 50k events, JSON
columns, a view) into your cache directory and opens it. Nothing else is touched.

## Features

**Browse**
- Sidebar with every table and view, row counts (estimated on Postgres), and fuzzy search (`/`).
- Virtualised grid: pages load lazily as you scroll, so a 50k-row table opens instantly.
- Column types under the header, right-aligned numbers, NULLs and defaults called out, resizable columns.
- Row detail view (`enter`) with pretty-printed, syntax-coloured JSON.
- Filters with column-name completion (`f`, e.g. `price > 200`, `email ~ gmail`, `notes is null`), quick "only / except this value" (`=` / `!`), multi-state sort (`s`).
- Follow foreign keys (`]`), jump back (`[`), and see rows in other tables that point at the current row (`r`).
- Structure tab: columns, types, nullability, defaults, keys, indexes and foreign keys.
- Mouse: click to select, wheel to scroll.

![Filter and sort](docs/screenshots/02-filter-sort.png)

![Row detail with JSON](docs/screenshots/03-row-detail.png)

**Edit safely**
- Edits, inserts and deletes are staged locally and shown inline (amber, green, red). Nothing touches the database until you review it.
- `ctrl+s` shows the exact SQL, then applies everything in a single transaction. If anything fails, nothing is written.
- Undo (`u`), discard everything (`U`), and a prompt before quitting with unsaved changes.
- Input is validated per column type before it is staged: integers, floats, booleans, JSON.
- Tables without a primary key and views are read-only, with a clear message, rather than guessing at which row you meant.
- `--read-only` refuses every write, including DML typed into the SQL tab.

![A staged edit](docs/screenshots/04-staged-edit.png)

![Reviewing the SQL before commit](docs/screenshots/05-commit-review.png)

![Rows staged for deletion](docs/screenshots/06-staged-delete.png)

**Query**
- SQL tab with syntax highlighting, multiple statements, timings, and query history (`ctrl+p`/`ctrl+n`, fuzzy search with `ctrl+f`).
- Export a table (with the active filters and sort) or a result set to CSV or JSON: `:export csv out.csv`.
- Copy a cell (`y`) or a row as JSON (`Y`) to the clipboard (OSC 52 over SSH).

![Structure tab](docs/screenshots/07-structure.png)

![SQL tab](docs/screenshots/08-sql.png)

**Connect**
- Postgres (uuid, enums, jsonb, arrays, timestamptz), MySQL and SQLite (pure Go, no CGo).
- Saved connections, a picker when you run `sheaf` with no arguments, and `$DATABASE_URL`.
- Passwords are redacted in listings; the config file is `0600`.

![Connection picker](docs/screenshots/00-picker.png)

![Postgres](docs/screenshots/11-postgres.png)

## Install

```sh
go install github.com/shubhxho/sheaf/cmd/sheaf@latest
```

or from a checkout:

```sh
git clone https://github.com/shubhxho/sheaf && cd sheaf
make build          # produces bin/sheaf
```

Requires Go 1.27 or newer. There are no other build dependencies.

## Usage

```sh
sheaf demo                              # try it on a seeded SQLite database
sheaf app.db                            # a SQLite file
sheaf postgres://me:pw@localhost/shop   # Postgres
sheaf mysql://me:pw@localhost:3306/shop # MySQL
sheaf -r postgres://…                   # read-only
sheaf -t orders postgres://…            # open on a table
sheaf --driver postgres --host db --user me --db shop   # password from $SHEAF_PASSWORD

sheaf conn add prod postgres://… --read-only
sheaf conn ls
sheaf conn rm prod
sheaf prod                              # open a saved connection by name
sheaf                                   # pick from saved connections
```

Config lives in `~/.config/sheaf/config.toml` (`$XDG_CONFIG_HOME` and
`$SHEAF_CONFIG_DIR` are honoured); query history sits next to it.

### Keys

Press `?` in the app for the full list.

| Keys | Action |
| --- | --- |
| `h j k l`, arrows, `gg`, `G`, `5G`, `0`, `$`, `ctrl+d/u` | move |
| `tab` · `/` · `1 2 3` · `ctrl+b` | switch pane · find table · Data/Structure/SQL · hide sidebar |
| `enter` | row detail |
| `i` `e` · `c` · `x` · `o` · `dd` | edit · clear and edit · NULL · add row · delete row |
| `u` · `U` · `ctrl+s` | undo · discard all · review and commit |
| `f` `F` · `=` `!` · `s` `S` | filter, clear · only/except this value · sort, clear |
| `]` `[` · `r` | follow FK, back · rows pointing here |
| `y` `Y` · `E` | copy cell, row as JSON · export |
| `:w` `:q` `:q!` `:e table` `:export csv f` | commands |
| SQL tab: `ctrl+r` · `ctrl+l` · `esc`/`i` | run · clear editor · leave/enter editor |

![Help](docs/screenshots/09-help.png)

![Read-only mode](docs/screenshots/10-read-only.png)

## How it works

```
cmd/sheaf         CLI: flags, saved connections, demo
internal/db       driver layer: dialects, introspection, paging, filters, staged changes, export
internal/ui       Bubble Tea model: grid, sidebar, structure, SQL pane, modals
internal/config   TOML config and query history
internal/demo     the seeded demo database
scripts/          pty driver and end-to-end check that also regenerates the screenshots
```

Everything dialect-specific (identifier quoting, placeholders, catalog queries,
type mapping) sits behind one `Dialect` interface in `internal/db`, so the UI is
the same for all three databases. Staged changes are plain values that render to
SQL for review and are applied in one transaction.

## Tests

```sh
make check          # go vet + go test ./...
```

- `internal/db`: one shared suite run against SQLite always, and against Postgres and
  MySQL when `SHEAF_TEST_POSTGRES` / `SHEAF_TEST_MYSQL` hold a DSN (CI sets both).
- `internal/ui`: drives the Bubble Tea model against a copy of the demo database: browsing,
  filter/sort, staging, commit, undo, insert/delete, read-only, SQL errors, foreign keys, tiny terminals.
- `scripts/ptycheck.py`: runs the **real binary in a pseudo-terminal**, types real keystrokes
  and mouse events, reads the screen back through a terminal emulator, checks the database
  afterwards, and writes `docs/screenshots/`.

```sh
pip install pyte pillow
make pty                                   # SQLite + saved connections + mouse + export
SHEAF_PTY_POSTGRES=postgres://… make pty   # also edits enum and jsonb columns on a live Postgres
```

## Known rough edges

- MySQL support is covered by the shared test suite but has had less hands-on use than SQLite and Postgres.
- Postgres row counts in the sidebar are planner estimates (shown with `~`), and are empty until the table has been analysed.
- Editing is cell-by-cell; there is no bulk update or paste of many rows.
- The SQL tab is a plain editor: no completion yet.
- Composite and non-unique "keys" are treated conservatively: tables without a usable primary key are read-only.

## License

MIT
