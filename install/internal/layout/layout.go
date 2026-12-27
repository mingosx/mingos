// Package layout is the one table of the programs mingos is made of — name,
// main package, place, words — and says where the installer puts them and
// its own files, below the base directories shared/basedir gives.
//
// What each family of systems spells its own way is in a file per system.
package layout

import (
	"encoding/json"
	"path/filepath"
	"slices"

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

// rootPackage is the import path of the root's main package, and what every
// installer out there knows the installed command by. Before it changes, a
// release must go out whose installer takes both paths for the root's: an
// older one refuses every update to a root of another path.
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
// writes on this system, built on the base directories. The two programs
// have a name each for what concerns that one; what concerns every program
// goes by Programs.
type Places struct {
	Root      Program // on PATH
	Installer Program // off PATH
	Lock      string  // the side lock file

	// Dirs are mingos's own directories, in the order an uninstall removes
	// them: none before one that lies in it. Every other directory on the way
	// to a place is shared with other programs, and stays.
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

// Resolve builds the places on the base directories of env.
func Resolve(env basedir.Env) (Places, error) {
	programs, err := basedir.Programs(env)
	if err != nil {
		return Places{}, err
	}
	data, err := basedir.Data(env)
	if err != nil {
		return Places{}, err
	}
	cache, err := basedir.Cache(env)
	if err != nil {
		return Places{}, err
	}
	components, err := contract.ComponentsDir(env)
	if err != nil {
		return Places{}, err
	}
	p := Places{
		Root: Program{Name: RootName, Package: rootPackage, Path: filepath.Join(programs, rootFile)},
		Installer: Program{Name: program.Name, Package: "github.com/mingosx/mingos/install/cmd/mingos-install",
			Path:  filepath.Join(data, "mingos", "programs", installerFile),
			Words: []contract.Word{Install, Uninstall}, Manifest: filepath.Join(components, "install.json")},
		Lock: filepath.Join(cache, "mingos", "install.lock"),
	}
	if dir := filepath.Dir(p.Root.Path); dir != programs { // on Windows the root has a directory of its own
		p.Dirs = append(p.Dirs, dir)
	}
	p.Dirs = append(p.Dirs, components, filepath.Dir(p.Installer.Path), filepath.Join(data, "mingos"), filepath.Dir(p.Lock))
	p.Dirs = slices.Compact(p.Dirs) // on Windows the last two are one
	return p, nil
}
