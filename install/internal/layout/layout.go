// Package layout says where the installer puts its files, below the base
// directories shared/basedir gives; the files of a release directory are
// named by the release format, install/contract.
//
// The spelling of each family of systems is plain data (Unix, Windows), so
// either can be checked on any system; a file per system picks the one in
// use (Current).
package layout

import (
	"path/filepath"

	format "github.com/mingosx/mingos/install/contract"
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
	Release   []string // below basedir.Cache: the fixed release directory
}

// Unix is the spelling on macOS and Linux.
func Unix() Spelling {
	return Spelling{
		Root:      []string{"mingos"},
		Installer: []string{"mingos", "programs", "mingos-install"},
		Receipt:   []string{"mingos", "install", "receipt.json"},
		Lock:      []string{"mingos", "install.lock"},
		Release:   format.FixedDir(),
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
		Release:   format.FixedDir(),
	}
}

// ReleaseName is the file name of program built for goos and goarch in a
// release directory, as the release format (install/contract) names it.
func ReleaseName(program, goos, goarch string) string {
	return format.FileName(program, goos, goarch)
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

// Component is the installer's component name: its manifest is
// <Component>.json in the components directory.
const Component = "install"

// Places are the absolute paths of everything the installer reads and
// writes on this system, built on the base directories.
type Places struct {
	Root      string // the root program, on PATH
	Installer string // the installer program, off PATH
	Manifest  string // its manifest in the root's components directory
	Receipt   string // the install record
	Lock      string // the side lock file
	Release   string // the fixed release directory a first install names
	Bases     Bases
}

// Bases are the base directories the places were built on, each with the
// variable it came from.
type Bases struct {
	Programs basedir.Dir `json:"programs"`
	Data     basedir.Dir `json:"data"`
	Cache    basedir.Dir `json:"cache"`
}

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
	below := func(base basedir.Dir, elems []string) string {
		return filepath.Join(append([]string{base.Path}, elems...)...)
	}
	return Places{
		Root:      below(programs, sp.Root),
		Installer: below(data, sp.Installer),
		Manifest:  filepath.Join(components.Path, Component+".json"),
		Receipt:   below(data, sp.Receipt),
		Lock:      below(cache, sp.Lock),
		Release:   below(cache, sp.Release),
		Bases:     Bases{Programs: programs, Data: data, Cache: cache},
	}, nil
}
