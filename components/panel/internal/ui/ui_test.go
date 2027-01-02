package ui_test

// The panel's screen on every system, given the messages a terminal would send;
// none is opened. The spaces are made by the real mingos-space in a temporary
// home. Of the screen only the marks and what is said beside them, the cursor,
// the names of folders, tools and pages, the keys at the bottom and one word
// that tells its language are read, never how a sentence is worded.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	installcontract "github.com/mingosx/mingos/components/install/contract"
	panelcontract "github.com/mingosx/mingos/components/panel/contract"
	"github.com/mingosx/mingos/components/panel/internal/ui"
	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) {
	code := testseal.Run(m)
	_ = os.RemoveAll(built)
	os.Exit(code)
}

var built string // the directory mingos-space and mingos-install are built in; "" before they are

var spaceProgram = sync.OnceValue(func() string {
	var err error
	if built, err = os.MkdirTemp("", "mingos-panel-ui-"); err != nil {
		panic(err)
	}
	cmd := exec.Command("go", "build", "-buildvcs=false", "-o", built+string(filepath.Separator),
		"github.com/mingosx/mingos/components/space/cmd/mingos-space", "github.com/mingosx/mingos/components/install/cmd/mingos-install")
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		panic(fmt.Sprintf("building mingos-space and mingos-install: %v\n%s", err, out))
	}
	return executable("mingos-space")
})

// executable is the program name in built, as go build names it.
func executable(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(built, name)
}

// world is a home with mingos-space registered, and a PATH with Git and two of
// the AI tools on it.
type world struct {
	*testing.T
	home, tools, path string
}

func newWorld(t *testing.T) world {
	t.Helper()
	program := spaceProgram() // before any change of directory: go is run in the module
	home, err := filepath.EvalSymlinks(t.TempDir())
	w := world{T: t, home: home, tools: t.TempDir()}
	w.check(err)
	w.path = w.tools
	git, err := exec.LookPath("git")
	w.check(err)
	if runtime.GOOS == "windows" {
		w.path += string(os.PathListSeparator) + filepath.Dir(git)
	} else {
		w.check(os.Symlink(git, filepath.Join(w.tools, "git")))
	}
	w.tool(w.tools, "claude")
	w.tool(w.tools, "codex")
	w.register(spacecontract.Name, program)
	w.settings(`{"language":"en"}`) // else the words would follow whoever runs the test
	t.Chdir(home)                   // and wherever the panel moves the process, the test comes back
	return w
}

// register writes the manifest by which the component name counts as installed,
// with program to run for it.
func (w world) register(name, program string) {
	w.Helper()
	manifest, err := json.Marshal(contract.Manifest{MinReaderVersion: contract.FormatVersion, Program: program,
		Words: []contract.Word{{Name: name, Description: name}}})
	w.check(err)
	w.write(filepath.Join(w.home, ".mingos/bin", name+".json"), string(manifest))
}

func (w world) check(err error) {
	w.Helper()
	if err != nil {
		w.Fatal(err)
	}
}

func (w world) write(file, content string) {
	w.Helper()
	w.check(os.MkdirAll(filepath.Dir(file), 0o755))
	w.check(os.WriteFile(file, []byte(content), 0o600))
}

func (w world) read(file string) string {
	w.Helper()
	data, err := os.ReadFile(file)
	w.check(err)
	return string(data)
}

// tool puts into dir a program that does nothing.
func (w world) tool(dir, name string) {
	w.Helper()
	file, script := filepath.Join(dir, name), "#!/bin/sh\n"
	if runtime.GOOS == "windows" {
		file, script = file+".cmd", "@exit /b 0\r\n"
	}
	w.write(file, script)
	w.check(os.Chmod(file, 0o755))
}

func (w world) settings(content string) {
	w.Helper()
	w.write(filepath.Join(w.home, ".mingos/settings.json"), content)
}

