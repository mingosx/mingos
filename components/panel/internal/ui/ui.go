// Package ui is the panel's screen: its pages, what each key and click does
// there, and what is to be started once the screen is gone. It reads the
// registry of spaces and changes it only by running mingos-space.
package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	tea "charm.land/bubbletea/v2"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/aitool"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/settings"
)

// Input is what the screen is built from.
type Input struct {
	spacecontract.Context
	Base basedir.Env
}

// Start is the tool the user chose, for once the screen is gone.
type Start struct {
	Name  string   // of the tool, as shown
	Path  string   // its program
	Dir   string   // the root of the space, where it starts
	Check []string // the user's command to run first, its program found; nil when there is none

	Failure FailureWords // to say if the tool does not start after all
}

// The pages, in the order of their tabs.
const (
	spacesTab = iota
	settingsTab
)

// Model is the screen and where its cursor is.
type Model struct {
	in     Input
	own    string // mingos's own directory
	say    words
	tools  []installed
	picked map[string]string // the program of the tool last chosen for a space, by ID
	tab    int               // the page shown
	rows   []row             // the spaces, the invalid ones last
	cursor int               // the row it is on, or addRow
	form   *form             // the create page, open in place of the list; nil when it is not
	notice string            // what is to be told, until the next key

	width, height int
	start         *Start
}

// installed is an AI tool on this computer.
type installed struct {
	aitool.Tool
	path string
}

// row is a space as listed.
type row struct {
	spacecontract.Space
	stale bool // found only as the one stood in: the registry has another place
}

// invalid says the space is not where the screen could enter it.
func (r row) invalid() bool { return r.Missing || r.Problem != "" }

// New reads what the screen shows first. It writes nothing.
func New(in Input) (Model, error) {
	own, err := basedir.Mingos(in.Base)
	if err != nil {
		return Model{}, cli.BaseDirUnknown(err)
	}
	set, _ := settings.Read(own) // a damaged file is told of when something is to be started
	m := Model{in: in, own: own, say: english, picked: map[string]string{}, cursor: addRow}
	if set.Lang(in.Env) == "zh" {
		m.say = chinese
	}
	for _, t := range aitool.Tools {
		if path := aitool.Find(in.PathList, t.Program); path != "" {
			m.tools = append(m.tools, installed{t, path})
		}
	}
	last := ""
	choices, _ := readChoices(ChoicesFile(own)) // what cannot be read counts as nothing chosen
	for _, c := range choices {
		m.picked[c.ID], last = c.Tool, c.ID
	}
	here, err := m.load()
	if err != nil {
		return Model{}, err
	}
	if len(m.rows) == 0 { // nothing to choose from yet: make one
		m.openForm(contract.Name)
		return m, nil
	}
	// The cursor opens on the space stood in, else the one left last, else the
	// first. Never on an invalid one: enter would make a space there.
	for _, id := range []string{here, last} {
		if i := m.index(id); i >= 0 && !m.rows[i].invalid() {
			m.cursor = i
			return m, nil
		}
	}
	if !m.rows[0].invalid() {
		m.cursor = 0
	}
	return m, nil
}

// Chosen is what is to be started, nil when the screen was only left.
func (m Model) Chosen() *Start { return m.start }

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		cmd = m.press(msg.String(), msg.Text)
	case tea.PasteMsg:
		if m.tab == spacesTab && m.form != nil {
			m.notice = ""
			m.write(m.dropped(m.form.typed, msg.Content))
		}
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			cmd = m.press("up", "")
		case tea.MouseWheelDown:
			cmd = m.press("down", "")
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			cmd = m.click(msg.X, msg.Y)
		}
	}
	return m, cmd
}

// press does what key does on the page shown; typed is the text it stands for,
// "" when none.
func (m *Model) press(key, typed string) tea.Cmd {
	m.notice = ""
	tabs := len(m.tabNames())
	switch {
	case key == "ctrl+c":
		return tea.Quit
	case key == "esc":
		return m.back()
	case key == "tab":
		m.tab = (m.tab + 1) % tabs
	case key == "shift+tab":
		m.tab = (m.tab + tabs - 1) % tabs
	case m.tab == settingsTab:
		if key == "left" || key == "right" {
			m.turnLanguage()
		}
	case m.form != nil:
		m.edit(key, typed)
	case key == "up":
		m.move(-1)
	case key == "down":
		m.move(1)
	case m.cursor != addRow:
		return m.act(m.rows[m.cursor], key)
	case key == "enter" || key == "space":
		m.openForm("")
	}
	return nil
}

// back leaves the create page for the list, and else the screen. With no space
// at all there is no list behind that page.
func (m *Model) back() tea.Cmd {
	if m.tab == spacesTab && m.form != nil && len(m.rows) > 0 {
		m.form = nil
		return nil
	}
	return tea.Quit
}

