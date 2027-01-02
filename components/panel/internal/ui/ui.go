// Package ui is the panel's screen: the list of spaces, what each key and click
// does there, and what is to be started once the screen is gone. It reads the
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

// Model is the screen and where its cursor is.
type Model struct {
	in     Input
	own    string // mingos's own directory
	say    words
	tools  []installed
	picked map[string]string // the program of the tool last chosen for a space, by ID
	rows   []row             // the spaces, the invalid ones last
	cursor int               // the row it is on; -1 on none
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
	m := Model{in: in, own: own, say: english, picked: map[string]string{}, cursor: -1}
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
	// The cursor opens on the space stood in, else the one left last, else the
	// first. Never on an invalid one: enter would make a space there.
	for _, id := range []string{here, last} {
		if i := m.index(id); i >= 0 && !m.rows[i].invalid() {
			m.cursor = i
			return m, nil
		}
	}
	if len(m.rows) > 0 && !m.rows[0].invalid() {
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
		cmd = m.press(msg.String())
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			cmd = m.press("up")
		case tea.MouseWheelDown:
			cmd = m.press("down")
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			cmd = m.click(msg.X, msg.Y)
		}
	}
	return m, cmd
}

// press does what key does where the cursor is.
func (m *Model) press(key string) tea.Cmd {
	m.notice = ""
	switch {
	case key == "ctrl+c" || key == "esc":
		return tea.Quit
	case key == "up":
		m.move(-1)
	case key == "down":
		m.move(1)
	case m.cursor >= 0:
		return m.act(m.rows[m.cursor], key)
	}
	return nil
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

// click moves the cursor to the row clicked on. On its mark it is space as
// well, and on an arrow beside the tool it is that arrow.
func (m *Model) click(x, y int) tea.Cmd {
	lines := m.screen()
	if y >= len(lines) || lines[y].row < 0 {
		return nil
	}
	was := m.cursor
	m.cursor, m.notice = lines[y].row, ""
	left, right := m.arrows()
	switch {
	case x == markColumn:
		return m.press("space")
	case was != m.cursor: // the arrows show on the cursor's row alone
	case x >= left && x < left+arrowWidth:
		return m.press("left")
	case x >= right && x < right+arrowWidth:
		return m.press("right")
	}
	return nil
}

// move steps the cursor, round from either end; from nowhere it goes to the
// first row, or the last.
func (m *Model) move(by int) {
	n := len(m.rows)
	if n == 0 {
		return
	}
	if m.cursor < 0 && by < 0 {
		m.cursor = 0
	}
	m.cursor = (m.cursor + by + n) % n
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
