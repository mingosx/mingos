// Package registry reads the components directory into the words the root
// can forward, the manifests it set aside, and the words two components
// both claim. Help and forwarding both read through it.
package registry

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mingosx/mingos/root/contract"
)

// Word is a word the root can forward.
type Word struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Component   string `json:"component"` // the manifest's file name without .json
	Program     string `json:"-"`
}

// Broken is a manifest set aside.
type Broken struct {
	File    string           `json:"file"` // file name inside the components directory
	Problem contract.Problem `json:"problem"`
	Detail  string           `json:"detail"`
}

// Conflict is a word claimed by more than one component.
type Conflict struct {
	Word       string   `json:"word"`
	Components []string `json:"components"` // sorted
}

// Registry is the components directory as the root sees it, and as its --help
// prints it.
type Registry struct {
	Words     []Word     `json:"words"` // sorted by Name; conflicting words are not here
	Broken    []Broken   `json:"broken"`
	Conflicts []Conflict `json:"conflicts"`
}

// Empty is the registry of no component; its lists print as [], not null.
func Empty() *Registry {
	return &Registry{Words: []Word{}, Broken: []Broken{}, Conflicts: []Conflict{}}
}

const suffix = ".json"

// Load reads dir. A directory that does not exist holds no components; one
// that cannot be read is an error, and the registry then empty. Each manifest
// is judged on its own: one that cannot be read or used is set aside, the
// others count. The programs the manifests point at are not looked at.
func Load(dir string) (*Registry, error) {
	r := Empty()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	claims := map[string][]Word{}
	for _, e := range entries { // sorted by file name
		name := e.Name()
		if !strings.HasSuffix(name, suffix) {
			continue
		}
		words, bad := read(dir, name)
		if bad != nil {
			r.Broken = append(r.Broken, Broken{name, bad.Problem, bad.Detail})
			continue
		}
		for _, w := range words {
			claims[w.Name] = append(claims[w.Name], w)
		}
	}
	for name, ws := range claims {
		if len(ws) == 1 {
			r.Words = append(r.Words, ws[0])
			continue
		}
		c := Conflict{Word: name}
		for _, w := range ws {
			c.Components = append(c.Components, w.Component)
		}
		slices.Sort(c.Components)
		r.Conflicts = append(r.Conflicts, c)
	}
	slices.SortFunc(r.Words, func(a, b Word) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(r.Conflicts, func(a, b Conflict) int { return strings.Compare(a.Word, b.Word) })
	return r, nil
}

// read judges one manifest file: the words it claims, or why it is set
// aside.
func read(dir, file string) ([]Word, *contract.Error) {
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return nil, &contract.Error{Problem: contract.ProblemUnreadable, Detail: err.Error()}
	}
	m, bad := contract.Decode(data)
	component := strings.TrimSuffix(file, suffix)
	switch {
	case bad != nil:
		return nil, bad
	case !contract.ValidName(component):
		return nil, &contract.Error{Problem: contract.ProblemUnparsable,
			Detail: fmt.Sprintf("the component's name, %q, is not a lower-case letter followed by lower-case letters and digits", component)}
	}
	words := make([]Word, len(m.Words))
	for i, w := range m.Words {
		words[i] = Word{Name: w.Name, Description: w.Description, Component: component, Program: m.Program}
	}
	return words, nil
}
