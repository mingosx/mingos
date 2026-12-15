//go:build unix

package testseal_test

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func goBin() string {
	if p, err := exec.LookPath("go"); err == nil {
		return p
	}
	return filepath.Join(runtime.GOROOT(), "bin", "go")
}

// wholeTree copies testdata/wholetree (two packages, a and b, each with a
// TestMain through this module's seal and one passing test) into a fresh
// module that replaces this module with the working tree.
func wholeTree(t *testing.T) string {
	t.Helper()
	src := filepath.Join(moduleRoot(t), "shared", "testseal", "testdata", "wholetree")
	dst := filepath.Join(t.TempDir(), "wholetree")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	gomod := fmt.Sprintf("module sample.invalid/wholetree\n\ngo 1.27\n\nrequire github.com/mingosx/mingos v0.0.0\n\nreplace github.com/mingosx/mingos => %s\n",
		strconv.Quote(moduleRoot(t)))
	if err := os.WriteFile(filepath.Join(dst, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

// buildCache is the build cache of these go runs: the one the test process
// was given when there is one (built packages are reused; each sample copy
// lives in a fresh directory, so no test result of one row is replayed in
// another), otherwise one of this test's own.
func buildCache(t *testing.T) string {
	if c := os.Getenv("GOCACHE"); c != "" {
		return c
	}
	return t.TempDir()
}

// goTest runs plain go test in dir, as a person types it: with a home and
// no entry anywhere.
func goTest(t *testing.T, dir, cache string, args ...string) (int, string) {
	t.Helper()
	home := t.TempDir()
	cmd := exec.Command(goBin(), append([]string{"test"}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=" + filepath.Dir(goBin()) + ":/usr/bin:/bin", "HOME=" + home,
		"GOCACHE=" + cache, "GOMODCACHE=" + filepath.Join(home, "modcache"),
		"GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=", "TMPDIR=" + os.TempDir(),
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), out.String()
	}
	if err != nil {
		t.Fatalf("go test %q: %v", args, err)
	}
	return 0, out.String()
}

// Intent 测什么「在 mingos 里直接敲 `go test ./...` 被拒绝」:「没点名的整树直跑失败并指向
// `go tool mingos-test`；点名一个包直跑照常」(测试标准 5.3「没点名的整树跑，由项目在启动处拒绝，
// 拒绝时指明走入口」). Oracle: the go command's own exit code and output, on a
// module whose packages go through this seal. The cache row: a person who
// first ran each package by name (both pass, and go caches both results)
// and then types go test ./... must still be refused — a cached pass
// replayed without running the seal is not a refusal.
//
//mingos:tier 2
func TestWholeTreeDirectGoTestIsRefusedButANamedPackageRuns(t *testing.T) {
	cache := buildCache(t) // one for every run below: the toolchain's packages are built once
	// A named package runs, whatever options come with it: an option's
	// value is not a package pattern (code review r1 低2).
	for _, args := range [][]string{{"./a"}, {"-run", "TestPasses", "./a"}, {"-run", "all", "./a"}, {"-coverpkg", "./...", "./a"}} {
		t.Run("named package runs: go test "+strings.Join(args, " "), func(t *testing.T) {
			dir := wholeTree(t)
			if code, out := goTest(t, dir, cache, args...); code != 0 {
				t.Errorf("go test %s exited %d; a named package must run as usual\n%s", strings.Join(args, " "), code, out)
			}
		})
	}
	// With options in front too, switches and options with a value alike
	// (review r7 中1: go test -v ./... is how it is usually typed).
	for _, args := range [][]string{{"./..."}, {"sample.invalid/wholetree/..."}, {"-v", "./..."}, {"-count", "1", "./..."}} {
		t.Run("whole tree as go test "+strings.Join(args, " ")+" is refused and points to the entry", func(t *testing.T) {
			dir := wholeTree(t)
			code, out := goTest(t, dir, cache, args...)
			if code == 0 {
				t.Errorf("go test %s exited 0; the whole tree run directly must fail\n%s", strings.Join(args, " "), out)
			}
			if !strings.Contains(out, "go tool mingos-test") {
				t.Errorf("go test %s output does not point to go tool mingos-test\n%s", strings.Join(args, " "), out)
			}
		})
	}
	t.Run("whole tree after each package passed by name is still refused", func(t *testing.T) {
		dir := wholeTree(t)
		for _, p := range []string{"./a", "./b"} {
			if code, out := goTest(t, dir, cache, p); code != 0 {
				t.Fatalf("go test %s exited %d\n%s", p, code, out)
			}
		}
		// Reading, not a requirement: whether the seal leaves named runs
		// cacheable is the implementation's choice; when it does, the run
		// below replays cached passes unless the seal stops that.
		if code, out := goTest(t, dir, cache, "./a"); code != 0 {
			t.Fatalf("second go test ./a exited %d\n%s", code, out)
		} else {
			t.Logf("second named run replayed from the cache: %v", strings.Contains(out, "(cached)"))
		}
		code, out := goTest(t, dir, cache, "./...")
		if code == 0 || !strings.Contains(out, "go tool mingos-test") {
			t.Errorf("go test ./... after both packages passed by name: exit %d; want a failure pointing to go tool mingos-test\n%s", code, out)
		}
	})
}
