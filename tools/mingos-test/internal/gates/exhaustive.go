package gates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mingosx/mingos/tools/mingos-test/internal/gocmd"
)

// enumDirective marks a type as a closed set in its doc comment.
const enumDirective = "//mingos:enum"

// exportedPackage is what go list -export says about one package.
type exportedPackage struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	Export     string
	DepOnly    bool
	Error      *struct{ Err string }
}

// typedPackage is one module package type-checked from source.
type typedPackage struct {
	path  string
	dir   string // relative to the module root
	fset  *token.FileSet
	files []*ast.File
	info  *types.Info
	pkg   *types.Package
}

// enumType names a marked type.
type enumType struct{ pkg, name string }

func (e enumType) String() string { return e.pkg + "." + e.name }

// exhaustive type-checks the module's non-test files once per target
// system, takes every constant of each marked type that system builds
// (wherever and however it is declared), and judges every switch whose tag
// has a marked type: its cases must hold every value. default is no
// coverage.
func exhaustive(ctx context.Context, m Module) (Report, error) {
	mod, err := modulePath(m.Root)
	if err != nil {
		return Report{}, err
	}
	out := findings{}
	judged := map[string]bool{}
	for _, target := range targets {
		pkgs, err := typeCheck(ctx, m, mod, target.goos, target.goarch)
		if err != nil {
			return Report{}, fmt.Errorf("%s/%s: %w", target.goos, target.goarch, err)
		}
		values := enumValues(pkgs)
		for e := range values {
			judged[e.String()] = true
		}
		for _, p := range pkgs {
			judgeSwitches(p, values, out)
		}
	}
	r := Report{Findings: out.sorted()}
	for t := range judged {
		r.Judged = append(r.Judged, t)
	}
	slices.Sort(r.Judged)
	return r, nil
}

// typeCheck builds the module's packages for one system (cgo off: no C
// toolchain is needed) and type-checks each from source, its imports read
// from the export data go list wrote.
func typeCheck(ctx context.Context, m Module, mod, goos, goarch string) ([]typedPackage, error) {
	listed, err := listExports(ctx, m, goos, goarch)
	if err != nil {
		return nil, err
	}
	exports := map[string]string{}
	for _, p := range listed {
		exports[p.ImportPath] = p.Export
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		if exports[path] == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(exports[path])
	})
	var pkgs []typedPackage
	for _, l := range listed {
		if l.DepOnly || len(l.GoFiles) == 0 {
			continue
		}
		if l.Error != nil {
			return nil, fmt.Errorf("%s: %s", l.ImportPath, l.Error.Err)
		}
		dir, ok := moduleRel(mod, l.ImportPath)
		if !ok {
			return nil, fmt.Errorf("go list matched %s, which is not in module %s", l.ImportPath, mod)
		}
		p, err := checkPackage(fset, imp, goarch, l)
		if err != nil {
			return nil, err
		}
		p.dir = dir
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

func listExports(ctx context.Context, m Module, goos, goarch string) ([]exportedPackage, error) {
	out, err := goFor(m, goos, goarch, "0").Output(ctx, "list", gocmd.NoVCSStamp, "-e", "-deps", "-export",
		"-json=ImportPath,Dir,GoFiles,Export,DepOnly,Error", "./...")
	if err != nil {
		return nil, err
	}
	var pkgs []exportedPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p exportedPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return pkgs, nil
		} else if err != nil {
			return nil, fmt.Errorf("go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}
}

func checkPackage(fset *token.FileSet, imp types.Importer, goarch string, l exportedPackage) (typedPackage, error) {
	p := typedPackage{path: l.ImportPath, fset: fset, info: &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
		Defs:  map[*ast.Ident]types.Object{},
	}}
	for _, name := range l.GoFiles {
		f, err := parser.ParseFile(fset, filepath.Join(l.Dir, name), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return p, err
		}
		p.files = append(p.files, f)
	}
	conf := types.Config{Importer: imp, Sizes: types.SizesFor("gc", goarch)}
	pkg, err := conf.Check(l.ImportPath, fset, p.files, p.info)
	if err != nil {
		return p, fmt.Errorf("type-checking %s: %w", l.ImportPath, err)
	}
	p.pkg = pkg
	return p, nil
}

// enumValues finds the marked types and, for each, the exact value and
// name of every constant of that type the package declares on this
// system — through an alias too; untyped constants are not of the type.
func enumValues(pkgs []typedPackage) map[enumType]map[string][]string {
	values := map[enumType]map[string][]string{}
	for _, p := range pkgs {
		for _, f := range p.files {
			for _, spec := range markedSpecs(f) {
				values[enumType{p.path, spec.Name.Name}] = map[string][]string{}
			}
		}
	}
	for _, p := range pkgs {
		scope := p.pkg.Scope()
		for _, name := range scope.Names() {
			c, ok := scope.Lookup(name).(*types.Const)
			if !ok {
				continue
			}
			if e, ok := enumOf(c.Type()); ok {
				if vals, marked := values[e]; marked {
					key := c.Val().ExactString()
					vals[key] = append(vals[key], name)
				}
			}
		}
	}
	return values
}

// markedSpecs are the type declarations of f whose doc comment holds the
// enum directive on a line of its own.
func markedSpecs(f *ast.File) []*ast.TypeSpec {
	var specs []*ast.TypeSpec
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.TYPE {
			continue
		}
		for _, s := range g.Specs {
			ts := s.(*ast.TypeSpec)
			doc := ts.Doc
			if doc == nil && len(g.Specs) == 1 {
				doc = g.Doc
			}
			if hasDirective(doc) {
				specs = append(specs, ts)
			}
		}
	}
	return specs
}

func hasDirective(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	return slices.ContainsFunc(doc.List, func(c *ast.Comment) bool { return strings.TrimSpace(c.Text) == enumDirective })
}

// enumOf names the defined type t is, through aliases.
func enumOf(t types.Type) (enumType, bool) {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return enumType{}, false
	}
	return enumType{n.Obj().Pkg().Path(), n.Obj().Name()}, true
}

// judgeSwitches reports each switch of p on a marked type whose cases miss
// a value.
func judgeSwitches(p typedPackage, values map[enumType]map[string][]string, out findings) {
	for _, f := range p.files {
		ast.Inspect(f, func(n ast.Node) bool {
			sw, ok := n.(*ast.SwitchStmt)
			if !ok || sw.Tag == nil {
				return true
			}
			e, ok := enumOf(p.info.Types[sw.Tag].Type)
			if !ok {
				return true
			}
			vals, marked := values[e]
			if !marked {
				return true
			}
			covered := map[string]bool{}
			for _, s := range sw.Body.List {
				for _, expr := range s.(*ast.CaseClause).List {
					if v := p.info.Types[expr].Value; v != nil {
						covered[v.ExactString()] = true
					}
				}
			}
			var missing []string
			for v, names := range vals {
				if !covered[v] {
					missing = append(missing, names...)
				}
			}
			if len(missing) > 0 {
				slices.Sort(missing)
				pos := p.fset.Position(sw.Pos())
				out.add(path.Join(p.dir, filepath.Base(pos.Filename)), pos.Line, "switch on "+e.String()+" misses "+strings.Join(missing, ", ")+" (default is no coverage)")
			}
			return true
		})
	}
}
