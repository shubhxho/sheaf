package ui

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"github.com/shubhxho/sheaf/internal/db"
)

// renderStructure draws columns, indexes and foreign keys of a table.
func renderStructure(st *styles, ti *db.TableInfo, refs []db.ForeignKey, width int) string {
	var out []string
	section := func(title, sub string) {
		out = append(out, "", " "+st.modalTitle.Render(title)+"  "+st.modalDim.Render(sub))
	}
	mk := func(headers []string, rows [][]string, colStyle func(row, col int) lipgloss.Style) string {
		t := table.New().
			Border(lipgloss.RoundedBorder()).
			BorderStyle(st.grid).
			Headers(headers...).
			Rows(rows...).
			StyleFunc(func(row, col int) lipgloss.Style {
				if row == table.HeaderRow {
					return st.header.Padding(0, 1)
				}
				return colStyle(row, col).Padding(0, 1)
			})
		if width > 20 {
			t = t.Width(min(width-2, lipgloss.Width(t.Render())))
		}
		return lipgloss.NewStyle().MarginLeft(1).Render(t.Render())
	}

	kind := "table"
	if ti.Table.Kind == "view" {
		kind = "view"
	}
	section(ti.Table.ID(), kind+" · "+itoa(int64(len(ti.Columns)))+" columns")

	var rows [][]string
	for _, c := range ti.Columns {
		key := ""
		if c.PK {
			key = "◆ PK"
		}
		if fk, ok := ti.ForeignKeyFor(c.Name); ok {
			if key != "" {
				key += " "
			}
			key += "↗ " + fk.RefTable.Name + "." + fk.RefColumns[0]
		}
		null := "not null"
		if c.Nullable {
			null = "null"
		}
		def := ""
		if c.Default != nil {
			def = *c.Default
		}
		if c.AutoIncrement && def == "" {
			def = "auto"
		}
		rows = append(rows, []string{c.Name, c.Type, null, def, key})
	}
	out = append(out, mk([]string{"column", "type", "nullable", "default", "keys"}, rows, func(row, col int) lipgloss.Style {
		switch col {
		case 0:
			if ti.Columns[row].PK {
				return st.header
			}
			return st.cell
		case 1:
			return st.number
		case 2:
			if ti.Columns[row].Nullable {
				return st.modalDim
			}
			return st.timeVal
		case 3:
			return st.jsonVal
		}
		return st.uuidVal
	}))

	section("Indexes", itoa(int64(len(ti.Indexes))))
	if len(ti.Indexes) == 0 {
		out = append(out, st.modalDim.Render("   none"))
	} else {
		rows = nil
		for _, ix := range ti.Indexes {
			flags := ""
			switch {
			case ix.Primary:
				flags = "primary"
			case ix.Unique:
				flags = "unique"
			}
			rows = append(rows, []string{ix.Name, strings.Join(ix.Columns, ", "), flags})
		}
		out = append(out, mk([]string{"name", "columns", ""}, rows, func(row, col int) lipgloss.Style {
			if col == 2 {
				return st.timeVal
			}
			if col == 1 {
				return st.number
			}
			return st.cell
		}))
	}

	section("Foreign keys", itoa(int64(len(ti.ForeignKeys))))
	if len(ti.ForeignKeys) == 0 {
		out = append(out, st.modalDim.Render("   none"))
	} else {
		rows = nil
		for _, fk := range ti.ForeignKeys {
			rows = append(rows, []string{strings.Join(fk.Columns, ", "), "→ " + fk.RefTable.Name + "(" + strings.Join(fk.RefColumns, ", ") + ")", fk.OnDelete, fk.Name})
		}
		out = append(out, mk([]string{"columns", "references", "on delete", "name"}, rows, func(row, col int) lipgloss.Style {
			switch col {
			case 1:
				return st.uuidVal
			case 2:
				return st.timeVal
			case 3:
				return st.modalDim
			}
			return st.cell
		}))
	}

	section("Referenced by", itoa(int64(len(refs))))
	if len(refs) == 0 {
		out = append(out, st.modalDim.Render("   nothing points here"))
	} else {
		rows = nil
		for _, fk := range refs {
			rows = append(rows, []string{fk.Table.Name + "(" + strings.Join(fk.Columns, ", ") + ")", "→ " + strings.Join(fk.RefColumns, ", "), fk.OnDelete})
		}
		out = append(out, mk([]string{"from", "to", "on delete"}, rows, func(row, col int) lipgloss.Style {
			if col == 0 {
				return st.uuidVal
			}
			if col == 2 {
				return st.timeVal
			}
			return st.cell
		}))
	}
	return strings.Join(out, "\n")
}

