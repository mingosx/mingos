// Package discover finds a module's tests the way the go command sees them
// on this platform: which test files Go builds here and which ones its build
// constraints exclude, the top-level units go test runs from each (tests,
// fuzz targets with their seed corpus, examples with an output comment),
// their declared tier, and whether each test package goes through the
// sealing module.
package discover

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-test/internal/gocmd"
)

// Test is one top-level unit go test runs: TestXxx, FuzzXxx, or an
// ExampleXxx that has an output comment.
type Test struct {
	Package string `json:"package"`
	Name    string `json:"test"`
	Tier    int    `json:"tier"`
	// Switch is the environment variable a //mingos:switch directive puts
	// the test behind; "" when it is behind none.
	Switch string `json:"-"`
}

// Package is one package that has test files in this module.
type Package struct {
	ImportPath string
	Dir        string
	Tests      []Test // in test files Go builds on this platform
	Excluded   []Test // only in test files this platform's build constraints exclude
	Sealed     bool   // its TestMain goes through the sealing module
	// Unparsable lists its test files that do not parse: the package
	// cannot build, and the tests in those files cannot be listed.
	Unparsable []Problem
}

// Problem is something in a test file that stops the run.
type Problem struct {
	File    string `json:"file"` // relative to the module root
	Line    int    `json:"line"`
	Problem string `json:"problem"`
}

// Error codes of discovery.
const (
	CodeGoList       = "go_list_failed"
	CodeBadDirective = "bad_directive"
	CodeWalk         = "module_walk_failed"
)

// Load discovers the tests of the module rooted at root. sealPath is the
// import path of the sealing module TestMain must go through.
func Load(ctx context.Context, g gocmd.Go, root, sealPath string, tiers []int) ([]Package, error) {
	dirs, err := testDirs(root)
	if err != nil {
		return nil, cli.NewError(CodeWalk, err.Error(), "", nil)
	}
	if len(dirs) == 0 {
		return nil, nil
	}
	listed, err := goList(ctx, g, dirs)
	if err != nil {
		return nil, cli.NewError(CodeGoList, err.Error(), "", nil)
	}
	r := reader{root: root, sealPath: sealPath, tiers: tiers}
	var pkgs []Package
	for _, l := range listed {
		pkgs = append(pkgs, r.pkg(l))
	}
	if len(r.bad) > 0 {
		return nil, cli.NewError(CodeBadDirective, "malformed //mingos: directives in "+files(r.bad)+"; the directives are //mingos:tier N with N = 1, 2 or 3 and //mingos:switch NAME with one environment variable, each at most once in the doc comment of a test, fuzz target or example", "fix the directive and run again", r.bad)
	}
	return pkgs, nil
}

func files(ps []Problem) string {
	var names []string
	for _, p := range ps {
		names = append(names, fmt.Sprintf("%s:%d (%s)", p.File, p.Line, p.Problem))
	}
	return strings.Join(names, ", ")
}

// testDirs walks the module like `go test ./...` would: it skips
// directories Go ignores (testdata, names starting with . or _), vendor
// directories and nested modules, and returns the directories (relative to
// root) holding test files. It lists packages that `go list ./...` drops
// because every file is excluded on this platform.
func testDirs(root string) ([]string, error) {
	var dirs []string
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p == root {
				return nil
			}
			name := d.Name()
			if name[0] == '.' || name[0] == '_' || name == "testdata" || name == "vendor" {
				return filepath.SkipDir
			}
			if _, err := os.Lstat(filepath.Join(p, "go.mod")); err == nil {
				return filepath.SkipDir // a nested module is not part of this one
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return nil
		}
		if isTestFile(d.Name()) {
			rel, err := filepath.Rel(root, filepath.Dir(p))
			if err != nil {
				return err
			}
			if !seen[rel] {
				seen[rel] = true
				dirs = append(dirs, rel)
			}
		}
		return nil
	})
	return dirs, err
}

func isTestFile(name string) bool {
	return strings.HasSuffix(name, "_test.go") && name[0] != '.' && name[0] != '_'
}

type listedPackage struct {
	Dir            string
	ImportPath     string
	TestGoFiles    []string
	XTestGoFiles   []string
	IgnoredGoFiles []string
}

// goList asks go about each directory by name: unlike ./..., naming a
// directory reports it even when its build constraints exclude every file.
func goList(ctx context.Context, g gocmd.Go, dirs []string) ([]listedPackage, error) {
	args := []string{"list", gocmd.NoVCSStamp, "-e", "-json"}
	for _, d := range dirs {
		args = append(args, "./"+filepath.ToSlash(d))
	}
	out, err := g.Output(ctx, args...)
	if err != nil {
		return nil, err
	}
	var pkgs []listedPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listedPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return pkgs, nil
		} else if err != nil {
			return nil, fmt.Errorf("go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}
}

type reader struct {
	root, sealPath string
	tiers          []int
	bad            []Problem
}

func (r *reader) pkg(l listedPackage) Package {
	p := Package{ImportPath: l.ImportPath, Dir: l.Dir}
	built := map[string]bool{}
	for _, name := range slices.Concat(l.TestGoFiles, l.XTestGoFiles) {
		f := r.file(filepath.Join(l.Dir, name), l.ImportPath)
		if f.unparsable != nil {
			p.Unparsable = append(p.Unparsable, *f.unparsable)
		}
		p.Tests = append(p.Tests, f.tests...)
		p.Sealed = p.Sealed || f.sealed
		for _, t := range f.tests {
			built[t.Name] = true
		}
	}
	for _, name := range l.IgnoredGoFiles {
		if !isTestFile(name) {
			continue
		}
		for _, t := range r.file(filepath.Join(l.Dir, name), l.ImportPath).tests {
			if !built[t.Name] {
				p.Excluded = append(p.Excluded, t)
			}
		}
	}
	return p
}

func (r *reader) rel(path string) string {
	if rel, err := filepath.Rel(r.root, path); err == nil {
		return filepath.ToSlash(rel)
	}
	return path
}
