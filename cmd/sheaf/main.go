// Command sheaf is a terminal database client for Postgres, MySQL and SQLite.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/shubhxho/sheaf/internal/config"
	"github.com/shubhxho/sheaf/internal/db"
	"github.com/shubhxho/sheaf/internal/demo"
	"github.com/shubhxho/sheaf/internal/ui"
)

var version = "dev"

const usage = `sheaf: browse and edit databases in your terminal.

Usage:
  sheaf [flags] <connection>        open a DSN, a .db file or a saved connection
  sheaf [flags]                     pick from saved connections ($DATABASE_URL if set)
  sheaf demo [--fresh]              open a seeded SQLite shop database
  sheaf conn add <name> <dsn> [--read-only]
  sheaf conn ls
  sheaf conn rm <name>

Connections:
  postgres://user:pass@host:5432/db?sslmode=disable
  mysql://user:pass@host:3306/db
  sqlite:///abs/path.db, ./relative.db

Flags:
  -r, --read-only     refuse all writes (edits, inserts, deletes, DML in the SQL tab)
  -t, --table NAME    open this table on start
      --driver NAME   postgres, mysql or sqlite (with the flags below instead of a DSN)
      --host, --port, --user, --db
                      connection parts; the password comes from $SHEAF_PASSWORD
      --page-size N   rows fetched per page (default 200)
  -v, --version       print the version
`

type opts struct {
	readOnly bool
	table    string
	driver   string
	host     string
	port     string
	user     string
	dbname   string
	pageSize int
	version  bool
	fresh    bool
}

func parse(args []string) (opts, []string, error) {
	var o opts
	fs := flag.NewFlagSet("sheaf", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	fs.BoolVar(&o.readOnly, "read-only", false, "")
	fs.BoolVar(&o.readOnly, "r", false, "")
	fs.StringVar(&o.table, "table", "", "")
	fs.StringVar(&o.table, "t", "", "")
	fs.StringVar(&o.driver, "driver", "", "")
	fs.StringVar(&o.host, "host", "", "")
	fs.StringVar(&o.port, "port", "", "")
	fs.StringVar(&o.user, "user", "", "")
	fs.StringVar(&o.dbname, "db", "", "")
	fs.IntVar(&o.pageSize, "page-size", 0, "")
	fs.BoolVar(&o.version, "version", false, "")
	fs.BoolVar(&o.version, "v", false, "")
	fs.BoolVar(&o.fresh, "fresh", false, "")
	// Allow flags anywhere, e.g. `sheaf app.db -r`.
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return o, nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	return o, pos, nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "sheaf:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	o, pos, err := parse(args)
	if err != nil {
		return err
	}
	if o.version {
		fmt.Println("sheaf", version)
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if o.pageSize > 0 {
		cfg.PageSize = o.pageSize
	}

	var dsn string
	readOnly := o.readOnly
	switch {
	case len(pos) > 0 && pos[0] == "conn":
		return connCmd(cfg, pos[1:], o.readOnly)
	case len(pos) > 0 && pos[0] == "demo":
		path, err := demoPath(o.fresh)
		if err != nil {
			return err
		}
		dsn = path
	case len(pos) > 0 && pos[0] == "help":
		fmt.Print(usage)
		return nil
	case len(pos) > 0:
		if c, ok := cfg.Find(pos[0]); ok {
			dsn = c.DSN
			readOnly = readOnly || c.ReadOnly
		} else {
			dsn = pos[0]
		}
	case o.driver != "":
		dsn = flagDSN(o)
	case os.Getenv("DATABASE_URL") != "" && len(cfg.Connections) == 0:
		dsn = os.Getenv("DATABASE_URL")
	}

	uiOpt := ui.Options{
		Connections: cfg.Connections,
		ReadOnly:    readOnly,
		PageSize:    cfg.PageSize,
		History:     config.LoadHistory(),
		Table:       o.table,
	}
	if dsn != "" {
		if c, err := db.ParseDSN(dsn); err == nil && c.Driver == "sqlite" {
			if _, err := os.Stat(c.Database); err != nil {
				return fmt.Errorf("%s: no such file", c.Database)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		d, err := db.Open(ctx, dsn, readOnly)
		cancel()
		if err != nil {
			return err
		}
		defer d.Close()
		uiOpt.DB = d
	} else if len(cfg.Connections) == 0 {
		fmt.Fprint(os.Stderr, usage)
		fmt.Fprintln(os.Stderr, "\nNo saved connections yet. Try `sheaf demo`, or pass a connection string.")
		return nil
	}

	m := ui.New(uiOpt)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err = p.Run()
	return err
}

func flagDSN(o opts) string {
	pw := os.Getenv("SHEAF_PASSWORD")
	switch o.driver {
	case "sqlite", "sqlite3":
		return "sqlite://" + o.dbname
	}
	u := url.URL{Scheme: o.driver, Host: o.host, Path: "/" + o.dbname}
	if u.Host == "" {
		u.Host = "localhost"
	}
	if o.port != "" {
		u.Host += ":" + o.port
	}
	if o.user != "" {
		if pw != "" {
			u.User = url.UserPassword(o.user, pw)
		} else {
			u.User = url.User(o.user)
		}
	}
	return u.String()
}

func demoPath(fresh bool) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	dir = filepath.Join(dir, "sheaf")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "demo.db")
	if _, err := os.Stat(path); err == nil && !fresh {
		return path, nil
	}
	fmt.Fprintln(os.Stderr, "seeding demo database at", path)
	if err := demo.Create(path); err != nil {
		return "", err
	}
	return path, nil
}

func connCmd(cfg *config.File, args []string, readOnly bool) error {
	if len(args) == 0 {
		args = []string{"ls"}
	}
	switch args[0] {
	case "ls", "list":
		if len(cfg.Connections) == 0 {
			fmt.Println("no saved connections (" + config.Path() + ")")
			return nil
		}
		for _, c := range cfg.Connections {
			ro := ""
			if c.ReadOnly {
				ro = "  [read-only]"
			}
			fmt.Printf("%-16s %s%s\n", c.Name, redact(c.DSN), ro)
		}
		return nil
	case "add", "save":
		if len(args) != 3 {
			return errors.New("usage: sheaf conn add <name> <dsn> [--read-only]")
		}
		if _, err := db.ParseDSN(args[2]); err != nil {
			return err
		}
		cfg.Upsert(config.Connection{Name: args[1], DSN: args[2], ReadOnly: readOnly})
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Printf("saved %q to %s\n", args[1], config.Path())
		return nil
	case "rm", "remove", "delete":
		if len(args) != 2 {
			return errors.New("usage: sheaf conn rm <name>")
		}
		if !cfg.Remove(args[1]) {
			return fmt.Errorf("no connection named %q", args[1])
		}
		return cfg.Save()
	}
	return fmt.Errorf("unknown conn command %q", args[0])
}

func redact(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil || u.User == nil {
		return dsn
	}
	if _, ok := u.User.Password(); ok {
		u.User = url.UserPassword(u.User.Username(), "xxx")
		return strings.Replace(u.String(), ":xxx@", ":•••@", 1)
	}
	return dsn
}
