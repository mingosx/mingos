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

// Intent:「封死先做阳性对照」——「把封死故意弄失效时，阳性对照拦下、一条不跑」; test standard
// 3.3「认的是真拦得住，不是一个标记」.
// Oracle: HOME starts at a directory anyone can write into, and the seal
// handed to Run is broken in three ways — it does nothing; it rewrites HOME
// to a path that does not exist yet but can be created (test standard 3.3:
// 「指向现在不存在的路径不够」); or it rewrites HOME (and leaves a marker
// variable behind) but to another writable directory. A control that checks reality must refuse to call m.Run in
// all three cases, and Run must report failure (non-zero).
func TestRunWithBrokenSealNeverCallsRunAndFails(t *testing.T) {
	broken := map[string]func(t *testing.T) func() error{
		"does nothing": func(t *testing.T) func() error { return func() error { return nil } },
		"rewrites HOME to a path that does not exist yet but can be created": func(t *testing.T) func() error {
			notYet := filepath.Join(t.TempDir(), "not-yet", "there")
			return func() error { os.Setenv("HOME", notYet); return nil }
		},
		"rewrites HOME to another writable dir": func(t *testing.T) func() error {
			elsewhere := t.TempDir()
			return func() error {
				os.Setenv("HOME", elsewhere)
				os.Setenv("MINGOS_TEST_SEALED", "1")
				return nil
			}
		},
	}
	for name, mk := range broken {
		t.Run(name, func(t *testing.T) {
			writable := t.TempDir()
			t.Setenv("HOME", writable)
			t.Setenv("MINGOS_TEST_SEALED", "")
			if err := os.MkdirAll(filepath.Join(writable, "probe"), 0o755); err != nil {
				t.Fatalf("precondition: HOME %q should be writable here: %v", writable, err)
			}

			r := &countingRunner{}
			code := testseal.Run(r, mk(t))

			if r.runs != 0 {
				t.Errorf("broken seal (%s): m.Run was called %d time(s); the positive control must stop every test from running", name, r.runs)
			}
			if code == 0 {
				t.Errorf("broken seal (%s): Run returned 0; a run blocked by the positive control must not report success", name)
			}
		})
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

// [裁] 2026-12-15 06:16「入口经环境变量 MINGOS_FORBIDDEN_WORDS_FILE 拿路径，这个变量进环境白
// 名单」. Oracle: the whitelist the seal and the -exec layer build test
// environments from keeps it when the starter has it, and still drops a
// variable that is not on the list.
func TestEnvironKeepsTheWordListPath(t *testing.T) {
	given := map[string]string{"MINGOS_FORBIDDEN_WORDS_FILE": "/x/words.txt", "NOT_ON_THE_LIST": "y"}
	env := testseal.Environ(func(k string) (string, bool) { v, ok := given[k]; return v, ok })
	has := func(kv string) bool {
		for _, e := range env {
			if e == kv {
				return true
			}
		}
		return false
	}
	if !has("MINGOS_FORBIDDEN_WORDS_FILE=/x/words.txt") {
		t.Errorf("Environ = %q; want MINGOS_FORBIDDEN_WORDS_FILE passed through", env)
	}
	if has("NOT_ON_THE_LIST=y") {
		t.Errorf("Environ = %q; a variable not on the whitelist must be dropped", env)
	}
}
