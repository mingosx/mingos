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
	Outcome  Outcome  `json:"outcome"`
	KeptDirs []string `json:"kept_dirs"` // mingos's own directories that are still there
	PathHint string   `json:"path_hint"` // where the PATH entry an install added still is, and why, as a person reads it; "" when it is nowhere

	left     []leftFile // files the system did not remove
	stranger string     // the kind of what is in the command's place and not mingos; "" when nothing is
}

// leftFile is a file the system did not remove, and what it said.
type leftFile struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// Uninstall removes the three files an install puts in place, the lock file
// and mingos's own directories, those while they are empty, and what an
// install added to the user's PATH. It needs no release directory. When
// something else is in the command's place, it is left there, the rest goes,
// and then the uninstall fails, saying where it is. So it does with every file
// the system does not remove; it tells of both at once, so that nobody mends
// the one only to be stopped by the other.
//
// The installed installer cannot do this on a system that removes no
// running program: it refuses before it touches anything.
func Uninstall(c Config) (UninstallResult, error) {
	if !removesRunning && sameFile(c.Program, c.Places.Installer.Path) {
		return UninstallResult{}, program.CodeSelfUninstall.Fail(map[string]string{"path": c.Places.Installer.Path},
			"%s is running and cannot remove itself", c.Places.Installer.Path)
	}
	r := UninstallResult{Outcome: AlreadyUninstalled, KeptDirs: []string{}}
	err := locked(c, func(l *lock.Lock) error { return run(r.removal(c, l)) })
	place := c.Places.Root.Path
	switch {
	case err != nil:
		return r, err
	case len(r.left) == 0 && r.stranger == "":
		return r, nil
	case len(r.left) == 0:
		return r, notOurs(place, r.stranger)
	}
	details := map[string]any{"files": r.left}
	e := program.CodeNotRemoved.Fail(details, "%d of mingos's files could not be removed, the first: %s", len(r.left), r.left[0].Error)
	if r.stranger != "" {
		details["path"], details["kind"] = place, r.stranger
		e.Message = notOurs(place, r.stranger).Message + "; " + e.Message
		e.Hint = "move " + place + " away, or remove it if it is not needed; and of mingos's own files, " + e.Hint
	}
	return r, e
}

// removal is what an uninstall does while it holds the lock, in order, each
// step changing at most one file on disk. The lock goes after every other
// file: whoever takes it next finds no file still to go, only the directories
// it lies in, which may be going.
func (r *UninstallResult) removal(c Config, held *lock.Lock) []func() error {
	steps := clearPathLeftovers(c)
	step := func(do func()) { steps = append(steps, func() error { do(); return nil }) }
	clearing := func(target string) {
		for _, p := range leftovers(target) {
			step(func() { r.gone(p, os.Remove(p)) })
		}
	}
	clearing(c.Places.Root.Path)
	steps = append(steps, func() error { return r.removeCommand(c.Places.Root) })
	steps = append(steps, takeOffPath(c, func(hint string) { r.PathHint = strings.TrimPrefix(r.PathHint+"\n"+hint, "\n") })...)
	for _, path := range []string{c.Places.Installer.Manifest, c.Places.Installer.Path} {
		clearing(path)
		step(func() { r.removeInstalled(path) })
	}
	for _, dir := range c.Places.Dirs {
		if dir == filepath.Dir(c.Places.Lock) {
			step(func() { r.gone(c.Places.Lock, held.Remove()) })
		}
		step(func() { r.removeDir(dir) })
	}
	return steps
}

// removeCommand removes the root. Anything else in its place is left, and
// told of when all the rest is done.
func (r *UninstallResult) removeCommand(root layout.Program) error {
	kind, err := stranger(root)
	switch {
	case err != nil:
		return err
	case kind != "":
		r.stranger = kind
	default:
		r.removeInstalled(root.Path)
	}
	return nil
}

// removeInstalled removes one of the three files an install puts in place.
func (r *UninstallResult) removeInstalled(path string) {
	if r.gone(path, os.Remove(path)) {
		r.Outcome = Uninstalled
	}
}

// gone says whether a removal of the file at path that ended with err took
// it away. One the system did not remove is told of when all the rest is done.
func (r *UninstallResult) gone(path string, err error) bool {
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		r.left = append(r.left, leftFile{path, err.Error()})
	}
	return err == nil
}

// removeDir removes the directory dir while it holds nothing. A link the
// user put in its place stays. That a directory stays is told and fails
// nothing: another install or uninstall may be at work in it by now.
func (r *UninstallResult) removeDir(dir string) {
	if info, err := os.Lstat(dir); err == nil && info.IsDir() {
		_ = os.Remove(dir) // never what is in it
	}
	if info, err := os.Stat(dir); err == nil && info.IsDir() { // a file in its place is no directory left
		r.KeptDirs = append(r.KeptDirs, dir)
	}
}