// act does what key does to the space r.
func (m *Model) act(r row, key string) tea.Cmd {
	switch {
	case r.invalid():
		switch key {
		case "enter", "space":
			m.remake(r)
		case "delete", "backspace": // the key marked delete on a Mac sends backspace
			m.change(r.ID, "remove", r.ID)
		}
	case key == "space" && r.Off:
		m.change(r.ID, "add", r.Path)
	case key == "space":
		m.change(r.ID, "remove", r.ID)
	case r.Off: // one switched off takes no other key: it is not to be entered
	case key == "left":
		m.turn(r.ID, -1)
	case key == "right":
		m.turn(r.ID, 1)
	case key == "enter":
		return m.open(r)
	}
	return nil
}

// click does what is drawn where it lands. A tab shows its page. A row takes
// the cursor, and there its mark is space; an arrow beside a value is that
// arrow key.
func (m *Model) click(x, y int) tea.Cmd {
	lines := m.screen()
	if y >= len(lines) {
		return nil
	}
	switch row := lines[y].row; {
	case row == tabRow:
		if i := m.tabAt(x); i >= 0 {
			m.tab, m.notice = i, ""
		}
	case row == languageRow:
		name, value := languageColumns()
		return m.arrow(x, name, value)
	case row == addRow || row >= 0:
		was := m.cursor
		m.cursor, m.notice = row, ""
		switch {
		case x == markColumn:
			return m.press("space", "")
		case was == row && row >= 0: // the arrows show on the cursor's row alone
			name, value := m.columns()
			return m.arrow(x, name, value)
		}
	}
	return nil
}

// arrow presses the arrow at column x, if one is there beside a value in
// columns of these widths.
func (m *Model) arrow(x, nameWidth, valueWidth int) tea.Cmd {
	left, right := arrows(nameWidth, valueWidth)
	switch {
	case x >= left && x < left+arrowWidth:
		return m.press("left", "")
	case x >= right && x < right+arrowWidth:
		return m.press("right", "")
	}
	return nil
}

// move steps the cursor, round from either end; the line that makes a space is
// the one above the first row.
func (m *Model) move(by int) {
	n := len(m.rows) + 1
	m.cursor = (m.cursor+1+by+n)%n - 1
}

// toolOf is the index of the space's tool: the one last chosen for it while
// that is installed, else the first.
func (m Model) toolOf(id string) int {
	return max(0, slices.IndexFunc(m.tools, func(t installed) bool { return t.Program == m.picked[id] }))
}

// turn gives the space the tool by places further round, and notes it down.
func (m *Model) turn(id string, by int) {
	if n := len(m.tools); n > 1 {
		m.remember(id, m.tools[(m.toolOf(id)+by+n)%n].Program)
	}
}

// open quits to start the space's tool, unless something that can be told
// here stands in the way.
func (m *Model) open(r row) tea.Cmd {
	start, err := m.prepare(r)
	if err != nil {
		m.notice = m.explain(err)
		return nil
	}
	m.start = start
	return tea.Quit
}

// prepare does all that can fail while the screen is there to say so.
func (m *Model) prepare(r row) (*Start, error) {
	if len(m.tools) == 0 {
		return nil, errors.New(m.say.noTool)
	}
	t := m.tools[m.toolOf(r.ID)]
	set, err := settings.Read(m.own)
	if err != nil {
		return nil, m.unreadable(m.say.badSettings, err)
	}
	start := &Start{Name: t.Name, Path: t.path, Dir: r.Path, Failure: m.say.failure}
	if check := set.BeforeStart[t.Program]; check != nil {
		program := aitool.Find(m.in.PathList, check[0])
		if program == "" {
			return nil, fmt.Errorf(m.say.noProgram, check[0])
		}
		start.Check = append([]string{program}, check[1:]...)
	}
	if err := os.Chdir(r.Path); err != nil {
		return nil, err
	}
	// Entering it is what writes the place a space was found in by standing there.
	if r.stale {
		if _, err := m.space("add", r.Path); err != nil {
			return nil, err
		}
	}
	m.remember(r.ID, t.Program)
	return start, nil
}

// index is the row of the space id, -1 when it is not listed.
func (m Model) index(id string) int {
	return slices.IndexFunc(m.rows, func(r row) bool { return r.ID == id })
}

// load reads the spaces anew and answers the ID of the one the user stands in,
// "" when in none.
func (m *Model) load() (string, error) {
	all, err := spacecontract.All(m.in.Base, m.in.Context)
	if err != nil {
		return "", err
	}
	here := m.standing()
	var good, invalid []row
	for _, s := range all {
		r := row{Space: s}
		if s.Missing && s.ID == here.ID {
			r.Path, r.Missing, r.stale = here.Path, false, true
		}
		switch {
		case !r.invalid():
			good = append(good, r)
		case !r.Off: // removed and gone is not listed: removing needs no record of its own
			invalid = append(invalid, r)
		}
	}
	m.rows = append(good, invalid...)
	return here.ID, nil
}

// standing is the space around the current directory, unless another space
// lies around that one; none when there is none or it cannot be told, as in a
// broken checkout.
func (m Model) standing() spacecontract.Space {
	if m.in.CwdErr == nil {
		if s, err := m.in.Enclosing(m.in.Cwd); err == nil && s.ID != "" {
			if outer, err := m.in.Enclosing(filepath.Dir(s.Path)); err == nil && outer.ID == "" {
				return s
			}
		}
	}
	return spacecontract.Space{}
}
