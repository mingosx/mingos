package gates

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

// The excused places, as directories relative to the module root.
const (
	sealDir    = "shared/testseal" // where every test process starts and rebuilds its environment
	wrapperDir = "shared/cli"      // holds Go, the one goroutine wrapper
	wrapperFn  = "Go"
	basedirDir = "shared/basedir" // the one package that spells system paths out
)

// environmentReaders is the named list of calls EnvReads knows: each reads
// the process environment, directly or through a variable (TempDir reads
// TMPDIR, the user directories HOME and the XDG variables, Getwd PWD on
// Unix, filepath.Abs goes through Getwd). It is not every such call — see
// EnvReads for those out of reach.
var environmentReaders = packageFuncs{
	"os": {"Getenv": true, "LookupEnv": true, "Environ": true, "ExpandEnv": true,
		"TempDir": true, "UserHomeDir": true, "UserCacheDir": true, "UserConfigDir": true, "Getwd": true},
	"syscall":       {"Getenv": true, "Environ": true},
	"path/filepath": {"Abs": true},
}

// goroutineStarters is the named list of standard library calls Goroutines
// knows that run the caller's function on a goroutine of their own: a panic
// there bypasses the wrapper just as one after a go statement does. It is
// not every such call — see Goroutines for those out of reach.
var goroutineStarters = packageFuncs{
	"time":    {"AfterFunc": true},
	"context": {"AfterFunc": true},
	"runtime": {"SetFinalizer": true, "AddCleanup": true},
}

// packageFuncs names functions by import path and function name.
type packageFuncs map[string]map[string]bool

// uses reports every reference in f to one of the functions — called or
// taken as a value, under whatever name f imports its package — with its
// line, and every dot import of one of their packages (which would hide
// them).
func (pf packageFuncs) uses(f sourceFile, found func(line int, what string)) {
	paths := map[string]bool{}
	for p := range pf {
		paths[p] = true
	}
	names, dots := imported(f, paths)
	for p, line := range dots {
		found(line, "dot import of "+p+": the uses of its functions could not be told apart")
	}
	ast.Inspect(f.ast, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if p, ok := packageRef(sel.X, names); ok && pf[p][sel.Sel.Name] {
			found(f.line(sel.Pos()), p+"."+sel.Sel.Name)
		}
		return true
	})
}

// envReads: 开发标准 1.5 — the environment is read once, in the entry,
// and handed down; only the file holding func main may read it, and the
// test seal, which rebuilds the environment of every test process.
func envReads(f sourceFile, out findings) {
	if f.dir == sealDir || isEntryFile(f.ast) {
		return
	}
	environmentReaders.uses(f, func(line int, what string) {
		out.add(f.rel, line, what+" reads the environment outside the file holding func main")
	})
}

// goStatements: a goroutine starts only through the wrapper Go of
// shared/cli, which routes a crash in it to the program's crash code —
// neither a go statement nor a standard library call that starts one may
// stand anywhere else.
func goStatements(f sourceFile, out findings) {
	elsewhere := " outside " + wrapperDir + "." + wrapperFn + ": start the goroutine through it"
	goroutineStarters.uses(f, func(line int, what string) {
		out.add(f.rel, line, what+" runs a function on a goroutine of its own"+elsewhere)
	})
	for _, d := range f.ast.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && f.dir == wrapperDir && fn.Recv == nil && fn.Name.Name == wrapperFn {
			continue
		}
		ast.Inspect(d, func(n ast.Node) bool {
			if g, ok := n.(*ast.GoStmt); ok {
				out.add(f.rel, f.line(g.Pos()), "go statement"+elsewhere)
			}
			return true
		})
	}
}

// pathLiterals: the fragments of system paths live in shared/basedir;
// every other package builds its paths on what basedir returns.
func pathLiterals(f sourceFile, out findings) {
	if f.dir == basedirDir {
		return
	}
	ast.Inspect(f.ast, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		if frag := pathFragment(s); frag != "" {
			out.add(f.rel, f.line(lit.Pos()), strconv.Quote(s)+" holds the system path fragment "+frag+"; take the base directory from "+basedirDir)
		}
		return true
	})
}

// The fragments, assembled at run time: this file is judged like every
// other and holds none of them as a literal. Each is matched ignoring
// case; the hidden directory only as a whole path element, so that it is
// found when a path is split over several literals.
var (
	hiddenDir = "." + "local"
	inside    = []string{"app" + "data", "xdg" + "_"} // the Windows profile directory (and LOCALAPPDATA); the XDG variables
)

// pathFragment returns the fragment s holds, or "".
func pathFragment(s string) string {
	lower := strings.ToLower(s)
	for _, frag := range inside {
		if strings.Contains(lower, frag) {
			return frag
		}
	}
	for i := 0; ; {
		j := strings.Index(lower[i:], hiddenDir)
		if j < 0 {
			return ""
		}
		start, end := i+j, i+j+len(hiddenDir)
		if (start == 0 || isSeparator(lower[start-1])) && (end == len(lower) || isSeparator(lower[end])) {
			return hiddenDir
		}
		i = end
	}
}

func isSeparator(c byte) bool { return c == '/' || c == '\\' }
