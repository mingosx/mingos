// Package testseal is the sealing module every test package goes through:
// its TestMain calls Main (or Run) before any code under test runs.
//
// The seal rebuilds the test process's environment from one whitelist and
// one table of what each system needs (EnvironFor, also used by
// mingos-test's -exec layer when it starts a test process and by its
// verdict for the pass record's key), points the home variables — HOME,
// and on Windows USERPROFILE and LOCALAPPDATA too — at a path that cannot
// be created, so a test that reaches for the real home fails loudly
// instead of writing there, and pins the time zone. Run then checks
// reality — none of the home variables can be created — before letting
// any test run.
//
// Run also refuses a whole-tree go test typed directly (go test ./...):
// the whole tree runs through go tool mingos-test, which starts every test
// process through its -exec layer; a package named directly still runs,
// for debugging. This is a cooperation signal, not a security boundary: a
// test binary built with go test -c and run by hand passes, and so does any
// system where the parent's arguments cannot be read (only macOS and Linux
// are read).
package testseal

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/shared/basedir"
)

// Runner is what Run needs from *testing.M.
type Runner interface{ Run() int }

// passThrough are the variables a test process keeps from the environment
// it was started with, on every system; everything else is dropped but
// what its system keeps (system.kept).
//   - PATH: tests start tools (go, git) by name.
//   - GOCACHE: when the starter names a build cache, tests that build with
//     go reuse it (with no home, go has no default one to fall back on).
//   - GOCOVERDIR: go test -cover hands coverage output over through it.
//   - MINGOS_FORBIDDEN_WORDS_FILE: the path of the word list the repository
//     scan reads; its test stands behind a switch on this variable, and the
//     list lives outside the public repository.
var passThrough = []string{"PATH", "GOCACHE", "GOCOVERDIR", WordsVar}

// WordsVar names the variable holding the path of the private word list
// (see passThrough).
const WordsVar = "MINGOS_FORBIDDEN_WORDS_FILE"

// Zone is the time zone every test process runs in.
const Zone = "UTC"

// system is what a test process's environment is built of on one kind of
// system, whichever system it is computed on.
type system struct {
	home     string   // the sealed home: a path below the null device, which is not a directory, so nothing can ever be created under it
	homes    []string // variables naming the real home or a cache below it, all rewritten to home
	temps    []string // variables naming the temporary directory, all pointed at the process's own
	kept     []string // variables the system itself needs, kept as the starter gives them
	foldCase bool     // names are told apart without regard to case
}

var (
	unix = system{
		home:  "/dev/null/mingos-sealed-home",
		homes: []string{basedir.VarHome},
		temps: []string{"TMPDIR"},
	}
	// On Windows the home is USERPROFILE (os.UserHomeDir) and the caches
	// live below LOCALAPPDATA (os.UserCacheDir, go's build cache); HOME is
	// sealed too, for the tools that read it (git). The temporary directory
	// is TMP, then TEMP (os.TempDir). SystemRoot is the Windows directory,
	// which system libraries need to load.
	windows = system{
		home:     `NUL\mingos-sealed-home`,
		homes:    []string{basedir.VarHome, "USERPROFILE", basedir.VarLocalAppData},
		temps:    []string{"TEMP", "TMP"},
		kept:     []string{"SystemRoot"},
		foldCase: true,
	}
)

// systemOf is the table of the system goos (a runtime.GOOS value): Windows,
// or the Unix systems (macOS and Linux) the others are taken for.
func systemOf(goos string) system {
	if goos == "windows" {
		return windows
	}
	return unix
}

// Home is the value the home variables are rewritten to on this system.
func Home() string { return systemOf(runtime.GOOS).home }

// TempVars are the variables that name a test process's temporary
// directory on the system goos: each test process gets its own.
func TempVars(goos string) []string { return slices.Clone(systemOf(goos).temps) }