func (w world) registry() string {
	return spacecontract.RegistryFile(filepath.Join(w.home, ".mingos"))
}

func (w world) base() basedir.Env {
	return basedir.Env{Home: w.home, UserProfile: w.home, LocalAppData: w.home}
}

func (w world) input(cwd string) ui.Input {
	env := append(os.Environ(), "HOME="+w.home, "USERPROFILE="+w.home, "LOCALAPPDATA="+w.home, "PATH="+w.path,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	return ui.Input{Context: spacecontract.Context{Cwd: cwd, PathList: w.path, Env: env}, Base: w.base()}
}

// run is the real mingos-space.
func (w world) run(args ...string) []byte {
	w.Helper()
	ctx, cancel := context.WithTimeout(w.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, spaceProgram(), append([]string{spacecontract.Name}, args...)...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = w.home, w.input(w.home).Env, 5*time.Second
	out, err := cmd.Output()
	if err != nil {
		w.Fatalf("space %q: %v\n%s", args, err, out)
	}
	return out
}

// space makes a space in the folder name of the home.
func (w world) space(name string) (id, path string) {
	w.Helper()
	path = filepath.Join(w.home, name)
	var made struct{ ID string }
	w.check(json.Unmarshal(w.run("new", "--path", path, "--language", "en"), &made))
	return made.ID, path
}

// listed is where each registered space is, by its ID; "" for a lost one.
func (w world) listed() map[string]string {
	w.Helper()
	all, err := spacecontract.All(w.base(), w.input(w.home).Context)
	w.check(err)
	at := map[string]string{}
	for _, s := range all.Enabled() {
		at[s.ID] = ""
		if !s.Missing {
			at[s.ID] = s.Path
		}
	}
	return at
}

// tree is every entry below root with its mode, and a file's bytes.
func (w world) tree(root string) map[string]string {
	w.Helper()
	entries := map[string]string{}
	w.check(filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		var data []byte
		if info.Mode().IsRegular() {
			data, err = os.ReadFile(p)
		}
		entries[p] = info.Mode().String() + " " + string(data)
		return err
	}))
	return entries
}

func (w world) unchanged(root string, before map[string]string) {
	w.Helper()
	after := w.tree(root)
	for p, entry := range before {
		if after[p] != entry {
			w.Errorf("changed or removed %s", p)
		}
	}
	for p := range after {
		if _, was := before[p]; !was {
			w.Errorf("added %s", p)
		}
	}
}

// screen is the panel, opened once.
type screen struct {
	world
	model tea.Model
	quit  bool
}

var keys = map[string]tea.KeyPressMsg{
	"up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown}, "right": {Code: tea.KeyRight},
	"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "space": {Code: tea.KeySpace, Text: " "},
	"tab": {Code: tea.KeyTab},
}

// open is the panel as typed in cwd, in a terminal wide enough for the long
// temporary paths.
func (w world) open(cwd string) *screen {
	w.Helper()
	w.Chdir(cwd)
	m, err := ui.New(w.input(cwd))
	w.check(err)
	s := &screen{world: w, model: m}
	first := m.Init()
	s.run(func() tea.Msg { return tea.WindowSizeMsg{Width: 400, Height: 40} })
	s.run(first)
	return s
}

// run carries out cmd and all it leads to, as Bubble Tea's own loop would, so
// that a test passes whether the panel works in Update or in a command.
func (s *screen) run(cmd tea.Cmd) {
	s.Helper()
	commands := reflect.TypeFor[[]tea.Cmd]()
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0 && !s.quit; steps++ {
		if steps == 100 {
			s.Fatal("the panel never stops sending itself messages")
		}
		next := queue[0]
		queue = queue[1:]
		if next == nil {
			continue
		}
		msg := next()
		switch v := reflect.ValueOf(msg); {
		case msg == nil:
		case msg == tea.QuitMsg{}:
			s.quit = true
		case v.Type().ConvertibleTo(commands): // tea.Batch, and tea.Sequence, whose type is not exported
			queue = append(v.Convert(commands).Interface().([]tea.Cmd), queue...)
		default:
			var more tea.Cmd
			s.model, more = s.model.Update(msg)
			queue = append(queue, more)
		}
	}
}

