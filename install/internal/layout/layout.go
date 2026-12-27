// Package layout is the one table of the programs mingos is made of — name,
// place, words — and says where the installer puts them, below the directories
// shared/basedir gives. A new component is one more entry at the end of
// components (Resolve).
//
// What each family of systems spells its own way is in a file per system.
package layout

import (
	"path/filepath"

	installcontract "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
)

// TempName is the one temporary file the installer writes next to target
// before it renames it into place: same directory, a fixed name, never
// ending in .json (the root reads every .json file of the components
// directory as a manifest).
func TempName(target string) string {
	return filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".installing")
}

// Places are the absolute paths of everything the installer reads and
// writes on this system, as --help prints them.
type Places struct {
	// Programs are all of them, in the order an install puts them in place: the
	// command last, so that it leads to no program not there yet.
	Programs []Program `json:"programs"`

	// Dirs are mingos's own directories, in the order an uninstall removes
	// them: the command's, where it has one, then that of the other programs and
	// the one it lies in. Every other directory on the way to a place is shared
	// with other programs, and stays.
	Dirs []string `json:"-"`

	// Home is the directory mingos's own lies in.
	Home string `json:"-"`
}

// Command is the root, the one program a person runs by name.
func (p Places) Command() Program { return p.Programs[len(p.Programs)-1] }

// Program is one of the programs mingos is made of.
type Program struct {
	Name     string          `json:"name"`               // the "program" of its identity and the start of its file name in a release
	Path     string          `json:"path"`               // where it goes, absolute
	Words    []contract.Word `json:"-"`                  // the words it claims; none: it has no manifest
	Manifest string          `json:"manifest,omitempty"` // where its manifest goes, absolute; "" when it has none

	// Package is the import path of its main package, for a program that goes
	// where others' programs lie too, as the root alone does: only one built of
	// it is taken for this one. "": it goes into mingos's own directory, where
	// its name says enough.
	Package string `json:"-"`
}

// Files are p's files, in the order an install puts them in place.
func (p Program) Files() []string {
	if p.Manifest == "" {
		return []string{p.Path}
	}
	return []string{p.Path, p.Manifest}
}

// claims are words as a manifest has them.
func claims(words ...cli.Word) []contract.Word {
	var claimed []contract.Word
	for _, w := range words {
		claimed = append(claimed, contract.Word{Name: w.Name, Description: w.Description})
	}
	return claimed
}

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
	own := filepath.Dir(bin)
	components := []Program{
		{Name: installcontract.Name, Path: filepath.Join(bin, installcontract.Name+Exe),
			Words:    claims(installcontract.Install, installcontract.Uninstall),
			Manifest: filepath.Join(bin, "install.json")},
	}
	command := Program{Name: contract.Name, Path: filepath.Join(programs, commandFile), Package: contract.Package}
	p := Places{
		Programs: append(components, command),
		Dirs:     []string{bin, own},
		Home:     filepath.Dir(own),
	}
	if dir := filepath.Dir(p.Command().Path); dir != programs { // on Windows the command has a directory of its own
		p.Dirs = append([]string{dir}, p.Dirs...)
	}
	return p, nil
}
