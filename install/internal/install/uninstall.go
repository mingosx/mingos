package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/install/internal/program"
)

// UninstallResult is what an uninstall did.
type UninstallResult struct {
	Outcome  Outcome   `json:"outcome"`
	Removed  []string  `json:"removed"`   // files and directories removed, the lock and what earlier runs left not among them
	KeptDirs []KeptDir `json:"kept_dirs"` // mingos's own directories that are still there

	inUse   []string // files the system did not remove, as it does not those of a running program
	notOurs error    // what is in the command's place is not mingos
}

// KeptDir is a directory of mingos's own that an uninstall left, and why.
type KeptDir struct {
	Path   string     `json:"path"`
	Reason KeptReason `json:"reason"`
	Error  string     `json:"error,omitempty"` // what the system said, with NotRemoved
}

// KeptReason is why an uninstall left a directory.
type KeptReason string

const (
	NotEmpty   KeptReason = "not_empty"   // something is in it
	Link       KeptReason = "link"        // a link is in its place
	NotRemoved KeptReason = "not_removed" // nothing is seen in it, and the system did not remove it
)

// Uninstall removes the three files an install puts in place, the lock file
// and mingos's own directories, those while they are empty. It needs no
// release directory. When something else is in the command's place, it is left
// there, the rest goes, and then the uninstall fails, saying where it is. So
// it does with files that may be running programs', where the system does not
// remove those (inUse).
//
// The installed installer cannot do this on a system that removes no
// running program: it refuses before it touches anything.
func Uninstall(c Config) (UninstallResult, error) {
	if !removesRunning && sameFile(c.Program, c.Places.Installer.Path) {
		return UninstallResult{}, program.CodeSelfUninstall.Fail(map[string]string{"path": c.Places.Installer.Path},
			"%s is running and cannot remove itself", c.Places.Installer.Path)
	}
	r := UninstallResult{Outcome: AlreadyUninstalled, Removed: []string{}, KeptDirs: []KeptDir{}}
	err := locked(c, func(l *lock.Lock) error { return run(r.removal(c, l)) })
	switch {
	case err != nil:
		return r, err
	case len(r.inUse) > 0:
		return r, program.CodeInUse.Fail(map[string][]string{"paths": r.inUse},
			"in use, or not allowed to be removed: %s", strings.Join(r.inUse, ", "))
	}
	return r, r.notOurs
}

// removal is what an uninstall does while it holds the lock, in order, each
// step changing at most one file on disk. The lock goes after every other
// file: whoever takes it next finds nothing half removed, only the
// directories it lies in, which may be going.
func (r *UninstallResult) removal(c Config, held *lock.Lock) []func() error {
	root, installer := c.Places.Root, c.Places.Installer
	steps := append(clearing(root.Path, r.clear, r.clear), func() error { return r.removeCommand(root) })
	for _, path := range []string{installer.Manifest, installer.Path} {
		steps = append(steps, clearing(path, r.clear, r.clear)...)
		steps = append(steps, func() error { return r.removeFile(path) })
	}
	for _, dir := range c.Places.Dirs {
		if dir == filepath.Dir(c.Places.Lock) {
			steps = append(steps, func() error {
				if err := held.Remove(); err != nil {
					return program.IOFailed("removing", c.Places.Lock, err)
				}
				return nil
			})
		}
		steps = append(steps, func() error {
			r.removeDir(dir)
			return nil
		})
	}
	return steps
}

// removeCommand removes the root. Anything else in its place is left, and
// told of when all the rest is done.
func (r *UninstallResult) removeCommand(root layout.Program) error {
	kind, err := stranger(root)
	if err != nil {
		return err
	}
	if kind != "" {
		r.notOurs = notOurs(root.Path, kind)
		return nil
	}
	return r.removeFile(root.Path)
}

// removeFile removes one of the three files an install puts in place.
func (r *UninstallResult) removeFile(path string) error {
	removed, err := r.remove(path)
	if removed {
		r.Outcome = Uninstalled
		r.Removed = append(r.Removed, path)
	}
	return err
}

// clear removes a file an earlier run may have left.
func (r *UninstallResult) clear(path string) error {
	_, err := r.remove(path)
	return err
}

// remove removes the file at path, if it is there. One that may be a running
// program's is left, and told of when all the rest is done.
func (r *UninstallResult) remove(path string) (removed bool, err error) {
	err = os.Remove(path)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case inUse(err):
		r.inUse = append(r.inUse, path)
		return false, nil
	}
	return false, program.IOFailed("removing", path, err)
}

// removeDir removes the directory dir while it holds nothing. A link the
// user put in its place stays. That a directory stays is told, with the
// reason, and fails nothing: another install or uninstall may be at work in it
// by now. Whether something is in it is looked at, not read off the error,
// which differs by system and moment.
func (r *UninstallResult) removeDir(dir string) {
	info, err := os.Lstat(dir)
	if err == nil && !info.IsDir() {
		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 { // irregular: a junction, Windows' other link
			r.KeptDirs = append(r.KeptDirs, KeptDir{Path: dir, Reason: Link})
		}
		return // a file in its place is no directory left
	}
	if err == nil {
		err = os.Remove(dir) // never what is in it
	}
	if err == nil {
		r.Removed = append(r.Removed, dir)
		return
	}
	switch inside, look := os.ReadDir(dir); {
	case errors.Is(look, fs.ErrNotExist): // gone, by whoever's hand
	case len(inside) > 0:
		r.KeptDirs = append(r.KeptDirs, KeptDir{Path: dir, Reason: NotEmpty})
	default:
		r.KeptDirs = append(r.KeptDirs, KeptDir{Path: dir, Reason: NotRemoved, Error: err.Error()})
	}
}
