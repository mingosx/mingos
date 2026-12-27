package install

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/install/internal/program"
)

// UninstallResult is what an uninstall did.
type UninstallResult struct {
	Outcome  Outcome  `json:"outcome"`
	Removed  []string `json:"removed"`   // files and directories removed, the lock and what a stopped run left aside
	KeptDirs []string `json:"kept_dirs"` // mingos's own directories left: something else is in them, or they are links

	notOurs error // what is in the command's place is not mingos
}

// Uninstall removes the three files an install puts in place, the lock file
// and mingos's own directories, those while they are empty. It needs no
// release directory. When something else is in the command's place, it is left
// there, the rest goes, and then the uninstall fails, saying where it is.
//
// The installed installer cannot do this on a system that removes no
// running program: it refuses before it touches anything.
func Uninstall(c Config) (UninstallResult, error) {
	if !removesRunning && sameFile(c.Program, c.Places.Installer.Path) {
		return UninstallResult{}, program.CodeSelfUninstall.Fail(map[string]string{"path": c.Places.Installer.Path},
			"%s is running and cannot remove itself", c.Places.Installer.Path)
	}
	r := UninstallResult{Outcome: AlreadyUninstalled, Removed: []string{}, KeptDirs: []string{}}
	err := locked(c, func(l *lock.Lock) error { return run(r.removal(c, l)) })
	return r, cmp.Or(err, r.notOurs)
}

// removal is what an uninstall does while it holds the lock, in order, each
// step changing at most one file on disk. The lock goes after every other
// file: whoever takes it next finds nothing half removed, only directories
// that may be going.
func (r *UninstallResult) removal(c Config, held *lock.Lock) []func() error {
	root, installer := c.Places.Root, c.Places.Installer
	steps := append(clearing(root.Path), func() error { return r.removeCommand(root) })
	for _, path := range []string{installer.Manifest, installer.Path} {
		steps = append(steps, clearing(path)...)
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
		steps = append(steps, func() error { return r.removeDir(dir) })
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
	err := os.Remove(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return program.IOFailed("removing", path, err)
	}
	r.Outcome = Uninstalled
	r.Removed = append(r.Removed, path)
	return nil
}

// removeDir removes the directory dir while it holds nothing. A link the
// user put in its place stays.
func (r *UninstallResult) removeDir(dir string) error {
	info, err := os.Lstat(dir)
	if err == nil && !info.IsDir() {
		r.KeptDirs = append(r.KeptDirs, dir)
		return nil
	}
	if err == nil {
		err = os.Remove(dir) // never what is in it
	}
	switch {
	case err == nil:
		r.Removed = append(r.Removed, dir)
	case errors.Is(err, fs.ErrNotExist):
	case holdsAnything(dir):
		r.KeptDirs = append(r.KeptDirs, dir)
	default:
		return program.IOFailed("removing", dir, err)
	}
	return nil
}

func holdsAnything(dir string) bool {
	entries, _ := os.ReadDir(dir) // unreadable: then why it was not removed is the error to tell
	return len(entries) > 0
}
