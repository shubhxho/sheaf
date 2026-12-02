package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// fit truncates plain text to width (with an ellipsis) and pads it.
func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	w := runewidth.StringWidth(s)
	if w > width {
		return runewidth.Truncate(s, width, "…") + strings.Repeat(" ", max(0, width-runewidth.StringWidth(runewidth.Truncate(s, width, "…"))))
	}
	return s + strings.Repeat(" ", width-w)
}

// fitRight is fit with right alignment.
func fitRight(s string, width int) string {
	if width <= 0 {
		return ""
	}
	w := runewidth.StringWidth(s)
	if w > width {
		return runewidth.Truncate(s, width, "…")
	}
	return strings.Repeat(" ", width-w) + s
}

// fitANSI truncates styled text to width and pads with spaces.
func fitANSI(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > width {
		s = ansi.Truncate(s, width, "…")
	}
	if w := ansi.StringWidth(s); w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

// oneLine collapses whitespace that would break the grid.
func oneLine(s string) string {
	if !strings.ContainsAny(s, "\n\r\t") {
		return s
	}
	r := strings.NewReplacer("\r\n", "↵", "\n", "↵", "\r", "↵", "\t", "  ")
	return r.Replace(s)
}

// overlay draws fg centred on top of bg, dimming bg so the modal stands out.
func overlay(bg, fg string, width, height int) string {
	bgLines := strings.Split(bg, "\n")
	for len(bgLines) < height {
		bgLines = append(bgLines, "")
	}
	dim := lipgloss.NewStyle().Foreground(cLine)
	for i, l := range bgLines {
		bgLines[i] = dim.Render(ansi.Strip(l))
	}
	fgLines := strings.Split(fg, "\n")
	fw := lipgloss.Width(fg)
	x := max(0, (width-fw)/2)
	y := max(0, (height-len(fgLines))/2)
	for i, l := range fgLines {
		row := y + i
		if row >= len(bgLines) {
			break
		}
		base := fit(ansi.Strip(bgLines[row]), width)
		left := dim.Render(ansi.Truncate(base, x, ""))
		right := ""
		if rw := width - x - ansi.StringWidth(l); rw > 0 {
			right = dim.Render(ansi.TruncateLeft(base, x+ansi.StringWidth(l), ""))
		}
		bgLines[row] = left + l + right
	}
	return strings.Join(bgLines[:height], "\n")
}

// highlight marks the matched rune indexes of s.
func highlight(s string, idx []int, base, match lipgloss.Style) string {
	if len(idx) == 0 {
		return base.Render(s)
	}
	set := map[int]bool{}
	for _, i := range idx {
		set[i] = true
	}
	var b strings.Builder
	var run strings.Builder
	cur := false
	flush := func() {
		if run.Len() == 0 {
			return
		}
		if cur {
			b.WriteString(match.Render(run.String()))
		} else {
			b.WriteString(base.Render(run.String()))
		}
		run.Reset()
	}
	for i, r := range []rune(s) {
		_ = i
		m := set[byteIndex(s, i)]
		if m != cur {
			flush()
			cur = m
		}
		run.WriteRune(r)
	}
	flush()
	return b.String()
}

// byteIndex converts a rune index into the byte offset sahilm/fuzzy reports.
func byteIndex(s string, runeIdx int) int {
	n := 0
	for i := range s {
		if n == runeIdx {
			return i
		}
		n++
	}
	return len(s)
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// humanCount formats 12345 as 12,345.
func humanCount(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := []byte(strings.TrimSpace(ansi.Strip(itoa(n))))
	var out []byte
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

// shortCount formats 12345 as 12k.
func shortCount(n int64) string {
	switch {
	case n < 0:
		return "?"
	case n < 10000:
		return humanCount(n)
	case n < 1_000_000:
		return itoa(n/1000) + "k"
	default:
		return itoa(n/1_000_000) + "M"
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
