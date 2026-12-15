// Package gates holds the code-rule checks that run inside go tool
// mingos-test: each reads a Go module and reports what breaks its rule.
// Their tests run each gate on a sample that must be refused and on this
// module itself, which must pass.
//
// Three gates read source text only (EnvReads, Goroutines, PathLiterals):
// they parse every non-test file whatever its build constraints, so every
// system is read. Two ask the go command for each target system (Layout,
// Exhaustive). Every gate reads its own source like any other.
package gates

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Module is the Go module a gate reads.
type Module struct {
	Root string   // module root directory
	Go   string   // go binary, for gates that ask the toolchain
	Env  []string // complete environment of the go children
}

// Finding is one place that breaks the gate's rule.
type Finding struct {
	File string // slash-separated, relative to Module.Root; a package directory for a misplaced package ("." for the module root)
	Line int    // 1-based; 0 when the finding is about a whole package or file
	What string // what was found there
}

// Report is one gate's verdict on a module.
type Report struct {
	Judged   []string  // what the gate looked at: files (relative paths), packages (import paths) or types (importpath.Name)
	Findings []Finding // reported once per place
}

// Layout: every package of a component lies under its cmd/, internal/ or
// contract/ (and of a tool under cmd/ or internal/); the module root holds
// test files only; a contract imports no
// component's internal or cmd packages; shared/ imports no component and no
// tool; nothing outside a tool imports it. Test files and every GOOS count.
func Layout(ctx context.Context, m Module) (Report, error) { return layout(ctx, m) }

// EnvReads: the environment is read only in main packages and in the test
// seal, shared/testseal (where every test process starts).
//
// The gate knows a named list of calls (environmentReaders), not every
// call that reads the environment underneath: a standard library function
// outside the list that reads it on the caller's behalf — os.MkdirTemp and
// os.CreateTemp with an empty directory (TMPDIR), exec.LookPath and
// exec.Command with a bare name (PATH), (*exec.Cmd).Environ, os/user.Current
// (HOME and USER without cgo), time.LoadLocation (ZONEINFO) — is out of its
// reach and left to code review. A finding count of 0 says none of the
// listed calls stands outside an entry, no more.
func EnvReads(m Module) (Report, error) { return judgeSources(m, envReads) }

// Goroutines: no go statement outside the shared wrapper, the function Go of
// shared/cli.
//
// Besides go statements the gate knows a named list of standard library
// calls that run the caller's function on a goroutine of their own
// (goroutineStarters), not every such call: exec.Cmd running its Cancel
// function, or copying to a Stdout or Stderr that is not a file, and the
// like are out of its reach and left to code review.
func Goroutines(m Module) (Report, error) { return judgeSources(m, goStatements) }

// PathLiterals: system path fragments appear in string literals only in
// shared/basedir.
func PathLiterals(m Module) (Report, error) { return judgeSources(m, pathLiterals) }

// Exhaustive: every switch on a type marked //mingos:enum lists every
// constant of that type.
func Exhaustive(ctx context.Context, m Module) (Report, error) { return exhaustive(ctx, m) }

// Toolchain: go.mod has no toolchain line.
func Toolchain(m Module) (Report, error) {
	data, err := os.ReadFile(filepath.Join(m.Root, "go.mod"))
	if err != nil {
		return Report{}, err
	}
	r := Report{Judged: []string{"go.mod"}}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for line := 1; sc.Scan(); line++ {
		if fields := strings.Fields(sc.Text()); len(fields) > 0 && fields[0] == "toolchain" {
			r.Findings = append(r.Findings, Finding{File: "go.mod", Line: line,
				What: "toolchain directive: with GOTOOLCHAIN=auto the go command downloads that toolchain before anything runs; raise the go line with an intended upgrade instead"})
		}
	}
	return r, sc.Err()
}

// targets are the systems the module is built for; the gates that ask the
// go command ask it once for each.
var targets = []struct{ goos, goarch string }{
	{"darwin", "arm64"}, {"linux", "amd64"}, {"windows", "amd64"},
}

