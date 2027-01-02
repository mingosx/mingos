// Package registry reads the components directory into the words the root
// can forward and the manifests it set aside. Help and forwarding both read
// through it.
package registry

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mingosx/mingos/root/contract"
)

// Word is a word the root can forward.
type Word struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Component   string `json:"component"` // the manifest's file name without .json
	Program     string `json:"-"`
	Default     bool   `json:"-"` // a bare mingos at a terminal stands for it
}

// Broken is a manifest set aside.
type Broken struct {
	File    string           `json:"file"` // file name inside the components directory
	Problem contract.Problem `json:"problem"`
	Detail  string           `json:"detail"`
}

// Registry is the components directory as the root sees it, in the order of
// the manifests' file names.
type Registry struct {
	Words  []Word
	Broken []Broken
}

// Empty is the registry of no component; its lists print as [], not null.
func Empty() *Registry { return &Registry{Words: []Word{}, Broken: []Broken{}} }

// Load reads dir. A directory that does not exist holds no components; one
// that cannot be read is an error, and the registry then empty. Each manifest
// is judged on its own: one that cannot be read or used is set aside, the
// others count. The programs the manifests point at are not looked at, nor
// whether two claim one word: no two of one release do (the test of
// components/install/internal/layout), but a manifest an older release left may.
func Load(dir string) (*Registry, error) {
	r := Empty()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	for _, e := range entries {
		component, is := strings.CutSuffix(e.Name(), ".json")
		if !is {
			continue
		}
		m, bad := read(filepath.Join(dir, e.Name()), component)
		if bad != nil {
			r.Broken = append(r.Broken, Broken{e.Name(), bad.Problem, bad.Detail})
			continue
		}
		for _, w := range m.Words {
			r.Words = append(r.Words, Word{Name: w.Name, Description: w.Description, Component: component, Program: m.Program, Default: w.Default})
		}
	}
	return r, nil
}

// read reads and judges the manifest of component, the file at path.
func read(path, component string) (contract.Manifest, *contract.Error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return contract.Manifest{}, &contract.Error{Problem: contract.ProblemUnreadable, Detail: err.Error()}
	}
	m, bad := contract.Decode(data)
	if bad == nil && !contract.ValidName(component) {
		bad = &contract.Error{Problem: contract.ProblemUnparsable,
			Detail: fmt.Sprintf("the component's name, %q, is not a lower-case letter followed by lower-case letters and digits", component)}
	}
	return m, bad
}
