//go:build unix

package testseal_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

type countingRunner struct{ runs int }

func (r *countingRunner) Run() int { r.runs++; return 0 }

// Intent:「封死先做阳性对照」——「把封死故意弄失效时，阳性对照拦下、一条不跑」.
// Oracle: the seal handed to Run is deliberately broken (it does nothing),
// and HOME points at a directory anyone can write into. A positive control
// that checks reality, not a marker, must notice that HOME is still reachable
// and refuse to call m.Run; Run must then report failure (non-zero).
func TestRunWithBrokenSealNeverCallsRunAndFails(t *testing.T) {
	writable := t.TempDir()
	t.Setenv("HOME", writable)
	if err := os.MkdirAll(filepath.Join(writable, "probe"), 0o755); err != nil {
		t.Fatalf("precondition: HOME %q should be writable here: %v", writable, err)
	}

	r := &countingRunner{}
	code := testseal.Run(r, func() error { return nil })

	if r.runs != 0 {
		t.Errorf("broken seal: m.Run was called %d time(s); the positive control must stop every test from running", r.runs)
	}
	if code == 0 {
		t.Errorf("broken seal: Run returned 0; a run blocked by the positive control must not report success")
	}
}

// Intent:「封死两层」「封死先做阳性对照」; test standard 3.3: the rewritten value
// must be physically impossible to create, not merely a path that does not
// exist yet. Oracle: same starting point as the broken-seal test (writable
// HOME), but with the real Seal: afterwards HOME is non-empty, is no longer
// the writable directory, and creating a directory under it fails; and Run
// with the real Seal calls m.Run exactly once and returns its code.
func TestRealSealMakesHomeUncreatableAndLetsTestsRun(t *testing.T) {
	writable := t.TempDir()
	t.Setenv("HOME", writable)

	r := &countingRunner{}
	code := testseal.Run(r, testseal.Seal)

	home := os.Getenv("HOME")
	if home == "" || home == writable {
		t.Fatalf("after Seal HOME = %q; want a non-empty rewritten value, not the writable %q", home, writable)
	}
	probe := filepath.Join(home, "mingos-seal-probe", "deeper")
	if err := os.MkdirAll(probe, 0o755); err == nil {
		_ = os.RemoveAll(filepath.Join(home, "mingos-seal-probe"))
		t.Errorf("after Seal, MkdirAll(%q) succeeded; the sealed HOME must be impossible to create", probe)
	}
	if r.runs != 1 || code != 0 {
		t.Errorf("real seal: m.Run called %d time(s), Run returned %d; want exactly 1 call and its code 0", r.runs, code)
	}
}
