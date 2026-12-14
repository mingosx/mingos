// Package testseal is the sealing module every test package goes through:
// its TestMain calls Main (or Run) before any code under test runs.
//
// The seal rebuilds the test process's environment from one whitelist
// (Environ, also used by mingos-test's -exec layer when it starts a test
// process), points HOME at a path that cannot be created, so a test that
// reaches for the real home fails loudly instead of writing there, and pins
// the time zone. Run then checks reality — HOME really cannot be created —
// before letting any test run.
package testseal

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Runner is what Run needs from *testing.M.
type Runner interface{ Run() int }

// passThrough are the variables a test process keeps from the environment
// it was started with; everything else is dropped.
//   - PATH: tests start tools (go, git) by name.
//   - GOCACHE: when the starter names a build cache, tests that build with
//     go reuse it (with no home, go has no default one to fall back on).
//   - TMPDIR: the temporary area the starter gave this process.
//   - GOCOVERDIR: go test -cover hands coverage output over through it.
var passThrough = []string{"PATH", "GOCACHE", "TMPDIR", "GOCOVERDIR"}

// Zone is the time zone every test process runs in.
const Zone = "UTC"

// Home is the value HOME is rewritten to: a path below the null device,
// which is not a directory, so nothing can ever be created under it.
func Home() string { return filepath.Join(os.DevNull, "mingos-sealed-home") }

// Environ builds a test process's environment: the whitelisted variables
// found through get, plus the pinned HOME and TZ.
func Environ(get func(string) (string, bool)) []string {
	env := []string{"HOME=" + Home(), "TZ=" + Zone}
	for _, k := range passThrough {
		if v, ok := get(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// Seal rebuilds the process environment from the whitelist (so HOME can no
// longer be created and variables the host injected are gone) and pins the
// time zone.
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

// Run applies seal, runs the positive control, and only then calls m.Run.
// When the control does not pass, m.Run is never called and Run returns a
// non-zero code.
func Run(m Runner, seal func() error) int {
	if err := seal(); err != nil {
		fmt.Fprintf(os.Stderr, "testseal: sealing failed, no test runs: %v\n", err)
		return controlFailed
	}
	if err := homeUncreatable(os.Getenv("HOME")); err != nil {
		fmt.Fprintf(os.Stderr, "testseal: positive control failed, no test runs: %v\n", err)
		return controlFailed
	}
	return m.Run()
}

// Main is Run(m, Seal) followed by os.Exit.
func Main(m *testing.M) { os.Exit(Run(m, Seal)) }

// homeUncreatable checks, without creating anything, that home is a path
// nothing can be created under: walking up from it, the first thing that
// exists is not a directory.
func homeUncreatable(home string) error {
	if home == "" {
		return errors.New("HOME is empty")
	}
	p := filepath.Clean(home)
	for {
		fi, err := os.Lstat(p)
		switch {
		case err == nil && fi.IsDir():
			return fmt.Errorf("HOME %q can be created: %s is a directory", home, p)
		case err == nil:
			return nil // an existing non-directory blocks every path below it
		case !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR):
			return fmt.Errorf("HOME %q could not be checked: %w", home, err)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return fmt.Errorf("HOME %q: no existing ancestor", home)
		}
		p = parent
	}
}
