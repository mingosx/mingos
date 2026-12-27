package testseal_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

type countingRunner struct{ runs int }

func (r *countingRunner) Run() int { r.runs++; return 7 }

// A test that writes into the home must fail, not write into the real one; and
// what the host puts into the environment (a token, another way into the home)
// must not reach a test. Oracle: a home anyone can write into, and after the
// seal a directory really asked for in it.
func TestTheSealedHomeCannotBeWrittenInto(t *testing.T) {
	homes := []string{"HOME"}
	if runtime.GOOS == "windows" {
		homes = append(homes, "USERPROFILE", "LOCALAPPDATA")
	}
	writable := t.TempDir()
	for _, name := range homes {
		t.Setenv(name, writable)
	}
	t.Setenv("XDG_DATA_HOME", writable)
	t.Setenv("GITHUB_TOKEN", "fake-token")
	path := os.Getenv("PATH")

	r := &countingRunner{}
	if code := testseal.Run(r); r.runs != 1 || code != 7 {
		t.Errorf("the tests ran %d times and Run returned %d; want once and their code 7", r.runs, code)
	}
	for _, name := range homes {
		if dir := filepath.Join(os.Getenv(name), "probe", "deeper"); os.MkdirAll(dir, 0o755) == nil {
			t.Errorf("%s: %s could be created", name, dir)
		}
	}
	for _, name := range []string{"XDG_DATA_HOME", "GITHUB_TOKEN"} {
		if v, ok := os.LookupEnv(name); ok {
			t.Errorf("%s = %q reached the tests", name, v)
		}
	}
	if got := os.Getenv("PATH"); got != path {
		t.Errorf("PATH = %q; want it kept, %q", got, path)
	}
}
