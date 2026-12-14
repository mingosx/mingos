package discover

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// directivePrefix starts every mingos directive; tierDirective is the only
// one there is.
const (
	directivePrefix = "//mingos:"
	tierDirective   = "//mingos:tier "
)

type parsedFile struct {
	tests  []Test
	sealed bool // has a TestMain that calls the sealing module's Main or Run
}

// file reads one test file, recording problems on r.
func (r *reader) file(filename, importPath string) parsedFile {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filename, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		r.unparsable = append(r.unparsable, Problem{File: r.rel(filename), Problem: err.Error()})
		return parsedFile{}
	}
	var out parsedFile
	docs := map[*ast.CommentGroup]int{} // doc comment of a test → its index in out.tests
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}
		switch {
		case isTest(fn):
			if fn.Doc != nil {
				docs[fn.Doc] = len(out.tests)
			}
			out.tests = append(out.tests, Test{Package: importPath, Name: fn.Name.Name, Tier: 1})
		case fn.Name.Name == "TestMain" && takesPointerTo(fn, "M"):
			out.sealed = out.sealed || callsSeal(fn, sealName(f, r.sealPath))
		}
	}
	declared := map[int]bool{}
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if !strings.HasPrefix(c.Text, directivePrefix) {
				continue
			}
			i, onTest := docs[cg]
			tier, problem := r.tier(c.Text)
			switch {
			case problem == "" && !onTest:
				problem = "tier directive is not in a test function's doc comment"
			case problem == "" && declared[i]:
				problem = "second tier directive on the same test"
			}
			if problem != "" {
				r.bad = append(r.bad, Problem{File: r.rel(filename), Line: fset.Position(c.Pos()).Line, Problem: problem})
				continue
			}
			declared[i] = true
			out.tests[i].Tier = tier
		}
	}
	return out
}

// tier parses "//mingos:tier N".
func (r *reader) tier(text string) (int, string) {
	arg, ok := strings.CutPrefix(text, tierDirective)
	if !ok {
		return 0, "unknown directive " + strconv.Quote(text)
	}
	n, err := strconv.Atoi(strings.TrimSpace(arg))
	if err != nil || !slices.Contains(r.tiers, n) {
		return 0, "tier must be one of 1, 2, 3: " + strconv.Quote(text)
	}
	return n, ""
}

// isTest is go test's rule: TestXxx where Xxx does not start with a lower
// case letter, taking one *testing.T.
func isTest(fn *ast.FuncDecl) bool {
	name := fn.Name.Name
	if !strings.HasPrefix(name, "Test") || name == "TestMain" {
		return false
	}
	if rest := name[len("Test"):]; rest != "" {
		r, _ := utf8.DecodeRuneInString(rest)
		if unicode.IsLower(r) {
			return false
		}
	}
	return takesPointerTo(fn, "T")
}

// takesPointerTo reports whether fn has exactly one parameter of type
// *pkg.<typ> and no results.
func takesPointerTo(fn *ast.FuncDecl, typ string) bool {
	ps := fn.Type.Params.List
	if len(ps) != 1 || len(ps[0].Names) > 1 || fn.Type.Results != nil {
		return false
	}
	star, ok := ps[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == typ
}

// sealName is the name under which the file imports the sealing module,
// or "" when it does not import it by a usable name.
func sealName(f *ast.File, sealPath string) string {
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil || p != sealPath {
			continue
		}
		if imp.Name == nil {
			return path.Base(sealPath)
		}
		if n := imp.Name.Name; n != "_" && n != "." {
			return n
		}
	}
	return ""
}

// callsSeal reports whether TestMain's body calls <name>.Main or <name>.Run.
func callsSeal(fn *ast.FuncDecl, name string) bool {
	if name == "" || fn.Body == nil {
		return false
	}
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || found {
			return !found
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		found = ok && id.Name == name && (sel.Sel.Name == "Main" || sel.Sel.Name == "Run")
		return !found
	})
	return found
}
