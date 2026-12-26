// Package layout is the one table of the programs mingos is made of — name,
// main package, place, words — and says where the installer puts them and
// its own files, below the base directories shared/basedir gives.
//
// The spelling of each family of systems is plain data (Unix, Windows), so
// either can be checked on any system; a file per system picks the one in
// use (Current).
package layout

import (
	"path/filepath"

	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
)

// Spelling is where the installer's files go on one family of systems:
// each path is a list of path elements below a base directory.
type Spelling struct {
	Root      []string // below basedir.Programs: the root program
	Installer []string // below basedir.Data: the installer program
	Receipt   []string // below basedir.Data: the install record
	Lock      []string // below basedir.Cache: the side lock file
}

// Unix is the spelling on macOS and Linux.
func Unix() Spelling {
	return Spelling{
		Root:      []string{"mingos"},
		Installer: []string{"mingos", "programs", "mingos-install"},
		Receipt:   []string{"mingos", "install", "receipt.json"},
		Lock:      []string{"mingos", "install.lock"},
	}
}

// Windows is the spelling on Windows. It is plain data, so it can be
// checked on any system.
func Windows() Spelling {
	return Spelling{
		Root:      []string{"mingos", "mingos.exe"},
		Installer: []string{"mingos", "programs", "mingos-install.exe"},
		Receipt:   []string{"mingos", "install", "receipt.json"},
		Lock:      []string{"mingos", "install.lock"},
	}
}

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

// The installer's words, as its manifest claims them and its command
// describes them.
var (
	Install = contract.Word{Name: "install",
		Description: "put the root on PATH and this installer beside it from a release directory, or replace both with that release's build; the same build again changes nothing"}
	Uninstall = contract.Word{Name: "uninstall",
		Description: "remove what the install record says the installer put down, and nothing else"}
)

// Places are the absolute paths of everything the installer reads and
// writes on this system, built on the base directories.
type Places struct {
	Root      Program `json:"root"`      // on PATH
	Installer Program `json:"installer"` // off PATH
	Receipt   string  `json:"receipt"`   // the install record
	Lock      string  `json:"lock"`      // the side lock file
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

// Resolve builds the places on the base directories of env, spelled the
// way this system spells them.
func Resolve(env basedir.Env) (Places, error) {
	sp := Current()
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
	below := func(base string, elems []string) string {
		return filepath.Join(append([]string{base}, elems...)...)
	}
	return Places{
		Root: Program{Name: RootName, Package: "github.com/mingosx/mingos/root/cmd/mingos", Path: below(programs, sp.Root)},
		Installer: Program{Name: program.Name, Package: "github.com/mingosx/mingos/install/cmd/mingos-install", Path: below(data, sp.Installer),
			Words: []contract.Word{Install, Uninstall}, Manifest: filepath.Join(components, "install.json")},
		Receipt: below(data, sp.Receipt),
		Lock:    below(cache, sp.Lock),
	}, nil
}
