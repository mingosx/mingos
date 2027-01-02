// Package testseal keeps the tests out of the real home: the TestMain of
// every test package calls Main (or Run) before any code under test runs.
//
// The test process gets an environment built from one whitelist, in which the
// variables that name the home, or a place in it, name a path nothing can be
// created under. A test that reaches for the real home fails instead of
// writing there.
package testseal

import (
	"fmt"
	"go/build"
	"os"
	"path/filepath"
	"testing"
)

// WordsVar names the variable holding the path of the private word list the
// scan of the repository reads; the list lies outside this public repository.
const WordsVar = "MINGOS_FORBIDDEN_WORDS_FILE"

// kept are the variables a test process keeps on every system; systemKept are
// the ones its own system needs. PATH: tests start go and git by name. GOCACHE:
// without a home go has no build cache of its own. GOMODCACHE: nor the modules
// the programs a test builds are made of. GOCOVERDIR: go test -cover.
var kept = append([]string{"PATH", "GOCACHE", "GOMODCACHE", "GOCOVERDIR", WordsVar}, systemKept...)

// Seal rebuilds the environment of this process.
func Seal() error {
	if os.Getenv("GOCACHE") == "" { // go's default one lies in the home: named before the home goes
		if dir, err := os.UserCacheDir(); err == nil {
			if err := os.Setenv("GOCACHE", filepath.Join(dir, "go-build")); err != nil {
				return err
			}
		}
	}
	if os.Getenv("GOMODCACHE") == "" { // below GOPATH, which lies in the home too
		if paths := filepath.SplitList(build.Default.GOPATH); len(paths) > 0 {
			if err := os.Setenv("GOMODCACHE", filepath.Join(paths[0], "pkg", "mod")); err != nil {
				return err
			}
		}
	}
	// That cache is the real one: a test reads it and must never fill it.
	env := map[string]string{"GOPROXY": "off"}
	for _, name := range kept {
		if v, ok := os.LookupEnv(name); ok {
			env[name] = v
		}
	}
	for _, name := range homes {
		env[name] = sealedHome
	}
	os.Clearenv()
	for name, v := range env {
		if err := os.Setenv(name, v); err != nil {
			return err
		}
	}
	return nil
}

// Run seals this process and runs the tests; unsealed, none runs.
func Run(m interface{ Run() int }) int {
	if err := Seal(); err != nil {
		fmt.Fprintf(os.Stderr, "testseal: no test runs: %v\n", err)
		return 1
	}
	return m.Run()
}

// Main is all a TestMain does that has nothing to tidy up.
func Main(m *testing.M) { os.Exit(Run(m)) }
