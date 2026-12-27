// Package install puts a release's programs where they run and registers
// their words with the root, and takes them away again.
//
// What is installed is what the disk holds; no record of it is kept. In
// mingos's own directories a file is mingos's by its name: broken, it is
// written over. The command lies in a directory every program shares, so it
// is judged by its build information, without being run (stranger); anything
// else in its place is never touched.
//
// An install is given a release already in memory, judged and tried
// (package release). It puts three files in place, all the same way, the
// command last. An uninstall goes the other way round, the command first, so
// that no word leads to a program already gone. An install also adds the
// command's directory to the user's PATH, an uninstall takes it out again, and
// neither fails by that. Both do everything, looking included, while they hold
// one side lock (package lock).
//
// What they write is a list of steps, each changing at most one file on
// disk. A step that fails ends the run there, as a kill would: nothing is
// taken back, and the next run, of either word, finds its way from there. A
// file that the system does not remove fails no step: an install goes on past
// what an earlier run left, an uninstall removes the rest and then says which
// are left.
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
	"time"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/cli"
)

// LockWait bounds the wait for another install or uninstall to let go of
// the lock.
const LockWait = time.Minute

// Config is what the entry read and the command decided, handed down.
type Config struct {
	Places   layout.Places
	PathList string // PATH, to say whether the root is found by name
	Program  string // this process's own file

	// What says where the user's PATH is set: on Unix, for the start-up file.
	Home    string
	Shell   string // SHELL
	ZDotDir string // ZDOTDIR
	// On Windows, the key below HKEY_CURRENT_USER that holds the user's Path.
	PathKey string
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
	Outcome         Outcome       `json:"outcome"`
	InstalledCommit string        `json:"installed_commit"` // the commit of the release now in place
	OnPath          bool          `json:"on_path"`          // a PATH entry is the root's directory
	PathHint        string        `json:"path_hint"`        // what became of the user's PATH and what to do now, as a person reads it; "" when nothing is to do
	ShadowedBy      string        `json:"shadowed_by"`      // a mingos that PATH finds first; "" when none
	Places          layout.Places `json:"places"`
}

// Install puts rel, a release already judged and tried, in place.
func Install(c Config, rel release.Release) (Result, error) {
	r := Result{Outcome: AlreadyInstalled, InstalledCommit: rel.Commit, Places: c.Places}
	err := locked(c, func(*lock.Lock) error {
		todo, err := look(c, rel)
		if err != nil {
			return err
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
	r.OnPath, r.ShadowedBy = lookPath(c.PathList, c.Places.Root.Path)
	return r, nil
}

// locked takes the lock, has work done and lets go of the lock.
func locked(c Config, work func(*lock.Lock) error) error {
	l, err := lock.Acquire(c.Places.Lock, LockWait)
	switch {
	case errors.Is(err, lock.ErrBusy):
		return program.CodeBusy.Fail(map[string]string{"lock": c.Places.Lock, "wait": LockWait.String()},
			"another install or uninstall held %s for %s", c.Places.Lock, LockWait)
	case err != nil:
		return program.IOFailed("locking", c.Places.Lock, err)
	}
	defer l.Release()
	return work(l)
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
	root, installer := c.Places.Root, c.Places.Installer
	kind, err := stranger(root)
	if err != nil {
		return nil, err
	}
	if kind != "" {
		return nil, notOurs(root.Path, kind)
	}
	todo := new(changes)
	for _, f := range []file{
		{installer.Path, rel.Files[installer.Name], 0o755},
		{installer.Manifest, manifest(installer), 0o644},
		{root.Path, rel.Files[root.Name], 0o755},
	} {
		if !f.inPlace() {
			todo.files = append(todo.files, f)
		}
	}
	return todo, nil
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
	data, err := json.Marshal(contract.Manifest{
		MinReaderVersion: contract.FormatVersion, MinWriterVersion: contract.FormatVersion,
		Program: p.Path, Words: p.Words,
	})
	if err != nil {
		panic("install: " + err.Error()) // only a path that is not UTF-8 comes here
	}
	return append(data, '\n')
}

// stranger is what kind of thing is at the place of the program p when that
// is not p, whichever build of it; "" when it is, or nothing is there. A link
// is one wherever it leads. What cannot be read is an error: nothing says
// whose it is.
func stranger(p layout.Program) (kind string, err error) {
	info, err := os.Lstat(p.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", program.IOFailed("looking at", p.Path, err)
	case info.Mode()&fs.ModeSymlink != 0:
		return "symlink", nil
	case info.IsDir():
		return "directory", nil
	case !info.Mode().IsRegular():
		return "other", nil
	}
	data, err := os.ReadFile(p.Path)
	if err != nil {
		return "", program.IOFailed("reading", p.Path, err)
	}
	if build, err := buildinfo.Read(bytes.NewReader(data)); err != nil || build.Path != p.Package {
		return "file", nil
	}
	return "", nil
}

func notOurs(path, kind string) *cli.Error {
	return program.CodeTargetNotOurs.Fail(map[string]string{"path": path, "kind": kind},
		"%s is not mingos: a %s mingos does not know is in the command's place", path, kind)
}
