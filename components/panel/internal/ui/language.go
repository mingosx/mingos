package ui

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/mingosx/mingos/shared/settings"
)

// settingsPage is its one line, the language, in the same columns in both
// languages: the arrows stay where they were clicked when the language turns.
func (m Model) settingsPage() []line {
	name, value := languageColumns()
	return []line{{entry(true, " ", m.say.language, name, m.say.name, value, true), languageRow}}
}

func languageColumns() (name, value int) {
	for _, w := range []words{chinese, english} {
		name = max(name, ansi.StringWidth(w.language))
		value = max(value, ansi.StringWidth(w.name))
	}
	return name, value
}

// turnLanguage changes to the other language than the one on the screen, and
// writes that down. When it cannot be written the screen stays as it is.
func (m *Model) turnLanguage() {
	other := chinese
	if m.say.code == chinese.code {
		other = english
	}
	if err := settings.SetLanguage(m.own, other.code); err != nil {
		m.notice = m.explain(m.unreadable(m.say.badSettings, err))
		return
	}
	m.say = other
}