func (s *screen) press(names ...string) {
	s.Helper()
	for _, name := range names {
		s.run(func() tea.Msg { return keys[name] })
	}
	if s.quit {
		// it has moved into the space, and Windows deletes no directory in use; not
		// t.Chdir, which holds the directory it leaves open until the test ends
		s.check(os.Chdir(s.home))
	}
}

func (s *screen) text() string { return ansi.Strip(s.model.View().Content) }

// row is the line of the space in the folder name: the one with a mark.
func (s *screen) row(name string) string {
	for line := range strings.SplitSeq(s.text(), "\n") {
		if strings.Contains(line, name) && strings.ContainsAny(line, "✔○") {
			return line
		}
	}
	return ""
}

// mark is how the space in the folder name is shown: ✔ on, ○ off or lost, "" not
// listed.
func (s *screen) mark(name string) string {
	row := s.row(name)
	for _, mark := range []string{"✔", "○"} {
		if strings.Contains(row, mark) {
			return mark
		}
	}
	return ""
}

func (s *screen) cursor() string {
	for line := range strings.SplitSeq(s.text(), "\n") {
		if strings.HasPrefix(line, "❯") {
			return line
		}
	}
	return ""
}

func (s *screen) to(name string) {
	s.Helper()
	for range 10 {
		if strings.Contains(s.cursor(), name) {
			return
		}
		s.press("down")
	}
	s.Fatalf("the cursor does not get to %s:\n%s", name, s.text())
}

// Whoever only looks must find his files as he left them. A damaged tools.jsonl
// or a broken checkout to stand in must not keep him from looking, and what he
// then does must not write that tools.jsonl over.
func TestHisFilesAreLeftAsTheyWere(t *testing.T) {
	w := newWorld(t)
	w.space("willow")
	off, _ := w.space("harbor")
	w.run("remove", off)
	_, renamed := w.space("quartz")
	w.check(os.Rename(renamed, renamed+"-renamed"))
	choices := filepath.Join(w.home, ".mingos/panel/tools.jsonl")
	w.write(choices, "{")
	checkout := filepath.Join(w.home, "checkout")
	w.write(filepath.Join(checkout, ".git"), "gitdir: "+filepath.Join(w.home, "gone")+"\n")
	before := w.tree(w.home)
	s := w.open(checkout)
	// U+FE0F would draw ✔ two cells wide and push the row out of line.
	if s.mark("willow") != "✔" || s.mark("harbor") != "○" || strings.Contains(s.text(), "✔\ufe0f") {
		t.Errorf("want willow ✔, harbor ○:\n%s", s.text())
	}
	s.press("down", "down", "up", "esc")
	if !s.quit {
		t.Error("esc does not leave")
	}
	w.unchanged(w.home, before)

	s = w.open(w.home)
	s.to("willow")
	s.press("right")
	if !strings.Contains(s.row("willow"), "Codex") {
		t.Errorf("the tool cannot be changed beside a damaged tools.jsonl:\n%s", s.text())
	}
	s.press("enter")
	if got := w.read(choices); !s.quit || got != "{" {
		t.Errorf("want the tool started and the damaged tools.jsonl as it was; started: %t, it reads %q", s.quit, got)
	}
}

