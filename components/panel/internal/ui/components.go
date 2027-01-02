package ui

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"

	"github.com/charmbracelet/x/ansi"

	installcontract "github.com/mingosx/mingos/components/install/contract"
	panelcontract "github.com/mingosx/mingos/components/panel/contract"
	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/aitool"
)

// components are the optional components, in the order shown. A new one gets a
// line here.
var components = []struct {
	name   string
	called map[string]string // on the screen, by the language's code
}{
	{spacecontract.Name, map[string]string{"zh": "仓库", "en": "Spaces"}},
	{panelcontract.Name, map[string]string{"zh": "面板", "en": "Panel"}},
}

// registered says the component name is installed. Its manifest alone says so,
// to the installer too.
func (m Model) registered(name string) bool {
	_, err := os.Lstat(m.manifest(name))
	return !errors.Is(err, fs.ErrNotExist)
}

// componentsPage is the optional components, one to a line, ✔ those installed.
func (m Model) componentsPage() []line {
	width := 0
	for _, c := range components {
		width = max(width, ansi.StringWidth(c.called[m.say.code]))
	}
	lines := make([]line, len(components))
	for i, c := range components {
		note := ""
		if c.name == panelcontract.Name {
			note = m.say.inUse
		}
		text := entry(i == m.part, mark(m.has[c.name]), c.called[m.say.code], width, note, ansi.StringWidth(note), false)
		lines[i] = line{text, componentRow - i}
	}
	return lines
}

// onComponents is the components page: space installs or uninstalls the one the
// cursor is on, but for the panel, which is in use.
func (m *Model) onComponents() page {
	c, n := components[m.part], len(components)
	var word string
	var do func()
	switch {
	case c.name == panelcontract.Name:
	case m.has[c.name]:
		word, do = m.say.uninstall, func() { m.uninstall(c.name) }
	default:
		word, do = m.say.install, func() { m.install(c.name, c.called[m.say.code]) }
	}
	return page{lines: m.componentsPage, focus: componentRow - m.part, act: word, press: func(key, _ string) {
		switch {
		case key == "up":
			m.part = (m.part + n - 1) % n
		case key == "down":
			m.part = (m.part + 1) % n
		case key == "space" && do != nil:
			do()
		}
	}}
}

// uninstall has mingos-install take the component name away, then reads all
// anew, whether or not that worked, keeping only the page, the window and what
// is to be told.
func (m *Model) uninstall(name string) {
	r, err := m.ask(installcontract.Name, "uninstall", installcontract.Components, name)
	anew, unread := New(m.in)
	if unread != nil {
		m.notice = m.explain(cmp.Or(err, unread))
		return
	}
	anew.tab, anew.part, anew.width, anew.height = m.tab, m.part, m.width, m.height
	switch {
	case err != nil:
		anew.notice = anew.explain(err)
	case len(r.KeptDirs) > 0:
		anew.notice = fmt.Sprintf(anew.say.kept, anew.short(r.KeptDirs[0])) + anew.say.again
	default:
		anew.notice = anew.say.again
	}
	*m = anew
}

// install leaves the screen for the install line that adds the component. It
// brings the newest mingos, this panel too, so the panel is then opened anew.
func (m *Model) install(name, called string) {
	line := installcontract.InstallLineWith(name)
	argv := []string{"sh", "-c", line}
	if runtime.GOOS == "windows" {
		argv = []string{"powershell", "-NoProfile", "-Command", line}
	}
	argv[0] = aitool.Find(m.in.PathList, argv[0])
	failure := m.say.notInstalled
	failure.CheckHint = fmt.Sprintf(failure.CheckHint, line)
	m.start = &Start{
		Name:    called,
		Check:   argv,
		Says:    fmt.Sprintf(m.say.installing, called),
		Failure: failure,
		Installed: func() (string, bool) {
			panel, _ := m.program(panelcontract.Name) // "" does not start, and is told as that
			return panel, m.registered(name)
		},
	}
}