// findings collects findings once per place; several things found at one
// place are reported as one finding naming them all.
type findings map[place]*Finding

type place struct {
	file string
	line int
}

func (fs findings) add(file string, line int, what string) {
	key := place{file, line}
	if f, ok := fs[key]; ok {
		if !strings.Contains(f.What, what) {
			f.What += "; " + what
		}
		return
	}
	fs[key] = &Finding{File: file, Line: line, What: what}
}

func (fs findings) sorted() []Finding {
	var out []Finding
	for _, f := range fs {
		out = append(out, *f)
	}
	slices.SortFunc(out, func(a, b Finding) int {
		return cmp.Or(strings.Compare(a.File, b.File), a.Line-b.Line)
	})
	return out
}

// sourceFile is one non-test Go file of the module, parsed.
type sourceFile struct {
	rel  string // slash-separated path relative to the module root
	dir  string // its directory, the same way ("." for the root)
	fset *token.FileSet
	ast  *ast.File
}

// judge reports what one file breaks.
type judge func(f sourceFile, out findings)

// judgeSources runs j over every non-test Go file of the module.
func judgeSources(m Module, j judge) (Report, error) {
	files, err := sourceFiles(m.Root)
	if err != nil {
		return Report{}, err
	}
	var r Report
	out := findings{}
	for _, f := range files {
		r.Judged = append(r.Judged, f.rel)
		j(f, out)
	}
	r.Findings = out.sorted()
	return r, nil
}

// sourceFiles parses every non-test .go file of the module, whatever its
// build constraints, the way the go command walks a module: directories
// called testdata or vendor, or starting with . or _, are not part of it,
// and neither is a nested module.
func sourceFiles(root string) ([]sourceFile, error) {
	var files []sourceFile
	err := walkModule(root, func(p, rel string) error {
		if strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		files = append(files, sourceFile{rel: rel, dir: path.Dir(rel), fset: fset, ast: f})
		return nil
	})
	return files, err
}

// walkModule calls visit for every .go file of the module rooted at root,
// with its path and its slash-separated path relative to root.
func walkModule(root string, visit func(p, rel string) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if p == root {
				return nil
			}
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
		if !strings.HasSuffix(name, ".go") || name[0] == '.' || name[0] == '_' {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		return visit(p, filepath.ToSlash(rel))
	})
}

// modulePath reads the module line of go.mod.
func modulePath(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`), nil
		}
	}
	return "", fmt.Errorf("%s: no module line", filepath.Join(root, "go.mod"))
}

// line is the line of pos in f.
func (f sourceFile) line(pos token.Pos) int { return f.fset.Position(pos).Line }

// isEntryFile reports whether f is the file holding func main of a main
// package.
func isEntryFile(f *ast.File) bool {
	if f.Name.Name != "main" {
		return false
	}
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "main" {
			return true
		}
	}
	return false
}

// imported maps the names under which f imports each of paths to the
// path; dots lists the paths imported with a dot, at their import line.
func imported(f sourceFile, paths map[string]bool) (names map[string]string, dots map[string]int) {
	names, dots = map[string]string{}, map[string]int{}
	for _, spec := range f.ast.Imports {
		p := strings.Trim(spec.Path.Value, `"`)
		if !paths[p] {
			continue
		}
		switch {
		case spec.Name == nil:
			names[path.Base(p)] = p
		case spec.Name.Name == ".":
			dots[p] = f.line(spec.Pos())
		case spec.Name.Name != "_":
			names[spec.Name.Name] = p
		}
	}
	return names, dots
}

// packageRef reports the import path x refers to when x is the name of an
// imported package in names (not a local variable shadowing it).
func packageRef(x ast.Expr, names map[string]string) (string, bool) {
	id, ok := x.(*ast.Ident)
	if !ok || id.Obj != nil {
		return "", false
	}
	p, ok := names[id.Name]
	return p, ok
}