// Switching a space off and on must not reorder the list under the user's eyes,
// nor write into the space: not even a mark its folder has lost, which a plain
// add puts back.
func TestASpaceSwitchedOffAndOnStaysAsAndWhereItWas(t *testing.T) {
	w := newWorld(t)
	names := []string{"willow", "harbor", "quartz"} // in the order registered, which is not the alphabet's
	for _, name := range names {
		w.space(name)
	}
	harbor := filepath.Join(w.home, "harbor")
	w.check(os.RemoveAll(filepath.Join(harbor, "Secrets/.mingos")))
	before := w.tree(harbor)
	shows := func(s *screen, mark string) {
		t.Helper()
		var order []string
		for line := range strings.SplitSeq(s.text(), "\n") {
			for _, name := range names {
				if strings.Contains(line, name) && strings.ContainsAny(line, "✔○") {
					order = append(order, name)
				}
			}
		}
		if s.mark("harbor") != mark || !slices.Equal(order, names) || s.quit {
			t.Errorf("rows %q, left the panel: %t; want %q with harbor %s:\n%s", order, s.quit, names, mark, s.text())
		}
	}
	s := w.open(w.home)
	s.to("harbor")
	s.press("space")
	shows(s, "○")
	s.press("enter") // a space that is off is not to be entered
	shows(s, "○")
	s = w.open(w.home)
	shows(s, "○")
	s.to("harbor")
	s.press("space")
	shows(s, "✔")
	w.unchanged(harbor, before)
}

// A space nothing finds once it is moved is lost to its user: entering it must
// write what the list lacks to find it, and only looking must write nothing.
func TestOnlyEnteringASpaceWritesWhereItIs(t *testing.T) {
	w := newWorld(t)
	id, path := w.space("willow")
	// As registered before folder numbers were recorded: no system finds it moved.
	quoted, err := json.Marshal(path)
	w.check(err)
	record := fmt.Sprintf(`{"min_reader_version":1,"min_writer_version":1,"action":"add","id":%q,"path":%s}`+"\n", id, quoted)
	w.write(w.registry(), record)
	before := w.tree(path)
	linux := runtime.GOOS == "linux" // where folders are given no number
	s := w.open(w.home)
	if got := w.read(w.registry()); got != record {
		t.Errorf("only looking wrote to the list: %q", got)
	}
	s.to("willow")
	s.press("enter")
	lines := 2 // the one it had, and one with the number
	if linux {
		lines = 1
	}
	entered := w.read(w.registry())
	if !s.quit || !strings.HasPrefix(entered, record) || strings.Count(entered, "\n") != lines {
		t.Errorf("entering: started: %t; want %d lines on the list, the old one first, got %q", s.quit, lines, entered)
	}
	w.unchanged(path, before)

	moved := filepath.Join(w.home, "larch")
	w.check(os.Rename(path, moved))
	if !linux {
		if s = w.open(w.home); s.mark("larch") != "✔" {
			t.Errorf("entered once, it is not found after a rename:\n%s", s.text())
		} else {
			// Not written, on purpose: he may have renamed it to keep as a backup, the
			// good copy not yet back, and written down now the backup would stay listed.
			s.press("enter")
			if got := w.read(w.registry()); !s.quit || got != entered {
				t.Errorf("a renamed space: started: %t; want nothing written, the list reads %q", s.quit, got)
			}
		}
		// From here on as carried to another drive: listed with a number that is not
		// the folder's. Linux lists none, so there the line stays as it was.
		record = strings.NewReplacer(`"min_writer_version":1`, `"min_writer_version":2`, "}\n", `,"folder_id":"1"}`+"\n").Replace(record)
	}

	w.write(w.registry(), record)
	outside := w.open(w.home)
	if outside.mark("willow") != "○" {
		t.Errorf("seen from outside it is not shown as lost:\n%s", outside.text())
	}
	// With nothing else listed, enter must not put an empty space where it was.
	outside.press("enter")
	if _, err := os.Lstat(path); !os.IsNotExist(err) || w.read(w.registry()) != record {
		t.Errorf("enter from outside made a space again at %s (%v)", path, err)
	}
	s = w.open(filepath.Join(moved, "Projects"))
	if !strings.Contains(s.cursor(), "larch") || s.mark("larch") != "✔" || w.read(w.registry()) != record {
		t.Errorf("want the cursor on larch, shown ✔, and nothing written:\n%s", s.text())
	}
	// Registering it anew is no condition for entering it.
	w.register(spacecontract.Name, filepath.Join(t.TempDir(), "gone.exe"))
	s.press("enter")
	if !s.quit || w.read(w.registry()) != record {
		t.Errorf("want the tool started though add cannot run, and the list as it was:\n%s", s.text())
	}
	w.register(spacecontract.Name, spaceProgram())
	s = w.open(filepath.Join(moved, "Projects"))
	s.press("enter")
	if !s.quit {
		t.Errorf("enter does not start:\n%s", s.text())
	}
	if s := w.open(w.home); s.mark("larch") != "✔" {
		t.Errorf("seen from outside afterwards:\n%s", s.text())
	}
	if got := w.listed(); !maps.Equal(got, map[string]string{id: moved}) {
		t.Errorf("registered %q; want %s at %s alone", got, id, moved)
	}
	// A checkout in another window can take its mark away while the panel is open,
	// the number on the list off too: add would make a new space of the folder.
	w.write(w.registry(), strings.ReplaceAll(w.read(w.registry()), `"folder_id":"`, `"folder_id":"1`))
	s = w.open(w.home)
	w.check(os.RemoveAll(filepath.Join(moved, ".mingos")))
	before, record = w.tree(moved), w.read(w.registry())
	s.to("larch")
	s.press("enter")
	if got := w.read(w.registry()); !s.quit || got != record {
		t.Errorf("a space that lost its mark: started: %t; want the list as it was, it reads %q", s.quit, got)
	}
	w.unchanged(moved, before)
}

