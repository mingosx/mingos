package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/cli"
)

// line is a line of the screen; row is the space on it, -1 when there is none.
type line struct {
	text string
	row  int
}

func plain(text string) line { return line{text, -1} }

// The columns of a row that take a click: pointer, mark, name, then the tool
// between its arrows.
const (
	markColumn = 2
	nameColumn = markColumn + 2
	nameGap    = 3
	arrowWidth = 2
)

// View takes the whole window, so that a click is told where it was and what
// was on the screen before is there again afterwards.
func (m Model) View() tea.View {
	lines := m.screen()
	text := make([]string, len(lines))
	for i, l := range lines {
		text[i] = l.text
	}
	v := tea.NewView(strings.Join(text, "\n"))
	v.AltScreen, v.MouseMode = true, tea.MouseModeCellMotion
	return v
}

// screen is every line as shown: the tabs, the list, what is to be told and the
// keys. A list too long for the window scrolls with the cursor, and a low
// window gives up its blank lines before anything else.
func (m Model) screen() []line {
	tabs := plain("  " + bold(cli.Product) + "  " + reverse(bold(" "+m.say.spaces+" ")))
	top, bottom := []line{plain(""), tabs, plain("")}, []line{plain("")}
	low := m.height > 0 && m.height < 10
	if low {
		top, bottom = top[1:2], nil
	}
	if m.notice != "" {
		told := m.wrapped(m.notice)
		if !low {
			told = append(told, plain(""))
		}
		if m.height > 0 { // the cursor's row and the keys stay
			told = told[:min(len(told), max(m.height-len(top)-len(bottom)-2, 0))]
		}
		bottom = append(bottom, told...)
	}
	bottom = append(bottom, plain("  "+dim(m.keys())))
	list := m.list()
	if m.height > 0 {
		list = m.scroll(list, max(m.height-len(top)-len(bottom), 1))
	}
	lines := slices.Concat(top, list, bottom)
	for i := range lines {
		if m.width > 2 && ansi.StringWidth(lines[i].text) > m.width {
			// one column spare: some terminals draw the ellipsis two wide
			lines[i].text = ansi.Truncate(lines[i].text, m.width-1, "…")
		}
	}
	return lines
}

// wrapped is text as lines of the screen. A sentence is not cut off as a row
// is: its end may be what to do.
func (m Model) wrapped(text string) []line {
	if m.width > 2 {
		text = ansi.Wrap(text, m.width-2, "")
	}
	var lines []line
	for part := range strings.SplitSeq(text, "\n") {
		lines = append(lines, plain("  "+part))
	}
	return lines
}

// columns are the widths of the names and of the tools, the same on every row,
// so that nothing moves when a tool is changed.
func (m Model) columns() (name, tool int) {
	for _, r := range m.rows {
		name = max(name, ansi.StringWidth(filepath.Base(r.Path)))
	}
	for _, t := range m.tools {
		tool = max(tool, ansi.StringWidth(t.Name))
	}
	return name, tool
}

// arrows are the columns where the two arrows beside the tool start.
func (m Model) arrows() (left, right int) {
	name, tool := m.columns()
	left = nameColumn + name + nameGap
	return left, left + arrowWidth + tool
}

// list is the spaces, one to a line, the invalid ones in a block of their own.
func (m Model) list() []line {
	if len(m.rows) == 0 {
		return m.wrapped(fmt.Sprintf(m.say.none, contract.Name+" space new"))
	}
	var lines []line
	name, tool := m.columns()
	for i, r := range m.rows {
		if r.invalid() && (i == 0 || !m.rows[i-1].invalid()) {
			if i > 0 {
				lines = append(lines, plain(""))
			}
			lines = append(lines, plain("  "+bold(m.say.invalid)))
		}
		lines = append(lines, line{m.row(i, name, tool), i})
	}
	return lines
}

// row is the line of the space at i, in columns of these widths.
func (m Model) row(i, nameWidth, toolWidth int) string {
	r, here := m.rows[i], i == m.cursor
	name := filepath.Base(r.Path)
	gap := strings.Repeat(" ", nameWidth-ansi.StringWidth(name)+nameGap)
	pointer, mark := "  ", green(bold("✔"))
	if here {
		pointer, name = hot("❯")+" ", hot(name)
	}
	if r.Off || r.invalid() {
		mark = dim("○")
	}
	tool := strings.Repeat(" ", toolWidth+2*arrowWidth)
	if !r.invalid() && len(m.tools) > 0 {
		chosen := m.tools[m.toolOf(r.ID)].Name
		after := strings.Repeat(" ", toolWidth-ansi.StringWidth(chosen))
		if here && !r.Off && len(m.tools) > 1 {
			tool = dim("< ") + hot(chosen) + after + dim(" >")
		} else {
			tool = "  " + dim(chosen) + after + "  "
		}
	}
	path := "   " + m.short(r.Path)
	if !here {
		path = dim(path)
	}
	return pointer + mark + " " + name + gap + tool + path
}

// short is path with the home written as ~.
func (m Model) short(path string) string {
	if rest, ok := strings.CutPrefix(path, filepath.Dir(m.own)+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}

// keys are those that do something where the cursor is. A narrow window gives
// up the switch of tools first, then the row's second key, then its main one;
// the one that leaves stays.
func (m Model) keys() string {
	var tool, act, other string
	if m.cursor >= 0 {
		switch r := m.rows[m.cursor]; {
		case r.invalid():
			act, other = m.say.remake, m.say.del
		case r.Off:
			act = m.say.on
		default:
			act, other = m.say.open, m.say.off
			if len(m.tools) > 1 {
				tool = m.say.tool
			}
		}
	}
	shown := slices.DeleteFunc([]string{tool, act, other, m.say.quit}, func(k string) bool { return k == "" })
	for _, spare := range []string{tool, other, act} {
		if m.width <= 0 || ansi.StringWidth("  "+strings.Join(shown, " · ")) <= m.width {
			break
		}
		shown = slices.DeleteFunc(shown, func(k string) bool { return k == spare })
	}
	return strings.Join(shown, " · ")
}

// scroll is the part of the list that fits into room lines, the cursor near its
// middle. Its first and last line then say how many spaces are further up and
// down, unless there are too few lines to spare them.
func (m Model) scroll(list []line, room int) []line {
	if len(list) <= room {
		return list
	}
	at := max(0, slices.IndexFunc(list, func(l line) bool { return l.row >= 0 && l.row == m.cursor }))
	first := min(max(at-room/2, 0), len(list)-room)
	shown := slices.Clone(list[first : first+room])
	if room >= 3 && len(m.rows) > 0 {
		if first > 0 {
			shown[0] = m.more("↑", list[:first+1])
		}
		if first+room < len(list) {
			shown[room-1] = m.more("↓", list[first+room-1:])
		}
	}
	return shown
}

// more stands for hidden, the lines out of sight.
func (m Model) more(arrow string, hidden []line) line {
	n := 0
	for _, l := range hidden {
		if l.row >= 0 {
			n++
		}
	}
	return plain("  " + dim(arrow+" "+fmt.Sprintf(m.say.more, n)))
}

func bold(s string) string    { return "\x1b[1m" + s + "\x1b[22m" }
func dim(s string) string     { return "\x1b[2m" + s + "\x1b[22m" }
func reverse(s string) string { return "\x1b[7m" + s + "\x1b[27m" }
func green(s string) string   { return "\x1b[32m" + s + "\x1b[39m" }

// hot is what the cursor is on. Colours go by name alone, so that the
// terminal's own scheme decides what they look like.
func hot(s string) string { return "\x1b[36m" + bold(s) + "\x1b[39m" }
