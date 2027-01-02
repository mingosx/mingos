package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/cli"
)

// line is a line of the screen; row says what is on it: the space at that index,
// or one of these.
type line struct {
	text string
	row  int
}

const (
	addRow       = -1 - iota // the line that makes a space
	noRow                    // nothing for the cursor or a click
	tabRow                   // the tabs
	languageRow              // the one of the settings page
	inputRow                 // where the location is typed
	componentRow             // the first component's; each next one's is one less
)

func plain(text string) line { return line{text, noRow} }

// The columns of a row that take a click: pointer, mark, name, then the value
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
	var cursor *tea.Cursor
	for y, l := range lines {
		text[y] = l.text
		// The terminal's own cursor stands where the typing goes, so that an input
		// method shows what it composes there. A steady one: Bubble Tea does not
		// put a blinking block back when it leaves.
		if l.row == inputRow {
			cursor = &tea.Cursor{Position: tea.Position{X: ansi.StringWidth(l.text), Y: y}}
		}
	}
	v := tea.NewView(strings.Join(text, "\n"))
	v.AltScreen, v.MouseMode, v.Cursor = true, tea.MouseModeCellMotion, cursor
	return v
}

// low says the window gives up its blank lines and headings before anything else.
func (m Model) low() bool { return m.height > 0 && m.height < 10 }

// screen is every line as shown: the tabs, the page, what is to be told and the
// keys. A page too long for the window scrolls, and what the keys are for stays
// in sight.
func (m Model) screen() []line {
	p := m.current()
	top, bottom := []line{plain(""), {m.tabLine(), tabRow}, plain("")}, []line{plain("")}
	if m.low() {
		top, bottom = top[1:2], nil
	}
	if m.notice != "" {
		told := m.wrapped(m.notice)
		if !m.low() {
			told = append(told, plain(""))
		}
		if m.height > 0 { // the cursor's row and the keys stay
			told = told[:min(len(told), max(m.height-len(top)-len(bottom)-2, 0))]
		}
		bottom = append(bottom, told...)
	}
	bottom = append(bottom, plain("  "+dim(m.keys(p))))
	body := p.lines()
	if m.height > 0 {
		body = m.scroll(body, p.focus, max(m.height-len(top)-len(bottom), 1))
	}
	lines := slices.Concat(top, body, bottom)
	for i := range lines {
		if m.width > 2 && ansi.StringWidth(lines[i].text) > m.width {
			// one column spare: some terminals draw the ellipsis two wide
			lines[i].text = ansi.Truncate(lines[i].text, m.width-1, "…")
		}
	}
	return lines
}

// tabs are the pages that have a tab now, in order. Drawing them, clicking one
// and the tab key all go by this.
func (m Model) tabs() []tab {
	all := []tab{spacesTab, componentsTab, settingsTab}
	if !m.has[spacecontract.Name] {
		return all[1:]
	}
	return all
}

// tabLine is the product and the tabs, each as wide whether it is the page
// shown or not.
func (m Model) tabLine() string {
	text := "  " + bold(cli.Product) + "  "
	for _, t := range m.tabs() {
		if name := m.say.tabs[t]; t == m.tab {
			text += reverse(bold(" "+name+" ")) + " "
		} else {
			text += " " + name + "  "
		}
	}
	return text
}

// tabAt is the page whose tab is at column x of that line, -1 when none is.
func (m Model) tabAt(x int) tab {
	left := ansi.StringWidth(cli.Product) + 4
	for _, t := range m.tabs() {
		right := left + ansi.StringWidth(m.say.tabs[t]) + 2
		if x >= left && x < right {
			return t
		}
		left = right + 1
	}
	return -1
}

// page is what one page has of its own. All else on the screen is the same on
// every page and does not ask which is shown.
type page struct {
	lines            func() []line // between the tabs and what is told
	focus            int           // the row that must stay in sight
	tool, act, other string        // the words for the keys that do something here
	press            func(key, typed string)
	paste            func(text string) // nil where nothing is typed
	back             func()            // what esc does in place of leaving; nil to leave
}

