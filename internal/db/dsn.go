package db

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib" // registers "pgx"
	_ "modernc.org/sqlite"             // registers "sqlite"
)

// Config is a parsed connection description.
type Config struct {
	Driver   string // postgres, mysql, sqlite
	Host     string
	Port     string
	User     string
	Password string
	Database string // database name, or file path for sqlite
	Params   url.Values
}

// ParseDSN accepts URLs like
//
//	postgres://user:pass@host:5432/db?sslmode=disable
//	mysql://user:pass@host:3306/db
//	sqlite:///abs/path.db, sqlite://rel.db, file:x.db
//
// and plain paths ending in .db, .sqlite or .sqlite3.
func ParseDSN(dsn string) (Config, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return Config{}, fmt.Errorf("empty connection string")
	}
	lower := strings.ToLower(dsn)
	switch {
	case strings.HasPrefix(lower, "sqlite:"), strings.HasPrefix(lower, "sqlite3:"), strings.HasPrefix(lower, "file:"):
		p := dsn[strings.Index(dsn, ":")+1:]
		p = strings.TrimPrefix(p, "//")
		params := url.Values{}
		if i := strings.Index(p, "?"); i >= 0 {
			params, _ = url.ParseQuery(p[i+1:])
			p = p[:i]
		}
		if p == "" {
			return Config{}, fmt.Errorf("sqlite: missing file path")
		}
		return Config{Driver: "sqlite", Database: p, Params: params}, nil
	case !strings.Contains(dsn, "://"):
		ext := strings.ToLower(filepath.Ext(dsn))
		if ext == ".db" || ext == ".sqlite" || ext == ".sqlite3" || ext == ".db3" {
			return Config{Driver: "sqlite", Database: dsn, Params: url.Values{}}, nil
		}
		return Config{}, fmt.Errorf("don't know how to connect to %q (try postgres://, mysql:// or a .db file)", dsn)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{Host: u.Hostname(), Port: u.Port(), Database: strings.TrimPrefix(u.Path, "/"), Params: u.Query()}
	if u.User != nil {
		cfg.User = u.User.Username()
		cfg.Password, _ = u.User.Password()
	}
	switch u.Scheme {
	case "postgres", "postgresql", "pg":
		cfg.Driver = "postgres"
	case "mysql", "mariadb":
		cfg.Driver = "mysql"
	default:
		return Config{}, fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	return cfg, nil
}

// Label is a short description for the UI, without the password.
func (c Config) Label() string {
	switch c.Driver {
	case "sqlite":
		return "sqlite · " + filepath.Base(c.Database)
	default:
		host := c.Host
		if host == "" {
			host = "localhost"
		}
		if c.Port != "" {
			host += ":" + c.Port
		}
		return fmt.Sprintf("%s · %s/%s", c.Driver, host, c.Database)
	}
}

func (c Config) driverDSN(readOnly bool) (driver, dsn string, d Dialect) {
	switch c.Driver {
	case "postgres":
		u := url.URL{Scheme: "postgres", Host: c.Host, Path: "/" + c.Database, RawQuery: c.Params.Encode()}
		if c.Port != "" {
			u.Host += ":" + c.Port
		}
		if c.User != "" {
			if c.Password != "" {
				u.User = url.UserPassword(c.User, c.Password)
			} else {
				u.User = url.User(c.User)
			}
		}
		return "pgx", u.String(), postgres{}
	case "mysql":
		mc := mysql.NewConfig()
		mc.User = c.User
		mc.Passwd = c.Password
		mc.DBName = c.Database
		host := c.Host
		if host == "" {
			host = "127.0.0.1"
		}
		port := c.Port
		if port == "" {
			port = "3306"
		}
		if strings.HasPrefix(host, "/") {
			mc.Net, mc.Addr = "unix", host
		} else {
			mc.Net, mc.Addr = "tcp", host+":"+port
		}
		mc.ParseTime = true
		mc.ClientFoundRows = true // affected rows = matched rows, so Apply can verify updates
		for k, v := range c.Params {
			if len(v) > 0 {
				if mc.Params == nil {
					mc.Params = map[string]string{}
				}
				mc.Params[k] = v[0]
			}
		}
		return "mysql", mc.FormatDSN(), mysqlDialect{}
	default:
		params := url.Values{}
		for k, v := range c.Params {
			params[k] = v
		}
		params.Add("_pragma", "busy_timeout(5000)")
		if readOnly {
			params.Set("mode", "ro")
		}
		return "sqlite", "file:" + c.Database + "?" + params.Encode(), sqlite{}
	}
}