// prettyJSON indents and colours a JSON document. ok is false if s isn't JSON.
func prettyJSON(st *styles, s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || (s[0] != '{' && s[0] != '[') || !json.Valid([]byte(s)) {
		return "", false
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(s), "", "  "); err != nil {
		return "", false
	}
	return colorJSON(st, buf.String()), true
}

func colorJSON(st *styles, s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '"':
			j := i + 1
			for j < len(rs) && rs[j] != '"' {
				if rs[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(rs) {
				j = len(rs) - 1
			}
			str := string(rs[i : j+1])
			k := j + 1
			for k < len(rs) && rs[k] == ' ' {
				k++
			}
			if k < len(rs) && rs[k] == ':' {
				b.WriteString(st.jsonKey.Render(str))
			} else {
				b.WriteString(st.jsonStr.Render(str))
			}
			i = j
		case r == '-' || unicode.IsDigit(r):
			j := i
			for j < len(rs) && strings.ContainsRune("-+.eE0123456789", rs[j]) {
				j++
			}
			b.WriteString(st.jsonNum.Render(string(rs[i:j])))
			i = j - 1
		case unicode.IsLetter(r):
			j := i
			for j < len(rs) && unicode.IsLetter(rs[j]) {
				j++
			}
			b.WriteString(st.jsonLit.Render(string(rs[i:j])))
			i = j - 1
		case strings.ContainsRune("{}[],:", r):
			b.WriteString(st.jsonPunct.Render(string(r)))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

var sqlKeywords = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`select from where and or not null is in like ilike between order by group having limit offset
		insert into values update set delete returning create table view index drop alter add column primary key foreign
		references join left right inner outer full cross on as distinct union all case when then else end with
		exists asc desc begin commit rollback count sum avg min max coalesce true false default unique cast
		explain analyze pragma show describe`) {
		sqlKeywords[k] = true
	}
}

// highlightSQL colours keywords, strings, numbers and comments.
func highlightSQL(st *styles, s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '-' && i+1 < len(rs) && rs[i+1] == '-':
			j := i
			for j < len(rs) && rs[j] != '\n' {
				j++
			}
			b.WriteString(st.sqlComment.Render(string(rs[i:j])))
			i = j - 1
		case r == '\'':
			j := i + 1
			for j < len(rs) {
				if rs[j] == '\'' {
					if j+1 < len(rs) && rs[j+1] == '\'' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			if j >= len(rs) {
				j = len(rs) - 1
			}
			b.WriteString(st.sqlString.Render(string(rs[i : j+1])))
			i = j
		case unicode.IsDigit(r) && (i == 0 || !isIdent(rs[i-1])):
			j := i
			for j < len(rs) && (unicode.IsDigit(rs[j]) || rs[j] == '.') {
				j++
			}
			b.WriteString(st.sqlNumber.Render(string(rs[i:j])))
			i = j - 1
		case isIdent(r):
			j := i
			for j < len(rs) && isIdent(rs[j]) {
				j++
			}
			w := string(rs[i:j])
			if sqlKeywords[strings.ToLower(w)] {
				b.WriteString(st.sqlKeyword.Render(w))
			} else {
				b.WriteString(st.cell.Render(w))
			}
			i = j - 1
		default:
			b.WriteString(st.modalDim.Render(string(r)))
		}
	}
	return b.String()
}

func isIdent(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// splitStatements splits on semicolons outside quotes and comments.
func splitStatements(s string) []string {
	var out []string
	var cur strings.Builder
	inS, inD, inLine := false, false, false
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case inLine:
			if r == '\n' {
				inLine = false
			}
		case inS:
			if r == '\'' {
				inS = false
			}
		case inD:
			if r == '"' || r == '`' {
				inD = false
			}
		case r == '-' && i+1 < len(rs) && rs[i+1] == '-':
			inLine = true
		case r == '\'':
			inS = true
		case r == '"' || r == '`':
			inD = true
		case r == ';':
			if t := strings.TrimSpace(cur.String()); t != "" {
				out = append(out, t)
			}
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	if t := strings.TrimSpace(cur.String()); t != "" && !onlyComments(t) {
		out = append(out, t)
	}
	return out
}

func onlyComments(s string) bool {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "--") {
			return false
		}
	}
	return true
}