// current is the page on the screen: the one place that tells the pages apart.
func (m *Model) current() page {
	switch {
	case m.tab == settingsTab:
		return page{lines: m.settingsPage, focus: languageRow, act: m.say.change, press: func(key, _ string) {
			if key == "left" || key == "right" {
				m.turnLanguage()
			}
		}}
	case m.tab == componentsTab:
		return m.onComponents()
	case m.form != nil:
		p := page{lines: m.createPage, focus: inputRow, press: m.edit,
			paste: func(text string) { m.write(m.dropped(m.form.typed, text)) }}
		if m.form.says.acts() {
			p.act = m.say.confirm
		}
		if len(m.rows) > 0 { // with no space at all there is no list behind it
			p.back = func() { m.form = nil }
		}
		return p
	}
	p := page{lines: m.list, focus: m.cursor, press: m.pressList}
	switch {
	case m.cursor == addRow:
		p.act = m.say.add
	case m.rows[m.cursor].invalid():
		p.act, p.other = m.say.add, m.say.del
	case m.rows[m.cursor].Off:
		p.act = m.say.on
	default:
		p.act, p.other = m.say.open, m.say.off
		if len(m.tools) > 1 {
			p.tool = m.say.tool
		}
	}
	return p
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

// arrows are the columns where the two arrows beside a value start, in columns
// of these widths.
func arrows(nameWidth, valueWidth int) (left, right int) {
	left = nameColumn + nameWidth + nameGap
	return left, left + arrowWidth + valueWidth
}

// entry is a line the cursor can be on: pointer, mark, name, and a value centred
// between its arrows, which show when it can be switched here. The columns have
// set widths, and the value keeps its place with or without the arrows, so that
// nothing moves when a value changes or the cursor passes.
func entry(here bool, mark, name string, nameWidth int, value string, valueWidth int, switchable bool) string {
	pointer, gap := "  ", strings.Repeat(" ", nameWidth-ansi.StringWidth(name)+nameGap)
	if here {
		pointer, name = hot("❯")+" ", hot(name)
	}
	spare := valueWidth - ansi.StringWidth(value)
	before, after := strings.Repeat(" ", spare/2), strings.Repeat(" ", spare-spare/2) // the odd column on the right
	if here && switchable {
		value = dim("< ") + before + hot(value) + after + dim(" >")
	} else {
		value = "  " + before + dim(value) + after + "  "
	}
	return pointer + mark + " " + name + gap + value
}

// list is the line that makes a space and the spaces, one to a line, the
// invalid ones in a block of their own.
func (m Model) list() []line {
	add := "  + " + m.say.create
	if m.cursor == addRow {
		add = hot("❯") + " + " + hot(m.say.create)
	}
	lines := []line{{add, addRow}}
	name, tool := m.columns()
	for i, r := range m.rows {
		if r.invalid() && (i == 0 || !m.rows[i-1].invalid()) {
			lines = append(lines, plain(""), plain("  "+bold(m.say.invalid)))
		}
		lines = append(lines, line{m.row(i, name, tool), i})
	}
	return lines
}

// row is the line of the space at i, in columns of these widths.
func (m Model) row(i, nameWidth, toolWidth int) string {
	r, here := m.rows[i], i == m.cursor
	tool := ""
	if !r.invalid() && len(m.tools) > 0 {
		tool = m.tools[m.toolOf(r.ID)].Name
	}
	path := "   " + m.short(r.Path)
	if !here {
		path = dim(path)
	}
	switchable := tool != "" && !r.Off && len(m.tools) > 1
	return entry(here, mark(!r.Off && !r.invalid()), filepath.Base(r.Path), nameWidth, tool, toolWidth, switchable) + path
}

// mark shows what is there to be used and what is not.
func mark(on bool) string {
	if on {
		return green(bold("✔"))
	}
	return dim("○")
}

// short is path with the home written as ~.
func (m Model) short(path string) string {
	if rest, ok := strings.CutPrefix(path, filepath.Dir(m.own)+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}

// keys are those that do something on p. A narrow window gives up the switch of
// pages first, then the switch of tools, then the row's second key, then its
// main one; the one that leaves stays.
func (m Model) keys(p page) string {
	leave := m.say.quit
	if p.back != nil {
		leave = m.say.back
	}
	shown := slices.DeleteFunc([]string{m.say.tab, p.tool, p.act, p.other, leave}, func(k string) bool { return k == "" })
	for _, spare := range []string{m.say.tab, p.tool, p.other, p.act} {
		if m.width <= 0 || ansi.StringWidth("  "+strings.Join(shown, " · ")) <= m.width {
			break
		}
		shown = slices.DeleteFunc(shown, func(k string) bool { return k == spare })
	}
	return strings.Join(shown, " · ")
}

// scroll is the part of the page that fits into room lines, the row in focus
// near its middle. Its first and last line then say how many spaces are further
// up and down, unless there are too few lines to spare them.
func (m Model) scroll(body []line, focus, room int) []line {
	if len(body) <= room {
		return body
	}
	at := max(0, slices.IndexFunc(body, func(l line) bool { return l.row == focus }))
	first := min(max(at-room/2, 0), len(body)-room)
	shown := slices.Clone(body[first : first+room])
	if room >= 3 {
		if n := spaces(body[:first+1]); first > 0 && n > 0 {
			shown[0] = m.more("↑", n)
		}
		if n := spaces(body[first+room-1:]); first+room < len(body) && n > 0 {
			shown[room-1] = m.more("↓", n)
		}
	}
	return shown
}

// spaces counts those on lines.
func spaces(lines []line) int {
	n := 0
	for _, l := range lines {
		if l.row >= 0 {
			n++
		}
	}
	return n
}

// more stands for the n spaces out of sight.
func (m Model) more(arrow string, n int) line {
	return plain("  " + dim(arrow+" "+fmt.Sprintf(m.say.more, n)))
}

func bold(s string) string    { return "\x1b[1m" + s + "\x1b[22m" }
func dim(s string) string     { return "\x1b[2m" + s + "\x1b[22m" }
func reverse(s string) string { return "\x1b[7m" + s + "\x1b[27m" }
func green(s string) string   { return "\x1b[32m" + s + "\x1b[39m" }

// hot is what the cursor is on. Colours go by name alone, so that the
// terminal's own scheme decides what they look like.
func hot(s string) string { return "\x1b[36m" + bold(s) + "\x1b[39m" }
