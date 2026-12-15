package discover

import (
	"errors"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// directivePrefix starts every mingos directive in a test file; there are
// two: the tier of a test, and the switch it stands behind.
const (
	directivePrefix = "//mingos:"
	tierDirective   = "//mingos:tier"
	switchDirective = "//mingos:switch"
)

type parsedFile struct {
	tests      []Test
	sealed     bool     // has a TestMain that calls the sealing module's Main or Run
	unparsable *Problem // the file does not parse; tests and sealed say nothing
}

// file reads one test file, recording malformed directives on r.
func (r *reader) file(filename, importPath string) parsedFile {
	rel := r.rel(filename)
	src, err := os.ReadFile(filename)
	if err != nil {
		return parsedFile{unparsable: &Problem{File: rel, Problem: err.Error()}}
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		p := &Problem{File: rel, Problem: err.Error()}
		var list scanner.ErrorList
		if errors.As(err, &list) && len(list) > 0 {
			p.Line, p.Problem = list[0].Pos.Line, list[0].Msg
		}
		return parsedFile{unparsable: p}
	}
	var out parsedFile
	examples := map[string]bool{} // examples go test runs: those with an output comment
	for _, ex := range doc.Examples(f) {
		examples["Example"+ex.Name] = ex.Output != "" || ex.EmptyOutput
	}
	docs := map[*ast.CommentGroup]int{} // doc comment of a unit → its index in out.tests
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}
		switch {
		case isUnit(fn, examples):
			if fn.Doc != nil {
				docs[fn.Doc] = len(out.tests)
			}
			out.tests = append(out.tests, Test{Package: importPath, Name: fn.Name.Name, Tier: 1})
		case fn.Name.Name == "TestMain" && takesPointerTo(fn, "M"):
			out.sealed = out.sealed || callsSeal(fn, sealName(f, r.sealPath))
		}
	}
	declared := map[string]bool{} // directive kind and test index, once each
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if !strings.HasPrefix(c.Text, directivePrefix) {
				continue
			}
			i, onTest := docs[cg]
			kind, apply, problem := r.directive(c.Text)
			key := kind + "@" + strconv.Itoa(i)
			switch {
			case problem == "" && !onTest:
				problem = kind + " directive is not in the doc comment of a test, fuzz target or example"
			case problem == "" && declared[key]:
				problem = "second " + kind + " directive on the same test"
			}
			if problem != "" {
				r.bad = append(r.bad, Problem{File: rel, Line: fset.Position(c.Pos()).Line, Problem: problem})
				continue
			}
			declared[key] = true
			apply(&out.tests[i])
		}
	}
	return out
}

// directive parses one directive line: "//mingos:tier N" or
// "//mingos:switch NAME". It returns the directive's kind, what it sets on
// its test, and what is wrong with it ("" when nothing).
func (r *reader) directive(text string) (kind string, apply func(*Test), problem string) {
	name, arg, _ := strings.Cut(text, " ")
	args := strings.Fields(arg)
	switch name {
	case tierDirective:
		n, err := strconv.Atoi(strings.Join(args, " "))
		if err != nil || !slices.Contains(r.tiers, n) {
			return "tier", nil, "tier must be one of 1, 2, 3: " + strconv.Quote(text)
		}
		return "tier", func(t *Test) { t.Tier = n }, ""
	case switchDirective:
		if len(args) != 1 || !isVariableName(args[0]) {
			return "switch", nil, "a switch names exactly one environment variable, //mingos:switch NAME: " + strconv.Quote(text)
		}
		return "switch", func(t *Test) { t.Switch = args[0] }, ""
	}
	return "unknown", nil, "unknown directive " + strconv.Quote(text)
}

// isVariableName reports whether s is a portable environment variable name:
// letters, digits and underscores, not starting with a digit.
func isVariableName(s string) bool {
	for i, c := range s {
		letter := c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return s != ""
}

// isUnit reports whether go test runs fn as a top-level unit: a test
// taking *testing.T, a fuzz target taking *testing.F (its seed corpus runs
// under go test), or an example with an output comment (examples maps the
// examples of the file to whether they have one).
func isUnit(fn *ast.FuncDecl, examples map[string]bool) bool {
	name := fn.Name.Name
	switch {
	case name == "TestMain":
		return false
	case named(name, "Test"):
		return takesPointerTo(fn, "T")
	case named(name, "Fuzz"):
		return takesPointerTo(fn, "F")
	case named(name, "Example"):
		return examples[name]
	}
	return false
}

// named is go test's naming rule: prefix followed by nothing or by a
// character that is not a lower case letter.
func named(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok || rest == "" {
		return ok
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return !unicode.IsLower(r)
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