// EnvironFor builds the environment of a test process on the system goos
// (a runtime.GOOS value), whichever system it is computed on: tmp is the
// temporary directory that process is given — the system's temporary-
// directory variables point at it — and get reads the starter's
// environment.
func EnvironFor(goos, tmp string, get func(string) (string, bool)) []string {
	s := systemOf(goos)
	env := []string{"TZ=" + Zone}
	for _, k := range s.homes {
		env = append(env, k+"="+s.home)
	}
	for _, k := range s.temps {
		env = append(env, k+"="+tmp)
	}
	for _, k := range slices.Concat(passThrough, s.kept) {
		if v, ok := get(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// Environ is EnvironFor on this system, for a process given this process's
// temporary directory.
func Environ(get func(string) (string, bool)) []string {
	return EnvironFor(runtime.GOOS, os.TempDir(), get)
}

// Lookup reads a variable from env, a list of name=value entries, the way
// a process on the system goos reads its own: the last entry of the name
// counts, and on Windows a name matches whatever its case.
func Lookup(goos string, env []string) func(string) (string, bool) {
	fold := systemOf(goos).foldCase
	return func(name string) (string, bool) {
		for i := len(env) - 1; i >= 0; i-- {
			k, v, ok := strings.Cut(env[i], "=")
			if ok && (k == name || fold && strings.EqualFold(k, name)) {
				return v, true
			}
		}
		return "", false
	}
}

// Seal rebuilds the process environment from the whitelist (so the home
// variables can no longer be created and variables the host injected are
// gone) and pins the time zone.
func Seal() error {
	env := Environ(os.LookupEnv)
	os.Clearenv()
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if err := os.Setenv(k, v); err != nil {
			return fmt.Errorf("testseal: set %s: %w", k, err)
		}
	}
	loc, err := time.LoadLocation(Zone)
	if err != nil {
		return fmt.Errorf("testseal: time zone %s: %w", Zone, err)
	}
	time.Local = loc
	return nil
}

// controlFailed is Run's result when the seal or its positive control fails.
const controlFailed = 1

// Run refuses a direct whole-tree run, applies seal, runs the positive
// control, and only then calls m.Run. When any of them does not pass,
// m.Run is never called and Run returns a non-zero code.
func Run(m Runner, seal func() error) int {
	if err := checkDirectRun(); err != nil {
		fmt.Fprintf(os.Stderr, "testseal: no test runs: %v\n", err)
		return controlFailed
	}
	if err := seal(); err != nil {
		fmt.Fprintf(os.Stderr, "testseal: sealing failed, no test runs: %v\n", err)
		return controlFailed
	}
	for _, k := range systemOf(runtime.GOOS).homes {
		if err := homeUncreatable(k, os.Getenv(k)); err != nil {
			fmt.Fprintf(os.Stderr, "testseal: positive control failed, no test runs: %v\n", err)
			return controlFailed
		}
	}
	return m.Run()
}

// Main is Run(m, Seal) followed by os.Exit.
func Main(m *testing.M) { os.Exit(Run(m, Seal)) }

// homeUncreatable checks, without creating anything, that the value home
// of the variable name is a path nothing can be created under: walking up
// from it, the first thing that exists is not a directory.
func homeUncreatable(name, home string) error {
	if home == "" {
		return fmt.Errorf("%s is empty", name)
	}
	p := filepath.Clean(home)
	for {
		fi, err := os.Lstat(p)
		switch {
		case err == nil && fi.IsDir():
			return fmt.Errorf("%s %q can be created: %s is a directory", name, home, p)
		case err == nil:
			return nil // an existing non-directory blocks every path below it
		case !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR):
			return fmt.Errorf("%s %q could not be checked: %w", name, home, err)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return fmt.Errorf("%s %q: no existing ancestor", name, home)
		}
		p = parent
	}
}

// entry is the command that runs the whole tree.
const entry = "go tool mingos-test"

// checkDirectRun looks at the process that started this one. When it is go
// test itself — no -exec layer in between — and it was asked for the whole
// tree, the run is refused. When it named packages, the run goes on but
// go is kept from caching its result: a cached pass would otherwise be
// replayed by a later go test ./... without this check ever running.
func checkDirectRun() error {
	argv, err := processArgs(os.Getppid())
	if err != nil {
		return fmt.Errorf("cannot tell how go started this test process (reading its parent's arguments: %w); run %s", err, entry)
	}
	patterns, isGoTest := goTestPatterns(argv)
	if !isGoTest {
		return nil
	}
	for _, p := range patterns {
		if wholeTree(p) {
			return fmt.Errorf("go test %s runs the whole tree directly, which this module refuses: run %s; go test on one named package (go test ./<dir>) still runs, for debugging", p, entry)
		}
	}
	os.Args = slices.DeleteFunc(os.Args, func(a string) bool { return strings.HasPrefix(a, "-test.testlogfile=") })
	return nil
}

// goTestPatterns reads a command line: whether it is the go command running
// its test subcommand (after an optional -C dir), and the package patterns
// it names — the arguments up to -args that are neither a flag nor the
// value of the flag before them.
func goTestPatterns(argv []string) ([]string, bool) {
	if len(argv) < 2 || strings.TrimSuffix(filepath.Base(argv[0]), ".exe") != "go" {
		return nil, false
	}
	args := argv[1:]
	switch {
	case args[0] == "-C" && len(args) > 2:
		args = args[2:]
	case strings.HasPrefix(args[0], "-C="):
		args = args[1:]
	}
	if args[0] != "test" {
		return nil, false
	}
	var patterns []string
	for i := 1; i < len(args); i++ {
		a := args[i]
		if a == "-args" || a == "--args" {
			break
		}
		if !strings.HasPrefix(a, "-") {
			patterns = append(patterns, a)
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !hasValue && goTestValueFlags[strings.TrimPrefix(name, "test.")] {
			i++ // the flag's value follows
		}
	}
	return patterns, true
}

// goTestValueFlags are the flags of go test that take a value, as Go 1.27.4
// defines them (cmd/go/internal/test/testflag.go, work/build.go,
// base/flag.go); every other flag is a switch. A flag missing here makes
// its value read as a package pattern, which refuses a run only when that
// value holds "..." or is "all".
var goTestValueFlags = map[string]bool{
	"C": true, "o": true, "exec": true, "vet": true, "bench": true, "benchtime": true,
	"blockprofile": true, "blockprofilerate": true, "count": true, "cpu": true, "cpuprofile": true,
	"fuzz": true, "fuzztime": true, "fuzzminimizetime": true, "list": true, "memprofile": true,
	"memprofilerate": true, "mutexprofile": true, "mutexprofilefraction": true, "outputdir": true,
	"parallel": true, "run": true, "skip": true, "timeout": true, "trace": true, "shuffle": true,
	"p": true, "asmflags": true, "compiler": true, "buildmode": true, "gcflags": true, "gccgoflags": true,
	"overlay": true, "installsuffix": true, "ldflags": true, "pgo": true, "pkgdir": true, "tags": true,
	"toolexec": true, "covermode": true, "coverpkg": true, "coverprofile": true, "mod": true, "modfile": true,
	"debug-actiongraph": true, "debug-runtime-trace": true, "debug-trace": true,
}

// wholeTree reports whether a package pattern names more than packages one
// by one: a ... wildcard, or all.
func wholeTree(pattern string) bool { return strings.Contains(pattern, "...") || pattern == "all" }
