// Package testseal is the sealing module every test package goes through:
// its TestMain calls Main (or Run) before any code under test runs.
//
// The seal rebuilds the test process's environment from one whitelist and
// one table of what each system needs (EnvironFor), points the home
// variables — HOME, and on Windows USERPROFILE and LOCALAPPDATA too — at a
// path that cannot be created, so a test that reaches for the real home
// fails loudly instead of writing there, and pins the time zone. Run then
// checks reality — none of the home variables can be created — before
// letting any test run, and keeps go from caching what they answer.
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
//   - GOCACHE: tests that build with go reuse the starter's build cache
//     (with no home, go has no default one to fall back on; see Seal).
//   - GOCOVERDIR: go test -cover hands coverage output over through it.
//   - MINGOS_FORBIDDEN_WORDS_FILE: the path of the word list the repository
//     scan reads (skipped without it); the list lives outside the public
//     repository.
var passThrough = []string{"PATH", "GOCACHE", "GOCOVERDIR", WordsVar}

// WordsVar names the variable holding the path of the private word list
// (see passThrough).
const WordsVar = "MINGOS_FORBIDDEN_WORDS_FILE"

// Zone is the time zone every test process runs in.
const Zone = "UTC"

// system is what a test process's environment is built of on one kind of
// system, whichever system it is computed on.
type system struct {
	home  string   // the sealed home: a path below the null device, which is not a directory, so nothing can ever be created under it
	homes []string // variables naming the real home or a cache below it, all rewritten to home
	temps []string // variables naming the temporary directory, all pointed at the process's own
	kept  []string // variables the system itself needs, kept as the starter gives them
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
	// which system libraries need to load; SystemDrive is its drive, without
	// which Windows PowerShell makes a directory named %SystemDrive% where it
	// is started.
	windows = system{
		home:  `NUL\mingos-sealed-home`,
		homes: []string{basedir.VarHome, "USERPROFILE", basedir.VarLocalAppData},
		temps: []string{"TEMP", "TMP"},
		kept:  []string{"SystemRoot", "SystemDrive"},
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

// Seal rebuilds the process environment from the whitelist (so the home
// variables can no longer be created and variables the host injected are
// gone) and pins the time zone. A starter that names no build cache uses
// go's default one, which lies in the home: it is named before the home goes.
func Seal() error {
	if os.Getenv("GOCACHE") == "" {
		if dir, err := os.UserCacheDir(); err == nil { // no home: no default one either
			if err := os.Setenv("GOCACHE", filepath.Join(dir, "go-build")); err != nil {
				return fmt.Errorf("testseal: set GOCACHE: %w", err)
			}
		}
	}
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

// Run applies seal, runs the positive control, and only then calls m.Run.
// When either does not pass, m.Run is never called and Run returns a
// non-zero code. Go keeps no result of a run without its test log, so it is
// not asked for: go sees the files a test opens, not what git or go reads
// for it, and would print a stale pass again.
func Run(m Runner, seal func() error) int {
	os.Args = slices.DeleteFunc(os.Args, func(a string) bool { return strings.HasPrefix(a, "-test.testlogfile=") })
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
