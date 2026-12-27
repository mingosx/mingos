package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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

	left    []leftFile // files the system did not remove
	notOurs error      // what is in the command's place is not mingos
}

// leftFile is a file the system did not remove, and what it said.
type leftFile struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// Uninstall removes the files an install puts in place, the lock file
// and mingos's own directories, those while they are empty, and what an
// install added to the user's PATH. It needs no release directory. Something
// else in the command's place, and a file the system does not remove, are left
// there; the rest goes, and then the uninstall fails, telling of such files
// first and, once there are none, of what is in the command's place.
// The installed installer cannot do this on a system that removes no running
// program: it refuses before it touches anything.
func Uninstall(c Config) (UninstallResult, error) {
	if !removesRunning && slices.ContainsFunc(c.Places.Programs, func(p layout.Program) bool { return sameFile(c.Program, p.Path) }) {
		return UninstallResult{}, program.CodeSelfUninstall.Fail(map[string]string{"path": c.Program},
			"%s is running and cannot remove itself", c.Program)
	}
	r := UninstallResult{Outcome: AlreadyUninstalled, KeptDirs: []string{}}
	err := locked(c, func(l *lock.Lock) error { return run(r.removal(c, l)) })
	switch {
	case err != nil:
		return r, err
	case len(r.left) > 0:
		return r, program.CodeNotRemoved.Fail(map[string]any{"files": r.left},
			"%d of mingos's files could not be removed, the first: %s", len(r.left), r.left[0].Error)
	}
	return r, r.notOurs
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
	for _, p := range slices.Backward(c.Places.Programs) {
		for _, path := range slices.Backward(p.Files()) {
			clearing(path)
			steps = append(steps, func() error { return r.remove(p, path) })
		}
	}
	steps = append(steps, takeOffPath(c, func(hint string) { r.PathHint = strings.TrimPrefix(r.PathHint+"\n"+hint, "\n") })...)
	for _, dir := range c.Places.Dirs {
		if dir == filepath.Dir(c.Places.Lock) {
			step(func() { r.gone(c.Places.Lock, held.Remove()) })
		}
		step(func() { r.removeDir(dir) })
	}
	return steps
}

// remove removes path, one of p's files. Anything else in p's place is left,
// and told of when all the rest is done.
func (r *UninstallResult) remove(p layout.Program, path string) error {
	kind, err := stranger(p)
	switch {
	case err != nil:
		return err
	case kind != "":
		r.notOurs = notOurs(p.Path, kind)
	case r.gone(path, os.Remove(path)):
		r.Outcome = Uninstalled
	}
	return nil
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
