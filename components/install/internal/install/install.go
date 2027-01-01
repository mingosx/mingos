// Package install puts a release's programs where they run and registers
// their words with the root, and takes them away again.
//
// What is installed is what the disk holds; no record of it is kept. In
// mingos's own directories a file is mingos's by its name: broken, it is
// written over. The command lies in a directory every program shares, so it
// is judged by its build information, without being run (stranger); anything
// else in its place is never touched.
//
// An install takes a checked release (package release). It puts the selected
// programs and their manifests in place, the command last. An uninstall goes
// the other way round, the command first, so that no word leads to a
// program already gone. An install also
// adds the command's directory to the user's PATH, an uninstall takes it out
// again, and neither fails by that. Both do everything, looking included, while
// they hold the home's lock (package lock).
//
// What they write is a list of steps, each changing at most one file on
// disk, so that a test can stop after any of them. A step that fails ends the
// run there, as a kill would: nothing is taken back, and the next run, of
// either word, finds its way from there. A file that the system does not remove
// fails no step: an install goes on past what an earlier run left, an uninstall
// removes the rest and then says which are left.
//
// It guards against a killed process, not against a power cut: files are
// flushed before they are renamed, directories are not flushed.
package install

import (
	"bytes"
	"debug/buildinfo"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/mingosx/mingos/components/install/internal/codes"
	"github.com/mingosx/mingos/components/install/internal/layout"
	"github.com/mingosx/mingos/components/install/internal/lock"
	"github.com/mingosx/mingos/components/install/internal/release"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/cli"
)

// Config is what the entry read and the command decided, handed down.
type Config struct {
	Places   layout.Places
	PathList string // PATH, to say whether the root is found by name
	Program  string // this process's own file

	// What says where the user's PATH is set: on Unix, for the start-up file.
	Shell   string // SHELL
	ZDotDir string // ZDOTDIR
	// On Windows, the key below HKEY_CURRENT_USER that holds the user's Path.
	PathKey    string
	Components string // names to add, "all", or "" to update just what is installed
}

// Outcome is how an install or uninstall ended.
type Outcome string

const (
	Installed          Outcome = "installed"
	AlreadyInstalled   Outcome = "already_installed"
	Uninstalled        Outcome = "uninstalled"
	AlreadyUninstalled Outcome = "already_uninstalled"
)

// Result is what an install did.
type Result struct {
	Outcome         Outcome  `json:"outcome"`
	Components      []string `json:"components"`
	InstalledCommit string   `json:"installed_commit"` // the commit of the release now in place
	PathHint        string   `json:"path_hint"`        // what became of the user's PATH and what to do now, as a person reads it; "" when nothing is to do
	ShadowedBy      string   `json:"shadowed_by"`      // a mingos that PATH finds first; "" when none
}

// Selection is what was asked for. What is installed can only be read under the lock.
type Selection struct {
	config Config
	names  []string
}

// Selection checks the names before any download is read or run.
func (c Config) Selection() (Selection, error) {
	s := Selection{config: c}
	if c.Components == "" || c.Components == "all" {
		return s, nil
	}
	s.names = strings.Split(c.Components, ",")
	for _, name := range s.names {
		if name == "" || !slices.ContainsFunc(c.Places.Programs, func(p layout.Program) bool { return name == p.OptionalName() }) {
			return Selection{}, cli.WrongLine("mingos install", "invalid component %q: use listed names separated by commas, or all by itself", name)
		}
	}
	return s, nil
}

// Requested checks the explicit selection, before adding registered components.
func (s Selection) Requested(name string) bool {
	return s.config.Components == "all" || slices.Contains(s.names, name)
}

// Only the manifest says a component is installed. An uninstall may have
// removed it but been unable to remove a program still running.
func (s Selection) programs() ([]layout.Program, error) {
	var selected []layout.Program
	for _, p := range s.config.Places.Programs {
		if name := p.OptionalName(); name != "" && !s.Requested(name) {
			if _, err := os.Lstat(p.Manifest); errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				return nil, cli.IOFailed("looking at", p.Manifest, err)
			}
		}
		selected = append(selected, p)
	}
	return selected, nil
}