// Enter right after opening must not land on a space that is gone: there it
// would put an empty one where the user's was.
func TestEnterAfterTheLastSpaceIsGoneCreatesNothing(t *testing.T) {
	w := newWorld(t)
	w.space("willow")
	_, harbor := w.space("harbor")
	s := w.open(w.home)
	s.to("harbor")
	s.press("right", "enter")
	s = w.open(w.home)
	if c := s.cursor(); !strings.Contains(c, "harbor") || !strings.Contains(c, "Codex") {
		t.Fatalf("the panel does not open on the space and tool it was left with:\n%s", s.text())
	}
	w.check(os.RemoveAll(harbor))
	before := w.read(w.registry())
	s = w.open(w.home)
	if !strings.Contains(s.cursor(), "willow") {
		t.Errorf("want the cursor on willow:\n%s", s.text())
	}
	s.press("enter")
	if _, err := os.Lstat(harbor); !os.IsNotExist(err) || w.read(w.registry()) != before {
		t.Errorf("enter made a space again at %s (%v)", harbor, err)
	}
}

// Making a lost space anew must not touch what lies at its place now, and must
// not forget the old one before the new one stands.
func TestALostSpaceIsMadeAnewWhereItWas(t *testing.T) {
	w := newWorld(t)
	willow, _ := w.space("willow")
	old, path := w.space("quartz")
	w.check(os.RemoveAll(path))
	w.write(filepath.Join(path, "notes.txt"), "the user's")
	before := w.listed()
	s := w.open(w.home)
	s.to("quartz")
	if s.mark("quartz") != "○" {
		t.Errorf("want quartz shown as lost:\n%s", s.text())
	}
	shown := s.text()
	if s.press("space"); s.text() == shown || s.quit {
		t.Errorf("want the panel to stay and say why a folder with files is left alone:\n%s", s.text())
	}
	if got := w.listed(); !maps.Equal(got, before) {
		t.Errorf("registered %q; want %q as before", got, before)
	}
	w.check(os.RemoveAll(path))
	s.press("enter")
	got := w.listed()
	delete(got, willow)
	if _, kept := got[old]; kept || !slices.Equal(slices.Collect(maps.Values(got)), []string{path}) {
		t.Errorf("registered beside willow %q; want one new ID at %s, and no %s", got, path, old)
	}
	if s.mark("quartz") != "✔" || !strings.Contains(s.cursor(), "quartz") || s.quit {
		t.Errorf("want the panel to stay, the cursor on quartz, shown ✔:\n%s", s.text())
	}
}

