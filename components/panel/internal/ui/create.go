package ui

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// form is the page a space is made on: a location, and what enter would do
// there.
type form struct {
	typed string // the location as on the screen
	says  verdict
	err   error // why the location cannot be looked at, when says is broken

	above  string // the folder above the location last looked at,
	inside bool   // and whether a space is around it
}

// verdict is what enter would do with a location.
type verdict int

const (
	unwritten verdict = iota // not a whole path yet
	nested                   // inside another space
	known                    // a space already
	unfit                    // where no space should be
	filled                   // a folder with things in it
	fresh                    // no folder there, or an empty one
	broken                   // it cannot be looked at
)

// acts says enter does something with such a location.
func (v verdict) acts() bool { return v == known || v == filled || v == fresh }

// openForm shows the create page, the folder name of the home written in.
func (m *Model) openForm(name string) {
	m.form = &form{}
	m.write("~" + string(filepath.Separator) + name)
}

// write puts location on the create page.
func (m *Model) write(location string) {
	f := m.form
	f.typed = location
	f.says, f.err = m.look(f)
}

// edit is a key on the create page.
func (m *Model) edit(key, typed string) {
	switch {
	case key == "enter":
		m.create()
	case key == "ctrl+u": // what cmd+delete sends in some terminals
		m.write("")
	case key == "backspace":
		if r := []rune(m.form.typed); len(r) > 0 {
			m.write(string(r[:len(r)-1]))
		}
	case typed != "":
		m.write(m.form.typed + typed)
	}
}

// create does what the page says enter will, after looking once more: what is
// there may have changed, and add is allowed where new is not. Asked first, it
// would write a space into a folder that new then refuses.
func (m *Model) create() {
	f := m.form
	f.above = ""
	m.write(f.typed)
	path, _ := m.whole(f.typed)
	var id string
	var err error
	switch f.says {
	case known:
		id, err = m.space("add", path)
	case filled:
		if id, err = m.space("add", path); err == nil {
			_, err = m.space("new", "--path", path)
		}
	case fresh:
		id, err = m.space("new", "--path", path)
	default:
		return
	}
	if id != "" { // registered: the list shows it, whether or not all else worked
		m.form = nil
	}
	m.reload(id, err)
}

// look says what enter would do at the location, writing nothing. It runs on
// every key typed, and asking what is around a folder can start git: the folder
// above is asked about once.
func (m Model) look(f *form) (verdict, error) {
	path, whole := m.whole(f.typed)
	// A file is no more a location than half a path is: a space is a folder.
	if info, err := os.Stat(path); !whole || err == nil && !info.IsDir() {
		return unwritten, nil
	}
	root, _, err := m.in.MainTree(path)
	if err != nil {
		return broken, err
	}
	role, id, err := spacecontract.ReadMark(root)
	if err != nil {
		return broken, err
	}
	if above := filepath.Dir(root); above != f.above {
		outer, err := m.in.Enclosing(above)
		if err != nil {
			return broken, err
		}
		f.above, f.inside = above, outer.ID != ""
	}
	_, suits, err := basedir.Check(m.in.Base, root)
	switch {
	case err != nil:
		return broken, cli.IOFailed("resolving", path, err)
	case f.inside || role != "" && role != spacecontract.Name:
		return nested, nil
	case id != "":
		return known, nil
	case !suits:
		return unfit, nil
	}
	entries, err := os.ReadDir(root)
	switch {
	case len(entries) > 0:
		return filled, nil
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return broken, cli.IOFailed("reading", root, err)
	}
	return fresh, nil
}

// whole is the path the location stands for, ~ being the home; false when it is
// not a whole one yet.
func (m Model) whole(location string) (string, bool) {
	if len(location) > 2 && location[0] == '~' && os.IsPathSeparator(location[1]) {
		location = filepath.Dir(m.own) + location[1:]
	}
	return location, filepath.IsAbs(location)
}

// dropped is the location once text has arrived in one piece, pasted or a
// folder dragged in, which a terminal does not tell apart. A whole path takes
// the place of what was there, anything else goes behind it.
func (m Model) dropped(had, text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	if path, whole := m.whole(unquoted(strings.TrimSpace(text))); whole {
		return m.short(filepath.Clean(path))
	}
	return had + text
}

// unquoted takes off what a terminal puts on a path dragged onto it: quotes
// around it, or, where the backslash does not separate names, one before each
// odd character.
func unquoted(s string) string {
	if n := len(s); n > 1 && (s[0] == '\'' || s[0] == '"') && s[n-1] == s[0] {
		return s[1 : n-1]
	}
	if os.PathSeparator == '\\' {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// createPage is the location, and below it what enter will do there.
func (m Model) createPage() []line {
	label := "  " + m.say.location + "   "
	typed := m.form.typed
	// A long location shows its end, where the typing is.
	if room := m.width - ansi.StringWidth(label) - 1; m.width > 0 && ansi.StringWidth(typed) > room {
		typed = ansi.TruncateLeft(typed, ansi.StringWidth(typed)-room+2, "…")
	}
	var says string
	if m.form.says == broken {
		says = m.explain(m.form.err)
	} else {
		says = m.say.verdicts[m.form.says]
	}
	input := line{label + hot(typed), inputRow}
	page := []line{input}
	if !m.low() {
		page = []line{plain("  " + bold(m.say.create)), plain(""), input, plain("")}
	}
	for _, l := range m.wrapped(says) {
		page = append(page, plain(dim(l.text)))
	}
	return page
}
