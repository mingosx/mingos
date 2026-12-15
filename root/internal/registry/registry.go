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
	Name        string
	Description string
	Component   string // the manifest's file name without .json
	Program     string
}

// Broken is a manifest set aside.
type Broken struct {
	File    string // file name inside the components directory
	Problem contract.Problem
	Detail  string
}

// Conflict is a word claimed by more than one component.
type Conflict struct {
	Word       string
	Components []string // sorted
}

// Registry is the components directory as the root sees it.
type Registry struct {
	Words     []Word // sorted by Name; conflicting words are not here
	Broken    []Broken
	Conflicts []Conflict
}

const suffix = ".json"

// Load reads dir. A directory confirmed not to exist holds no components;
// one that exists but cannot be read is an error — so is one that cannot be
// looked at because a link on its path leads nowhere (an unmounted disk).
// Each manifest is judged on its own: one that cannot be read or used is
// set aside, the others count. The programs the manifests point at are not
// looked at.
func Load(dir string) (*Registry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if err := confirmAbsent(dir); err != nil {
			return nil, err
		}
		return &Registry{}, nil
	}
	if err != nil {
		return nil, err
	}
	r := &Registry{}
	claims := map[string][]Word{}
	for _, e := range entries { // sorted by file name
		name := e.Name()
		if !strings.HasSuffix(name, suffix) {
			continue
		}
		words, b := read(dir, name)
		if b != nil {
			r.Broken = append(r.Broken, *b)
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

// confirmAbsent is called once reading dir said it does not exist. It is
// absent only when the deepest part of its path that does exist is a
// directory; when that part is a link to nothing, dir could not be looked
// at, and that is an error.
func confirmAbsent(dir string) error {
	for p := filepath.Clean(dir); ; p = filepath.Dir(p) {
		_, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist) && p != filepath.Dir(p):
			continue
		case err != nil:
			return fmt.Errorf("components directory %s: %w", dir, err)
		}
		info, err := os.Stat(p)
		switch {
		case err != nil:
			return fmt.Errorf("components directory %s cannot be looked at: %s is a link to nothing: %w", dir, p, err)
		case !info.IsDir():
			return fmt.Errorf("components directory %s cannot be looked at: %s is not a directory", dir, p)
		}
		return nil
	}
}

// read judges one manifest file: the words it claims, or why it is set
// aside.
func read(dir, file string) ([]Word, *Broken) {
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return nil, &Broken{File: file, Problem: contract.ProblemUnreadable, Detail: err.Error()}
	}
	m, err := contract.Decode(data)
	var ce *contract.Error
	switch {
	case errors.As(err, &ce):
		return nil, &Broken{File: file, Problem: ce.Problem, Detail: ce.Detail}
	case err != nil:
		panic(fmt.Sprintf("registry: contract.Decode returned %T, not a *contract.Error: %v", err, err))
	}
	component := strings.TrimSuffix(file, suffix)
	if !contract.ValidName(component) {
		return nil, &Broken{File: file, Problem: contract.ProblemInvalidComponentName,
			Detail: fmt.Sprintf("component name %q is not a lower-case letter followed by lower-case letters and digits", component)}
	}
	words := make([]Word, len(m.Words))
	for i, w := range m.Words {
		words[i] = Word{Name: w.Name, Description: w.Description, Component: component, Program: m.Program}
	}
	return words, nil
}
