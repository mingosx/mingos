package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/mingosx/mingos/install/internal/layout"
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
	Outcome       Outcome  `json:"outcome"`
	Removed       []string `json:"removed"`   // files and directories removed
	Kept          []Kept   `json:"kept"`      // installed files left because they were changed
	KeptDirs      []string `json:"kept_dirs"` // directories it made, left because something else is in them
	Source        string   `json:"source"`    // the release directory the record named; "" when there was no record
	SourcePresent bool     `json:"source_present"`
	Restore       string   `json:"restore"` // how to install it again
}

// uninstallOrder is the order the installed files go: the manifest first,
// so the root forwards no word to a program on its way out.
var uninstallOrder = []receipt.Role{receipt.RoleManifest, receipt.RoleRoot, receipt.RoleInstaller}

// Uninstall removes what the record says the installer put down — the
// manifest, the root, the installer, the record, then the directories it
// made while they are empty — and nothing else. A file changed since it
// was installed is left and reported. No record: nothing to do. It needs no
// release directory; one that is gone is said so, since installing again
// then needs it built again.
func Uninstall(c Config) (r UninstallResult, err error) {
	source := "" // until the record names one
	defer func() { err = reachable(c, source, err) }()
	l, err := acquire(c)
	if err != nil {
		return UninstallResult{}, err
	}
	defer l.Release()
	rec, found, err := readRecord(c.Places.Receipt)
	if err != nil {
		return UninstallResult{}, err
	}
	r = UninstallResult{Outcome: AlreadyUninstalled, Removed: []string{}, Kept: []Kept{}, KeptDirs: []string{}}
	if !found {
		return r, nil
	}
	r.Outcome, r.Source = Uninstalled, rec.Source
	if rec.Source != "" {
		source = rec.Source
	}
	owned := rec.Owned()
	for _, f := range ordered(rec.AllFiles()) {
		if err := r.removeFile(f, owned); err != nil {
			return r, err
		}
	}
	if err := clearLeftovers(c.Places.Receipt); err != nil {
		return r, err
	}
	if err := os.Remove(c.Places.Receipt); err != nil {
		return r, program.IOFailed("removing", c.Places.Receipt, err)
	}
	r.Removed = append(r.Removed, c.Places.Receipt)
	for _, d := range slices.Backward(union(rec.AllDirs(), nil)) {
		if err := r.removeDir(d); err != nil {
			return r, err
		}
	}
	r.SourcePresent, r.Restore = restore(c, rec.Source)
	return r, nil
}

// restore says whether the release directory dir ("" when the record
// named none) is there and how to install from it again: from dir, or
// else from a release got as README says.
func restore(c Config, dir string) (present bool, how string) {
	if dir == "" {
		return false, GetRelease(c)
	}
	problem := releaseProblem(dir)
	run := "run " + FirstInstall(c, dir)
	if problem == "" {
		return true, run
	}
	return false, "the release directory " + dir + " " + problem + ": build it again there (or make it readable), then " + run + "; or " + GetRelease(c)
}

// releaseProblem is what keeps the release directory dir from being
// used: "" when it is a directory, else what was found.
func releaseProblem(dir string) string {
	info, err := os.Stat(dir)
	switch {
	case err == nil && info.IsDir():
		return ""
	case err == nil:
		return "is not a directory"
	case errors.Is(err, fs.ErrNotExist):
		return "is gone"
	}
	return "cannot be looked at (" + err.Error() + ")"
}

// reachable fills in the command a failed uninstall's next step runs
// again, when the one the caller typed no longer works: the root forwarded
// this uninstall, and the manifest is gone, so the root forwards it no
// more. Each code keeps its own next step; only the command changes — the
// installer in the release directory dir ("" while the record names none),
// or else the installed one while it is still there, or else the
// installer of a release got as README says.
func reachable(c Config, dir string, err error) error {
	var e *program.Error
	if !c.Forwarded || exists(c.Places.Manifest) || !errors.As(err, &e) {
		return err
	}
	name := layout.ReleaseName(program.Name, c.Want.GOOS, c.Want.GOARCH)
	problem := "is not named by the install record"
	if dir != "" {
		problem = releaseProblem(dir)
	}
	switch {
	case problem == "":
		e.Again = Quote(filepath.Join(dir, name)) + " uninstall"
	case exists(c.Places.Installer):
		e.Again = Quote(c.Places.Installer) + " uninstall"
	case dir != "":
		e.Again = Quote(filepath.Join(dir, name)) + " uninstall once the release directory, which " + problem + ", is built again"
	default:
		e.Again = name + " uninstall in a release downloaded as README says, " + program.Readme
	}
	return e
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

func (r *UninstallResult) removeFile(f receipt.File, owned map[string]map[string]bool) error {
	if err := clearLeftovers(f.Path); err != nil {
		return err
	}
	st, err := stateOf(f.Path)
	switch {
	case err != nil:
		return err
	case st.kind == kindAbsent:
		return nil
	case st.kind != kindFile || !owned[f.Path][st.sum]:
		r.Kept = append(r.Kept, Kept{Path: f.Path, Role: f.Role, Reason: "changed since it was installed"})
		return nil
	}
	if err := os.Remove(f.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return program.IOFailed("removing", f.Path, err)
	}
	r.Removed = append(r.Removed, f.Path)
	return nil
}

func (r *UninstallResult) removeDir(d string) error {
	fate, err := removeIfEmpty(d)
	if err != nil {
		return program.IOFailed("removing", d, err)
	}
	switch fate {
	case dirRemoved:
		r.Removed = append(r.Removed, d)
	case dirLeft:
		r.KeptDirs = append(r.KeptDirs, d)
	case dirAbsent:
	}
	return nil
}