// A damaged registry must be named: taken for an empty one, it would have the
// user create his spaces again.
func TestADamagedRegistryIsNamed(t *testing.T) {
	w := newWorld(t)
	w.write(w.registry(), `{"min_reader_version":1`)
	if _, err := ui.New(w.input(w.home)); err == nil || !strings.Contains(err.Error(), w.registry()) {
		t.Errorf("error %v; want one naming %s", err, w.registry())
	}
}

// What cannot start is told in the panel, which stays: gone from the screen with
// no tool it would say nothing. Nor may a space one has pulled run a program of
// its own on this computer in the name of the user's check. A word misspelt in the
// settings is told too: passed over, the check is silently not run, and it is the
// user's account that pays.
func TestWhatCannotStartIsToldInThePanel(t *testing.T) {
	const checked = `{"language":"en","before_start":{"claude":["gatekeeper"]}}`
	// No name holds what its row looks for: a name is part of the temporary paths,
	// which the screen may show.
	for _, r := range []struct{ name, settings, gatekeeper, says string }{
		{"the program only in the space", checked, "space", "gatekeeper"},
		{"damaged settings", "{", "", "settings.json"},
		{"the program on PATH", checked, "tools", ""},
		{"a misspelt item", `{"language":"en","before_strat":{"claude":["gatekeeper"]}}`, "tools", "before_strat"},
		{"a misspelt tool", `{"language":"en","before_start":{"cluade":["gatekeeper"]}}`, "tools", "cluade"},
		{"a check for a tool not installed", `{"language":"en","before_start":{"agy":["gatekeeper"]}}`, "tools", ""},
	} {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t)
			_, path := w.space("willow")
			w.settings(r.settings)
			switch r.gatekeeper {
			case "space":
				w.tool(path, "gatekeeper")
				w.path = "." + string(os.PathListSeparator) + w.path
			case "tools":
				w.tool(w.tools, "gatekeeper")
			}
			s := w.open(path)
			s.to("willow")
			s.press("enter")
			if r.says == "" {
				if !s.quit {
					t.Errorf("enter does not start:\n%s", s.text())
				}
			} else if s.quit || !strings.Contains(s.text(), r.says) || !strings.Contains(s.text(), "settings.json") {
				t.Errorf("want the panel to stay and show %q and settings.json:\n%s", r.says, s.text())
			}
		})
	}
}

