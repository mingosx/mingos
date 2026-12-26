//go:build unix

package testseal_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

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
// with the real Seal calls m.Run exactly once and returns its code. The
// rest of the seal is judged on the same call (intent 2026-12-26「拆两台自造工具」
// 怎么做「`shared/testseal` 留着封家目录，是拆完以后唯一的一道」): a variable that
// names a place in the real home without HOME, and a host's token, are
// gone; PATH is still there; the time zone is testseal.Zone, whatever the
// host's.
func TestRealSealMakesHomeUncreatableAndLetsTestsRun(t *testing.T) {
	writable := t.TempDir()
	t.Setenv("HOME", writable)
	t.Setenv("XDG_DATA_HOME", filepath.Join(writable, "data"))
	t.Setenv("GITHUB_TOKEN", "fake-token")
	t.Setenv("TZ", "Asia/Tokyo")
	path, local := os.Getenv("PATH"), time.Local
	time.Local = time.FixedZone("elsewhere", 9*60*60)
	t.Cleanup(func() { time.Local = local })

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
	for _, name := range []string{"XDG_DATA_HOME", "GITHUB_TOKEN"} {
		if v, ok := os.LookupEnv(name); ok {
			t.Errorf("after Seal %s = %q; a variable not on the whitelist must be gone", name, v)
		}
	}
	if got := os.Getenv("PATH"); got != path {
		t.Errorf("after Seal PATH = %q; want it kept, %q", got, path)
	}
	if tz, zone := os.Getenv("TZ"), time.Local.String(); tz != testseal.Zone || zone != testseal.Zone {
		t.Errorf("after Seal TZ = %q and the local time zone is %q; want both %s", tz, zone, testseal.Zone)
	}
}

// [裁] 2026-12-15 06:16「入口经环境变量 MINGOS_FORBIDDEN_WORDS_FILE 拿路径，这个变量进环境白
// 名单」. Oracle: the whitelist the seal builds the test
// environment from keeps it when the starter has it, and still drops a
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

// Intent 2026-12-26「拆两台自造工具」怎么做「结果不进 Go 的测试缓存这件事由它无条件兜住，不靠人记得带
// `-count=1`」, 「删掉拒绝整树直跑那段」. go keeps a pass and prints it again while
// the files the test opened are unchanged; it does not see what the test
// had git or go read for it, so the scan for private words would be
// answered from before the word came in.
// Oracle: the go command itself. In a module of three packages, two through
// the seal, each one of the two ways this repository writes it (Main, and
// Run where the package tidies up after its tests), and one not, go test
// ./... run twice passes twice; the second time go marks the unsealed
// package's result "(cached)" — so these runs do cache — and neither of
// the others'.
func TestAPassThroughTheSealIsNeverAnsweredFromGosCache(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	module := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	dir := filepath.Join(t.TempDir(), "sample")
	const one = "import \"testing\"\n\nfunc TestOne(t *testing.T) {}\n"
	for path, content := range map[string]string{
		"go.mod":             "module sample.invalid\n\ngo 1.27\n\nrequire github.com/mingosx/mingos v0.0.0\n\nreplace github.com/mingosx/mingos => " + strconv.Quote(module) + "\n",
		"plain/one_test.go":  "package plain\n\n" + one,
		"sealed/one_test.go": "package sealed\n\n" + one,
		"sealed/main_test.go": "package sealed\n\nimport (\n\t\"testing\"\n\n\t\"github.com/mingosx/mingos/shared/testseal\"\n)\n\n" +
			"func TestMain(m *testing.M) { testseal.Main(m) }\n",
		"tidies/one_test.go": "package tidies\n\n" + one,
		"tidies/main_test.go": "package tidies\n\nimport (\n\t\"os\"\n\t\"testing\"\n\n\t\"github.com/mingosx/mingos/shared/testseal\"\n)\n\n" +
			"func TestMain(m *testing.M) {\n\tcode := testseal.Run(m, testseal.Seal)\n\tos.Exit(code)\n}\n",
	} {
		p := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		goBin = filepath.Join(runtime.GOROOT(), "bin", "go")
	}
	cache := os.Getenv("GOCACHE") // built packages are reused; dir is new each time, so no result is
	if cache == "" {
		cache = t.TempDir()
	}
	home := t.TempDir()
	goTest := func() string {
		cmd := exec.Command(goBin, "test", "./...")
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + filepath.Dir(goBin) + ":/usr/bin:/bin", "HOME=" + home, "GOCACHE=" + cache,
			"GOMODCACHE=" + filepath.Join(home, "modcache"), "GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=", "TMPDIR=" + os.TempDir()}
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Run(); err != nil {
			t.Fatalf("go test ./...: %v\n%s", err, out.Bytes())
		}
		return out.String()
	}
	goTest()
	again := goTest()
	cached := func(pkg string) bool {
		line := regexp.MustCompile(`(?m)^ok\s+sample\.invalid/` + pkg + `\s.*$`).FindString(again)
		if line == "" {
			t.Fatalf("go test ./... says nothing of %s\n%s", pkg, again)
		}
		return strings.HasSuffix(line, "(cached)")
	}
	if !cached("plain") {
		t.Fatalf("control: the unsealed package's pass was not answered from the cache, so nothing is told of the sealed ones'\n%s", again)
	}
	for _, pkg := range []string{"sealed", "tidies"} {
		if cached(pkg) {
			t.Errorf("%s: a pass through the seal was answered from go's cache\n%s", pkg, again)
		}
	}
}
