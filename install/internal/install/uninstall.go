package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mingosx/mingos/install/internal/codes"
	"github.com/mingosx/mingos/install/internal/layout"
)

// UninstallResult is what an uninstall did.
type UninstallResult struct {
	Outcome  Outcome  `json:"outcome"`
	KeptDirs []string `json:"kept_dirs"` // mingos's own directories that are still there
	PathHint string   `json:"path_hint"` // where the PATH entry an install added still is, and why, as a person reads it; "" when it is nowhere

	left     []leftFile // files the system did not remove
	inTheWay string     // the kind of what is in the command's place and is not mingos
}

// Stays is what the uninstall left of mingos, as a person reads it, "" when
// there is nothing: the PATH entry, and the directories no other of them lies
// around.
func (r UninstallResult) Stays() string {
	said := r.PathHint
	for _, dir := range r.KeptDirs {
		if !slices.Contains(r.KeptDirs, filepath.Dir(dir)) {
			said += "\nKept, with what is in it: " + dir
		}
	}
	return strings.TrimPrefix(said, "\n")
}

// leftFile is a file the system did not remove, and what it said.
type leftFile struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// Uninstall removes the files an install puts in place, mingos's own
// directories while they are empty, and what an install added to the user's
// PATH. It needs no release directory. Something else in the command's place,
// and a file the system does not remove, are left there; the rest goes, and then
// the uninstall fails, telling of such files first and, once there are none, of
// what is in the command's place. The installed installer cannot do this on a
// system that removes no running program: it refuses before it touches anything.
func Uninstall(c Config) (UninstallResult, error) {
	if !removesRunning && slices.ContainsFunc(c.Places.Programs, func(p layout.Program) bool { return sameFile(c.Program, p.Path) }) {
		return UninstallResult{}, codes.SelfUninstall.Fail(map[string]string{"path": c.Program},
			"%s is running and cannot remove itself", c.Program)
	}
	r := UninstallResult{Outcome: AlreadyUninstalled, KeptDirs: []string{}}
	err := alone(c, func() error { return run(r.removal(c)) })
	switch {
	case err != nil:
		return r, err
	case len(r.left) > 0:
		said := "these files of mingos could not be removed:"
		for _, f := range r.left {
			said += "\n  " + f.Error
		}
		return r, codes.NotRemoved.Fail(map[string]any{"files": r.left}, "%s", said)
	case r.inTheWay != "":
		path := c.Places.Command().Path
		return r, codes.TargetNotOurs.Fail(map[string]any{"path": path, "kind": r.inTheWay, "kept_dirs": r.KeptDirs, "path_hint": r.PathHint},
			"%s", strings.TrimSpace(notMingos(path, r.inTheWay)+"; mingos itself is gone\n"+r.Stays()))
	}
	return r, nil
}

// removal is what an uninstall does, in order, each step changing at most one
// file on disk.
func (r *UninstallResult) removal(c Config) []func() error {
	steps := clearPathLeftovers(c)
	for _, p := range slices.Backward(c.Places.Programs) {
		for _, path := range slices.Backward(p.Files()) {
			for _, left := range leftovers(path) {
				steps = append(steps, func() error { r.gone(left, os.Remove(left)); return nil })
			}
			steps = append(steps, func() error { return r.remove(p, path) })
		}
	}
	steps = append(steps, takeOffPath(c, func(hint string) { r.PathHint = strings.TrimPrefix(r.PathHint+"\n"+hint, "\n") })...)
	for _, dir := range c.Places.Dirs {
		steps = append(steps, func() error { r.removeDir(dir); return nil })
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
		r.inTheWay = kind
		return nil
	}
	err = os.Remove(path)
	if r.gone(path, err) {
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
// nothing.
func (r *UninstallResult) removeDir(dir string) {
	if info, err := os.Lstat(dir); err == nil && info.IsDir() {
		_ = os.Remove(dir) // never what is in it
	}
	if info, err := os.Stat(dir); err == nil && info.IsDir() { // a file in its place is no directory left
		r.KeptDirs = append(r.KeptDirs, dir)
	}
}
