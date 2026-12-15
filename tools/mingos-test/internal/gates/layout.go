package gates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mingosx/mingos/tools/mingos-test/internal/gocmd"
)

// Top-level directories with a role of their own; every other top-level
// directory is a component.
const (
	sharedTop = "shared"
	toolsTop  = "tools"
)

// Where a component's packages may lie, and a tool's.
var (
	componentPlaces = []string{"cmd", "internal", "contract"}
	toolPlaces      = []string{"cmd", "internal"}
)

// location is where a package directory sits in the module layout.
type location struct {
	kind  string // "root", "shared", "tool" or "component"
	owner string // the tool or component it belongs to
	place string // first directory below the owner: cmd, internal, contract, or anything else
}

func locate(dir string) location {
	if dir == "." {
		return location{kind: "root"}
	}
	parts := strings.Split(dir, "/")
	switch parts[0] {
	case sharedTop:
		return location{kind: "shared"}
	case toolsTop:
		l := location{kind: "tool"}
		if len(parts) > 1 {
			l.owner = parts[1]
		}
		if len(parts) > 2 {
			l.place = parts[2]
		}
		return l
	}
	l := location{kind: "component", owner: parts[0]}
	if len(parts) > 1 {
		l.place = parts[1]
	}
	return l
}

// misplaced says why a package directory is not where the layout allows
// one; "" when it is. nonTest says the package has non-test files: the
// module root may hold test files only.
func misplaced(dir string, nonTest bool) string {
	switch l := locate(dir); l.kind {
	case "root":
		if nonTest {
			return "the module root holds test files only, no package of its own"
		}
	case "tool":
		if !slices.Contains(toolPlaces, l.place) {
			return "a tool's packages lie under its " + strings.Join(toolPlaces, "/ or ") + "/"
		}
	case "component":
		if !slices.Contains(componentPlaces, l.place) {
			return "a component's packages lie under its " + strings.Join(componentPlaces, "/, ") + "/"
		}
	}
	return ""
}

// forbidden says why a package in directory from may not import the
// package in directory to (both module-relative); "" when it may.
func forbidden(from, to string) string {
	f, t := locate(from), locate(to)
	switch {
	case t.kind == "tool" && (f.kind != "tool" || f.owner != t.owner):
		return "nothing outside a tool imports it"
	case t.kind == "component" && f.kind == "shared":
		return "shared/ imports no component, not even its contract"
	case t.kind == "component" && f.kind == "component" && f.place == "contract" && t.place != "contract":
		return "a contract imports no component's " + t.place + "/ packages"
	case t.kind == "component" && f.kind != "root" && f.owner != t.owner && t.place != "contract":
		return "another component's packages are reached only through its contract/"
	}
	return ""
}

// listedPackage is what go list says about one package on one system.
type listedPackage struct {
	ImportPath     string
	Dir            string
	GoFiles        []string
	CgoFiles       []string
	TestGoFiles    []string
	XTestGoFiles   []string
	IgnoredGoFiles []string
}

func layout(ctx context.Context, m Module) (Report, error) {
	mod, err := modulePath(m.Root)
	if err != nil {
		return Report{}, err
	}
	dirs, err := goDirs(m.Root)
	if err != nil {
		return Report{}, err
	}
	out := findings{}
	judged := map[string]bool{}
	for _, target := range targets {
		pkgs, err := listDirs(ctx, m, dirs, target.goos, target.goarch)
		if err != nil {
			return Report{}, err
		}
		for _, p := range pkgs {
			judged[p.ImportPath] = true
			if err := judgeLayout(mod, p, out); err != nil {
				return Report{}, err
			}
		}
	}
	r := Report{Findings: out.sorted()}
	for p := range judged {
		r.Judged = append(r.Judged, p)
	}
	slices.Sort(r.Judged)
	return r, nil
}

// judgeLayout checks where one package lies and what each of its files
// built on this system imports.
func judgeLayout(mod string, p listedPackage, out findings) error {
	dir, ok := moduleRel(mod, p.ImportPath)
	if !ok {
		return fmt.Errorf("go list reported %s, which is not in module %s", p.ImportPath, mod)
	}
	nonTest := len(p.GoFiles)+len(p.CgoFiles) > 0 || slices.ContainsFunc(p.IgnoredGoFiles, func(n string) bool { return !strings.HasSuffix(n, "_test.go") })
	if why := misplaced(dir, nonTest); why != "" {
		out.add(dir, 0, why)
	}
	for _, name := range slices.Concat(p.GoFiles, p.CgoFiles, p.TestGoFiles, p.XTestGoFiles) {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range f.Imports {
			target, _ := strconv.Unquote(spec.Path.Value)
			to, inModule := moduleRel(mod, target)
			if !inModule {
				continue
			}
			if why := forbidden(dir, to); why != "" {
				out.add(path.Join(dir, name), fset.Position(spec.Pos()).Line, "imports "+target+": "+why)
			}
		}
	}
	return nil
}

// moduleRel is the directory of import path p relative to the module
// root, and whether p is in module mod at all.
func moduleRel(mod, p string) (string, bool) {
	if p == mod {
		return ".", true
	}
	rel, ok := strings.CutPrefix(p, mod+"/")
	return rel, ok
}

// goDirs lists the module's directories holding .go files, relative.
func goDirs(root string) ([]string, error) {
	var dirs []string
	err := walkModule(root, func(_, rel string) error {
		if d := path.Dir(rel); !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
		return nil
	})
	return dirs, err
}

// listDirs asks go about each directory by name for one system: unlike
// ./..., naming a directory reports it even when that system's build
// constraints exclude every file. cgo is on, so files using it count too.
func listDirs(ctx context.Context, m Module, dirs []string, goos, goarch string) ([]listedPackage, error) {
	args := []string{"list", gocmd.NoVCSStamp, "-e", "-json=ImportPath,Dir,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles,IgnoredGoFiles"}
	for _, d := range dirs {
		args = append(args, "./"+d)
	}
	out, err := goFor(m, goos, goarch, "1").Output(ctx, args...)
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

// goFor is the go command for one target system.
func goFor(m Module, goos, goarch, cgo string) gocmd.Go {
	env := append(slices.Clip(m.Env), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED="+cgo)
	return gocmd.Go{Path: m.Go, Env: env, Dir: m.Root}
}