// Install puts rel, a release already checked and tried, in place.
func Install(c Config, rel release.Release) (Result, error) {
	s, err := c.Selection()
	if err != nil {
		return Result{}, err
	}
	return s.Install(rel, nil)
}

// Install checks the selected programs, if needed, before changing the home.
func (s Selection) Install(rel release.Release, check func([]layout.Program) error) (Result, error) {
	c := s.config
	r := Result{Outcome: AlreadyInstalled, InstalledCommit: rel.Commit}
	err := alone(c, func() error {
		programs, err := s.programs()
		if err != nil {
			return err
		}
		c.Places.Programs = programs
		todo, err := look(c, rel)
		if err != nil {
			return err
		}
		if check != nil {
			if err := check(programs); err != nil {
				return err
			}
		}
		if len(todo.files) > 0 {
			r.Outcome = Installed
		}
		err = run(todo.steps(c))
		r.PathHint = todo.pathHint
		return err
	})
	if err != nil {
		return Result{}, err
	}
	r.Components = layout.OptionalNames(c.Places.Programs)
	_, r.ShadowedBy = lookPath(c.PathList, c.Places.Command().Path)
	return r, nil
}

// alone has work done while nobody else installs or uninstalls in this home.
func alone(c Config, work func() error) error {
	letGo, busy := lock.Hold(c.Places.Home)
	defer letGo()
	if busy {
		return codes.Busy.Fail(nil, "another install or uninstall is at work in %s", c.Places.Home)
	}
	return work()
}

// file is one file as an install leaves it.
type file struct {
	path string
	data []byte
	mode fs.FileMode
}

// changes are what an install has to do.
type changes struct {
	files    []file // those not yet as an install leaves them, in the order it puts them in place
	pathHint string // set by the last step
}

// look is everything an install reads and judges, before it writes anything.
func look(c Config, rel release.Release) (*changes, error) {
	var files []file
	for _, p := range c.Places.Programs {
		switch is, err := stranger(p); {
		case err != nil:
			return nil, err
		case is:
			return nil, codes.TargetNotOurs.Fail(map[string]string{"path": p.Path}, "%s is not mingos", p.Path)
		}
		files = append(files, file{p.Path, rel.Files[p.Name], 0o755})
		if p.Manifest != "" {
			files = append(files, file{p.Manifest, manifest(p), 0o644})
		}
	}
	return &changes{files: slices.DeleteFunc(files, file.inPlace)}, nil
}

// inPlace says the file is there already, with its content and, a program,
// able to run. One that cannot be read counts as not: writing it anew is what
// puts it right, and says what is wrong when it does not.
func (f file) inPlace() bool {
	info, err := os.Lstat(f.path)
	if err != nil || !info.Mode().IsRegular() || f.mode&0o111 != 0 && !runnable(info) {
		return false
	}
	data, err := os.ReadFile(f.path)
	return err == nil && bytes.Equal(data, f.data)
}

// manifest is what registers p's words with the root.
func manifest(p layout.Program) []byte {
	m := contract.Manifest{MinReaderVersion: contract.FormatVersion, Program: p.Path}
	for _, w := range p.Words {
		m.Words = append(m.Words, contract.Word{Name: w.Name, Description: w.Description})
	}
	data, err := json.Marshal(m)
	if err != nil {
		panic("install: " + err.Error()) // only a path that is not UTF-8 comes here
	}
	return append(data, '\n')
}

// stranger says that something else than the program p is at its place: anything
// but a regular file, a link wherever it leads, and a file that is no build of p.
// Where nothing is, or p has the place to itself, there is none. What cannot be
// read is an error: nothing says whose it is.
func stranger(p layout.Program) (is bool, err error) {
	if p.Package == "" {
		return false, nil
	}
	info, err := os.Lstat(p.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, cli.IOFailed("looking at", p.Path, err)
	case !info.Mode().IsRegular():
		return true, nil
	}
	data, err := os.ReadFile(p.Path)
	if err != nil {
		return false, cli.IOFailed("reading", p.Path, err)
	}
	build, err := buildinfo.Read(bytes.NewReader(data))
	return err != nil || build.Path != p.Package, nil
}
