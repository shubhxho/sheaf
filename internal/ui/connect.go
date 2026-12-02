package ui

import (
	"context"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/shubhxho/sheaf/internal/config"
	"github.com/shubhxho/sheaf/internal/db"
)

// connectState is the picker shown when sheaf starts without a target.
type connectState struct {
	conns  []config.Connection
	cursor int
	input  textinput.Model
	typing bool
	busy   bool
	err    string
}

func newConnectState(conns []config.Connection) connectState {
	in := newInput("› ", "postgres://user:pass@localhost/db · mysql://… · ./app.db")
	cs := connectState{conns: conns, input: in}
	if len(conns) == 0 {
		cs.typing = true
		cs.input.Focus()
	}
	return cs
}

func (m *Model) connectTo(dsn string, readOnly bool) tea.Cmd {
	m.connect.busy = true
	m.connect.err = ""
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		d, err := db.Open(ctx, dsn, readOnly)
		return connectedMsg{d: d, err: err}
	}
}

func (m *Model) connectKey(msg tea.KeyMsg) tea.Cmd {
	cs := &m.connect
	if cs.busy {
		if msg.String() == "ctrl+c" {
			return tea.Quit
		}
		return nil
	}
	switch msg.String() {
	case "ctrl+c":
		return tea.Quit
	case "esc":
		if cs.typing && len(cs.conns) > 0 {
			cs.typing = false
			cs.input.Blur()
			return nil
		}
		return tea.Quit
	case "tab":
		if len(cs.conns) > 0 {
			cs.typing = !cs.typing
			if cs.typing {
				return cs.input.Focus()
			}
			cs.input.Blur()
		}
		return nil
	case "enter":
		if cs.typing {
			if v := strings.TrimSpace(cs.input.Value()); v != "" {
				return m.connectTo(v, m.opt.ReadOnly)
			}
			return nil
		}
		if cs.cursor < len(cs.conns) {
			c := cs.conns[cs.cursor]
			return m.connectTo(c.DSN, m.opt.ReadOnly || c.ReadOnly)
		}
		return nil
	}
	if cs.typing {
		var cmd tea.Cmd
		cs.input, cmd = cs.input.Update(msg)
		return cmd
	}
	switch msg.String() {
	case "j", "down":
		cs.cursor = min(cs.cursor+1, len(cs.conns)-1)
	case "k", "up":
		cs.cursor = max(cs.cursor-1, 0)
	case "q":
		return tea.Quit
	case "/", "i", "n":
		cs.typing = true
		return cs.input.Focus()
	}
	return nil
}

func (m *Model) connectView() string {
	cs := &m.connect
	st := &m.st
	w := min(76, m.w-4)
	logo := st.logo.Render("❖ sheaf") + st.modalDim.Render("  a database client for your terminal")
	var lines []string
	lines = append(lines, logo, "")
	if len(cs.conns) > 0 {
		lines = append(lines, st.paneTitle.Render("SAVED CONNECTIONS"), "")
		for i, c := range cs.conns {
			label := fit(c.Name, 18)
			dsn := redact(c.DSN)
			ro := ""
			if c.ReadOnly {
				ro = " " + st.pillRO.Render("RO")
			}
			if i == cs.cursor && !cs.typing {
				lines = append(lines, st.sideItemCursor.Render(" ▸ "+label+" "+fit(dsn, w-28))+ro)
			} else {
				lines = append(lines, "   "+st.sideItem.Render(label)+" "+st.modalDim.Render(fit(dsn, w-28))+ro)
			}
		}
		lines = append(lines, "")
	}
	lines = append(lines, st.paneTitle.Render("CONNECTION STRING"))
	cs.input.Width = w - 8
	lines = append(lines, cs.input.View(), "")
	switch {
	case cs.busy:
		lines = append(lines, m.spin.View()+" connecting…")
	case cs.err != "":
		lines = append(lines, lipgloss.NewStyle().Width(w-4).Render(st.msgError.Render("✗ "+cs.err)))
	default:
		hint := "enter connect · esc quit"
		if len(cs.conns) > 0 {
			hint = "enter connect · tab switch list/input · j/k move · esc quit"
		}
		lines = append(lines, st.modalDim.Render(hint))
	}
	card := st.modal.Width(w).Padding(1, 2).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, card)
}

// redact hides the password in a URL-style DSN.
func redact(dsn string) string {
	at := strings.LastIndex(dsn, "@")
	scheme := strings.Index(dsn, "://")
	if at < 0 || scheme < 0 || at < scheme {
		return dsn
	}
	userinfo := dsn[scheme+3 : at]
	if i := strings.Index(userinfo, ":"); i >= 0 {
		return dsn[:scheme+3] + userinfo[:i] + ":•••" + dsn[at:]
	}
	return dsn
}
