package install

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/receipt"
)

// Kept is an installed file an uninstall left because it was changed: it
// is no longer the one the installer put there.
type Kept struct {
	Path   string       `json:"path"`
	Role   receipt.Role `json:"role"`
	Reason string       `json:"reason"`
}

// UninstallResult is what an uninstall did.
type UninstallResult struct {
	Outcome  Outcome  `json:"outcome"`
	Removed  []string `json:"removed"`   // files and directories removed, the lock file aside
	Kept     []Kept   `json:"kept"`      // installed files left because they were changed
	KeptDirs []string `json:"kept_dirs"` // the installer's directories left because something else is in them
}

// uninstallOrder is the order the installed files go: the manifest first,
// so the root forwards no word to a program on its way out.
var uninstallOrder = []receipt.Role{receipt.RoleManifest, receipt.RoleRoot, receipt.RoleInstaller}

// Uninstall removes what the record says the installer put down — the
// manifest, the root, the installer, the record, then the directories it
// made while they are empty — and nothing else. A file changed since it
// was installed is left and reported. It needs no release directory. No
// record and neither program: nothing to do; a program without a record is a
// failure, since nothing says whose it is. However it ends, the lock file
// goes last.
//
// The installed installer cannot do this on a system that removes no
// running program: it refuses before it touches anything.
func Uninstall(c Config) (UninstallResult, error) {
	if !removesRunning && sameFile(c.Program, c.Places.Installer) {
		return UninstallResult{}, program.Fail(program.CodeSelfUninstall, map[string]string{"path": c.Places.Installer},
			"%s is running and cannot remove itself", c.Places.Installer)
	}
	r := UninstallResult{Outcome: AlreadyUninstalled, Removed: []string{}, Kept: []Kept{}, KeptDirs: []string{}}
	err := locked(c, func(l *lock.Lock) error {
		return cmp.Or(r.uninstall(c), r.removeLock(l, c.Places.Lock)) // both are done, in this order; the first error counts
	})
	return r, err
}

// uninstall is what an uninstall does while it holds the lock.
func (r *UninstallResult) uninstall(c Config) error {
	rec, found, err := readRecord(c.Places.Receipt)
	if err != nil {
		return err
	}
	if !found {
		if err := run(clearing(c.Places.Receipt)); err != nil {
			return err
		}
		return noProgram(c.Places)
	}
	r.Outcome = Uninstalled
	return run(r.steps(c, rec))
}

// steps are what an uninstall removes, in order, each changing at most one
// thing on disk.
func (r *UninstallResult) steps(c Config, rec receipt.Receipt) []func() error {
	var steps []func() error
	owned := rec.Owned()
	for _, f := range ordered(rec.AllFiles()) {
		steps = append(steps, clearing(f.Path)...)
		steps = append(steps, func() error { return r.removeFile(f, owned[f.Path]) })
	}
	steps = append(steps, clearing(c.Places.Receipt)...)
	steps = append(steps, func() error { return r.remove(c.Places.Receipt) })
	for _, d := range slices.Backward(union(rec.AllDirs(), nil)) {
		if d != filepath.Dir(c.Places.Lock) { // on Windows the lock lies among the data: removeLock's
			steps = append(steps, func() error { return r.removeDir(d) })
		}
	}
	return steps
}

// noProgram fails when something is at the root's place or the
// installer's, which no record names; the root is told of first.
func noProgram(p layout.Places) error {
	for _, path := range []string{p.Root, p.Installer} {
		st, err := stateOf(path)
		if err != nil {
			return err
		}
		if st.kind != kindAbsent {
			return program.Fail(program.CodeRecordMissing, map[string]string{"path": path, "record": p.Receipt},
				"nothing was uninstalled: there is no install record %s, and yet %s is there", p.Receipt, path)
		}
	}
	return nil
}

// removeLock ends an uninstall: the lock file goes, and its directory when
// nothing else is in it. An install that waited for the lock may be making
// both anew by then, so a directory that does not go is no failure.
func (r *UninstallResult) removeLock(l *lock.Lock, path string) error {
	if err := l.Remove(); err != nil {
		return program.IOFailed("removing", path, err)
	}
	dir := filepath.Dir(path)
	if err := os.Remove(dir); err != nil {
		r.KeptDirs = append(r.KeptDirs, dir)
		return nil
	}
	r.Removed = append(r.Removed, dir)
	return nil
}

// ordered is each path of files once, in uninstallOrder.
func ordered(files []receipt.File) []receipt.File {
	var out []receipt.File
	for _, role := range uninstallOrder {
		for _, f := range files {
			if f.Role == role && !slices.ContainsFunc(out, func(o receipt.File) bool { return o.Path == f.Path }) {
				out = append(out, f)
			}
		}
	}
	return out
}

// removeFile removes f while it holds one of the fingerprints owned.
func (r *UninstallResult) removeFile(f receipt.File, owned map[string]bool) error {
	st, err := stateOf(f.Path)
	switch {
	case err != nil:
		return err
	case st.kind == kindAbsent:
		return nil
	case st.kind != kindFile || !owned[st.sum]:
		r.Kept = append(r.Kept, Kept{Path: f.Path, Role: f.Role, Reason: "changed since it was installed"})
		return nil
	}
	return r.remove(f.Path)
}

// removeDir removes the directory d while it holds nothing.
func (r *UninstallResult) removeDir(d string) error {
	entries, err := os.ReadDir(d)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return program.IOFailed("reading", d, err)
	case len(entries) > 0:
		r.KeptDirs = append(r.KeptDirs, d)
		return nil
	}
	return r.remove(d)
}

func (r *UninstallResult) remove(path string) error {
	if err := os.Remove(path); err != nil {
		return program.IOFailed("removing", path, err)
	}
	r.Removed = append(r.Removed, path)
	return nil
}