// A folder dragged in must become a space where it is, its files left alone:
// a path read wrong has the user's space made somewhere else.
func TestAFolderDraggedInBecomesASpaceWhereItIs(t *testing.T) {
	w := newWorld(t)
	before := w.tree(w.home)
	s := w.open(w.home)
	if offered := "~" + string(filepath.Separator) + contract.Name; !strings.Contains(s.text(), offered) {
		t.Fatalf("with no space at all the panel does not open on making one at %s:\n%s", offered, s.text())
	}
	s.press("esc")
	if !s.quit {
		t.Error("esc does not leave")
	}
	w.unchanged(w.home, before)

	const name = "old notes (2)"
	folder := filepath.Join(w.home, name)
	file := filepath.Join(folder, "plan.txt")
	w.write(file, "the user's")
	// What a terminal types for a folder dragged onto it.
	dragged := strings.NewReplacer(" ", `\ `, "(", `\(`, ")", `\)`).Replace(folder) + " "
	if runtime.GOOS == "windows" {
		dragged = `"` + folder + `"`
	}
	// Not from the home: there a name taken as it stands would pass for one below ~.
	s = w.open(t.TempDir())
	s.run(func() tea.Msg { return tea.PasteMsg{Content: dragged} })
	s.press("enter")
	if at := slices.Collect(maps.Values(w.listed())); s.quit || !slices.Equal(at, []string{folder}) {
		t.Fatalf("left the panel: %t, registered at %q; want %q alone:\n%s", s.quit, at, folder, s.text())
	}
	if got := w.read(file); got != "the user's" {
		t.Errorf("the user's file now reads %q", got)
	}
	if _, err := os.Stat(filepath.Join(folder, "Materials")); err != nil {
		t.Errorf("the folder is not filled in: %v", err)
	}
	if !strings.Contains(s.cursor(), name) || s.mark(name) != "✔" {
		t.Errorf("want the cursor on %s, shown ✔:\n%s", name, s.text())
	}

	s.to("❯ +")
	s.press("enter")
	for _, r := range "maple" {
		s.run(func() tea.Msg { return tea.KeyPressMsg{Code: r, Text: string(r)} })
	}
	s.press("enter")
	want := []string{filepath.Join(w.home, "maple"), folder}
	if at := slices.Sorted(maps.Values(w.listed())); !slices.Equal(at, want) {
		t.Errorf("registered at %q; want %q:\n%s", at, want, s.text())
	}
}

// Changing the language must change that alone: a check before the start,
// written by hand and lost in passing, lets every later start go unchecked.
func TestChangingTheLanguageLeavesTheOtherSettings(t *testing.T) {
	w := newWorld(t)
	w.space("willow") // with none the panel opens on making one
	file := filepath.Join(w.home, ".mingos/settings.json")
	onSettings := func() *screen {
		s := w.open(w.home)
		s.press("tab", "tab")
		return s
	}
	chinese := func(s *screen) bool { return strings.Contains(s.text(), "仓库") }
	// Where among the others the language is written is free.
	without := func(data, item string) string {
		return strings.NewReplacer(","+item, "", item+",", "", item, "").Replace(data)
	}
	compact := func(data string) string {
		w.Helper()
		var b bytes.Buffer
		w.check(json.Compact(&b, []byte(data)))
		return b.String()
	}

	const en, zh = `"language":"en"`, `"language":"zh"`
	// As written by hand, in no order a program would give them.
	const named = `{
  "before_start": {"claude": ["gatekeeper", "--strict"]},
  "language": "en"
}
`
	const unnamed = `{
  "before_start": {"claude": ["gatekeeper", "--strict"]}
}
`
	// With none on file the screen follows the computer, whatever that is set
	// to: the key must turn what is on the screen. "" is no file at all.
	for _, written := range []string{named, unnamed, ""} {
		if written == "" {
			w.check(os.Remove(file))
		} else {
			w.settings(written)
		}
		had := compact(cmp.Or(written, "{}"))
		rest := without(had, en)
		for range 2 {
			s := onSettings() // anew each time, to see it open as the file says
			was, item := chinese(s), en
			s.press("right")
			if chinese(s) {
				item = zh
			}
			got := compact(w.read(file))
			// A file that named the new language before the key was not shown in it.
			if chinese(s) == was || strings.Contains(had, item) || !strings.Contains(got, item) || without(got, item) != rest {
				t.Errorf("want the screen opened as the file says, then turned, and %s on file with the rest kept; the file went from %s to %s:\n%s", item, had, got, s.text())
			}
			had = got
		}
	}

	const misspelt = `{"language":"en","before_strat":{"claude":["gatekeeper"]}}`
	w.settings(misspelt)
	onSettings().press("right")
	if got := w.read(file); got != misspelt {
		t.Errorf("a file with a misspelt item was written over: %q", got)
	}
}

