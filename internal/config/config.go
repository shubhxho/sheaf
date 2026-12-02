// Package config loads saved connections and keeps the query history.
package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Connection is a saved connection.
type Connection struct {
	Name     string `toml:"name"`
	DSN      string `toml:"dsn"`
	ReadOnly bool   `toml:"read_only,omitempty"`
}

// File is the on-disk config.
type File struct {
	Connections []Connection `toml:"connections"`
	// PageSize is how many rows are fetched per page (default 200).
	PageSize int `toml:"page_size,omitempty"`
}

// Dir returns the config directory, honouring $SHEAF_CONFIG_DIR and
// $XDG_CONFIG_HOME.
func Dir() string {
	if d := os.Getenv("SHEAF_CONFIG_DIR"); d != "" {
		return d
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "sheaf")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "sheaf")
}

// Path is the config file path.
func Path() string { return filepath.Join(Dir(), "config.toml") }

// Load reads the config; a missing file is not an error.
func Load() (*File, error) {
	f := &File{}
	_, err := toml.DecodeFile(Path(), f)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", Path(), err)
	}
	if f.PageSize <= 0 {
		f.PageSize = 200
	}
	return f, nil
}

// Save writes the config.
func (f *File) Save() error {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	sort.Slice(f.Connections, func(i, j int) bool {
		return strings.ToLower(f.Connections[i].Name) < strings.ToLower(f.Connections[j].Name)
	})
	tmp := Path() + ".tmp"
	w, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	out := *f
	if out.PageSize == 200 {
		out.PageSize = 0
	}
	if err := toml.NewEncoder(w).Encode(out); err != nil {
		w.Close()
		return err
	}
	w.Close()
	return os.Rename(tmp, Path())
}

// Find returns the saved connection with the given name.
func (f *File) Find(name string) (Connection, bool) {
	for _, c := range f.Connections {
		if strings.EqualFold(c.Name, name) {
			return c, true
		}
	}
	return Connection{}, false
}

// Upsert adds or replaces a connection by name.
func (f *File) Upsert(c Connection) {
	for i := range f.Connections {
		if strings.EqualFold(f.Connections[i].Name, c.Name) {
			f.Connections[i] = c
			return
		}
	}
	f.Connections = append(f.Connections, c)
}

// Remove deletes a connection by name and reports whether it existed.
func (f *File) Remove(name string) bool {
	for i := range f.Connections {
		if strings.EqualFold(f.Connections[i].Name, name) {
			f.Connections = append(f.Connections[:i], f.Connections[i+1:]...)
			return true
		}
	}
	return false
}

// History is a persisted list of SQL statements, newest last.
type History struct {
	path  string
	Items []string
}

const historyMax = 500

// LoadHistory reads the query history for a connection label.
func LoadHistory() *History {
	h := &History{path: filepath.Join(Dir(), "history.jsonl")}
	f, err := os.Open(h.path)
	if err != nil {
		return h
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var s string
		if json.Unmarshal(sc.Bytes(), &s) == nil && s != "" {
			h.Items = append(h.Items, s)
		}
	}
	if len(h.Items) > historyMax {
		h.Items = h.Items[len(h.Items)-historyMax:]
	}
	return h
}

// Add appends a statement (dropping an identical earlier entry) and saves.
func (h *History) Add(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	for i, it := range h.Items {
		if it == q {
			h.Items = append(h.Items[:i], h.Items[i+1:]...)
			break
		}
	}
	h.Items = append(h.Items, q)
	if len(h.Items) > historyMax {
		h.Items = h.Items[len(h.Items)-historyMax:]
	}
	if h.path == "" {
		return // in-memory history (tests, embedding)
	}
	_ = os.MkdirAll(filepath.Dir(h.path), 0o700)
	f, err := os.OpenFile(h.path+".tmp", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	w := bufio.NewWriter(f)
	for _, it := range h.Items {
		b, _ := json.Marshal(it)
		w.Write(b)
		w.WriteByte('\n')
	}
	w.Flush()
	f.Close()
	_ = os.Rename(h.path+".tmp", h.path)
}
