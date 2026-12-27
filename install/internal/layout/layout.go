// Package layout is the one table of the programs mingos is made of — name,
// main package, place, words — and says where the installer puts them and
// its own files, below the directories shared/basedir gives.
//
// What each family of systems spells its own way is in a file per system.
package layout

import (
	"encoding/json"
	"path/filepath"

	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
)

// TempName is the one temporary file the installer writes next to target
// before it renames it into place: same directory, a fixed name, never
// ending in .json (the root reads every .json file of the components
// directory as a manifest).
func TempName(target string) string {
	return filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".installing")
}

// AsideName is where a program that may be running is moved before its
// replacement is renamed into place, on a system that cannot replace a
// running program's file (Windows): same directory, a fixed name.
func AsideName(target string) string {
	return filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".replaced")
}

// RootName is the root's program name, as its identity says it (root/contract
// FORMAT.md).
const RootName = "mingos"

// rootPackage is the import path of the root's main package, and what an
// installer knows the installed command by. README's line runs the newest
// release's installer over whatever command is there, however old. So the
// release that changes this path, and every one after it, must take both paths
// for the root's until no machine has a command of the old one: an installer
// that knows only the new path neither updates nor uninstalls those. A release
// in between that knows both is no help: a machine may never have run it.
const rootPackage = "github.com/mingosx/mingos/root/cmd/mingos"

// The installer's words, as its manifest claims them and its command
// describes them.
var (
	Install = contract.Word{Name: "install",
		Description: "put the root on PATH and this installer beside it from a release directory, or replace both with that release's build; the same build again changes nothing"}
	Uninstall = contract.Word{Name: "uninstall",
		Description: "remove the root, this installer, its manifest and mingos's own directories once they are empty, and nothing else"}
)

// Places are the absolute paths of everything the installer reads and
// writes on this system. The two programs have a name each for what concerns
// that one; what concerns every program goes by Programs.
type Places struct {
	Root      Program // on PATH
	Installer Program // off PATH
	Lock      string  // the side lock file

	// Dirs are mingos's own directories, in the order an uninstall removes
	// them: the command's, where it has one, then the lock's and the one that
	// lies in. Every other directory on the way to a place is shared with
	// other programs, and stays.
	Dirs []string
}

// MarshalJSON is how --help and an install's result print the places.
func (p Places) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Programs []Program `json:"programs"`
		Lock     string    `json:"lock"`
	}{p.Programs(), p.Lock})
}

// Program is one of the programs mingos is made of.
type Program struct {
	Name     string          `json:"name"`               // the "program" of its identity and the start of its file name in a release
	Package  string          `json:"-"`                  // the import path of its main package
	Path     string          `json:"path"`               // where it goes, absolute
	Words    []contract.Word `json:"-"`                  // the words it claims; none: it has no manifest
	Manifest string          `json:"manifest,omitempty"` // where its manifest goes, absolute; "" when it has none
}

// Programs are all of them, in the order an install puts them in place: the
// root last, so that it leads to no program not there yet.
func (p Places) Programs() []Program { return []Program{p.Installer, p.Root} }

// Resolve builds the places on the directories of env.
func Resolve(env basedir.Env) (Places, error) {
	programs, err := basedir.Programs(env)
	if err != nil {
		return Places{}, err
	}
	bin, err := contract.ComponentsDir(env)
	if err != nil {
		return Places{}, err
	}
	p := Places{
		Root: Program{Name: RootName, Package: rootPackage, Path: filepath.Join(programs, rootFile)},
		Installer: Program{Name: program.Name, Package: "github.com/mingosx/mingos/install/cmd/mingos-install",
			Path:  filepath.Join(bin, installerFile),
			Words: []contract.Word{Install, Uninstall}, Manifest: filepath.Join(bin, "install.json")},
		Lock: filepath.Join(bin, "install.lock"),
		Dirs: []string{bin, filepath.Dir(bin)},
	}
	if dir := filepath.Dir(p.Root.Path); dir != programs { // on Windows the root has a directory of its own
		p.Dirs = append([]string{dir}, p.Dirs...)
	}
	return p, nil
}