// One press uninstalls spaces, unasked: it must not cost the user a byte of his
// spaces or of their list, nor throw him to another page or garble the screen.
func TestUninstallingSpacesLeavesThemAndStaysOnThePage(t *testing.T) {
	w := newWorld(t)
	_, willow := w.space("willow")
	w.settings(`{"language":"zh"}`)
	w.register(installcontract.Name, executable("mingos-install"))
	w.register(panelcontract.Name, spaceProgram()) // registered is all it has to be
	s := w.open(w.home)
	// So narrow that the keys fit only without the one that switches pages.
	s.run(func() tea.Msg { return tea.WindowSizeMsg{Width: 30, Height: 12} })
	s.press("tab")

	s.to("面板")
	if !strings.Contains(s.cursor(), "正在用") || strings.Contains(s.text(), "卸载组件") {
		t.Errorf("want the panel said to be in use, and no key to uninstall it:\n%s", s.text())
	}
	shown, files := s.text(), w.tree(w.home)
	y := slices.Index(strings.Split(shown, "\n"), s.cursor())
	s.press("space")
	s.run(func() tea.Msg { return tea.MouseClickMsg{X: 2, Y: y, Button: tea.MouseLeft} }) // on its ✔
	if s.text() != shown || s.quit {
		t.Errorf("space and a click on the panel's row changed the screen from\n%s\nto\n%s", shown, s.text())
	}
	w.unchanged(w.home, files)
	s.press("tab", "tab", "tab") // round the pages: that click must not have moved another's cursor
	if s.text() != shown {
		t.Errorf("round the pages and back the screen is\n%s\nnot\n%s", s.text(), shown)
	}

	s.press("up")
	if !strings.Contains(s.cursor(), "仓库") || s.mark("仓库") != "✔" || !strings.Contains(s.text(), "卸载组件") {
		t.Fatalf("want the cursor on 仓库, ✔, with the key to uninstall it:\n%s", s.text())
	}
	data := filepath.Join(w.home, ".mingos", spacecontract.Name)
	space, list := w.tree(willow), w.tree(data)
	s.press("space")
	if s.mark("仓库") != "○" || !strings.Contains(s.cursor(), "仓库") || s.mark("面板") != "✔" || !strings.Contains(s.text(), "安装组件") || s.quit {
		t.Errorf("want 仓库 ○ still under the cursor with the key to install it, and 面板 ✔:\n%s", s.text())
	}
	for line := range strings.SplitSeq(s.text(), "\n") {
		if strings.Contains(line, "luban") && (strings.Contains(line, "仓库") || !strings.Contains(line, "组件")) {
			t.Errorf("want the tab of the spaces gone, that of the components left: %q", line)
		}
		if ansi.StringWidth(line) > 30 {
			t.Errorf("wider than the window: %q", line)
		}
	}
	// Wherever the lines of a narrow window break, the place is all there.
	if kept := ".mingos" + string(filepath.Separator) + spacecontract.Name; !strings.Contains(strings.Join(strings.Fields(s.text()), ""), kept) {
		t.Errorf("not told that the data stays in %s:\n%s", kept, s.text())
	}
	w.unchanged(willow, space)
	w.unchanged(data, list)
}

// A component the panel's table misses cannot be seen there, and nothing else
// tells of it.
func TestThePanelListsEveryComponentOfTheRepository(t *testing.T) {
	contracts, _ := filepath.Glob("../../../*/contract") // before newWorld leaves this directory
	w := newWorld(t)
	optional := 0
	for _, dir := range contracts {
		if name := filepath.Base(filepath.Dir(dir)); name != installcontract.Name {
			w.register(name, spaceProgram()) // registered is all it has to be
			optional++
		}
	}
	s := w.open(w.home)
	s.press("tab")
	if strings.Count(s.text(), "✔") != optional || strings.Contains(s.text(), "○") {
		t.Errorf("want the %d optional components of components/ listed, and no other:\n%s", optional, s.text())
	}
}
