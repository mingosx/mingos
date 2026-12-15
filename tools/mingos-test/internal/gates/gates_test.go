//go:build unix

package gates_test

// The first batch of code-rule gates (intent:「第一批门照「五」第 6 样「第一张落地的门」那张清单…
// 全部进 `go tool mingos-test`，每道门同批给一个必须拒绝的样本与它在真实代码上的命中数」;
// 测什么「第一批门……故意违规的样本被门拦下」:「清单里每道门一条反例被拦、一条正例放行，并报真实代码上
// 的命中数」).
//
// Each gate is run three ways, all with the same function: on a sample
// that must be refused (one file per way of breaking the rule, so every
// condition has a counter-example of its own — 测试标准 1.6), on a sample or
// rows that must pass, and on this module itself, which must pass and
// whose judged list must hold files or packages known to be there (the
// hit count, logged: a gate that judged nothing passes trivially).
// The samples live in testdata/ (go ignores it). Every place a sample breaks
// the rule ends its line with the comment "// want": the gate must report
// exactly those lines, no more. Every sample also breaks the rule in a file
// built only for macOS, one only for Linux and one only for Windows: the
// gates read every system, not just the one they run on.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
	"github.com/mingosx/mingos/tools/mingos-test/internal/gates"
)

func TestMain(m *testing.M) { testseal.Main(m) }

func here() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(file)
}

// projectRoot is this module's root: four levels above this package.
func projectRoot() string { return filepath.Clean(filepath.Join(here(), "..", "..", "..", "..")) }

func goBin() string {
	if p, err := exec.LookPath("go"); err == nil {
		return p
	}
	return filepath.Join(runtime.GOROOT(), "bin", "go")
}

// buildCache is the build cache of the go children of one test: the one the
// test process was given, or one of the test's own (shared by its subtests,
// so the toolchain's packages are built once).
func buildCache(t *testing.T) string {
	if c := os.Getenv("GOCACHE"); c != "" {
		return c
	}
	return t.TempDir()
}

func module(t *testing.T, cache, root string) gates.Module {
	return gates.Module{Root: root, Go: goBin(), Env: []string{
		"PATH=" + filepath.Dir(goBin()) + ":/usr/bin:/bin",
		"GOCACHE=" + cache, "GOMODCACHE=" + filepath.Join(t.TempDir(), "modcache"),
		// -buildvcs=false: a gate asking go about this module must not make
		// go run git status in it (review r3 M1).
		"GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=-buildvcs=false", "TMPDIR=" + os.TempDir(),
	}}
}

func sample(t *testing.T, cache, name string) gates.Module {
	return module(t, cache, filepath.Join(here(), "testdata", name))
}

type place struct {
	File string
	Line int
}

// wanted lists the places a sample marks as breaking the rule: every line
// of a .go file in it that ends in the comment "// want", plus the package
// directories named in packages (a misplaced package has no line).
func wanted(t *testing.T, m gates.Module, packages ...string) []place {
	t.Helper()
	var out []place
	err := filepath.WalkDir(m.Root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(m.Root, p)
		for i, line := range strings.Split(string(data), "\n") {
			if strings.HasSuffix(strings.TrimSpace(line), "// want") {
				out = append(out, place{filepath.ToSlash(rel), i + 1})
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range packages {
		out = append(out, place{pkg, 0})
	}
	if len(out) == 0 {
		t.Fatalf("sample %s marks nothing as breaking the rule", m.Root)
	}
	return out
}

// expectFindings: the gate reports exactly the places in want — the right
// file and the right line, each once, each saying what it found.
func expectFindings(t *testing.T, r gates.Report, err error, want []place) {
	t.Helper()
	if err != nil {
		t.Fatalf("gate error: %v", err)
	}
	var got []place
	seen := map[place]bool{}
	for _, f := range r.Findings {
		p := place{f.File, f.Line}
		if seen[p] {
			t.Errorf("finding reported twice: %s:%d", f.File, f.Line)
		}
		seen[p] = true
		if f.What == "" {
			t.Errorf("finding %+v does not say what it found", f)
		}
		got = append(got, p)
	}
	order := func(a, b place) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		return a.Line - b.Line
	}
	slices.SortFunc(got, order)
	want = slices.Clone(want)
	slices.SortFunc(want, order)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings at %v\nwant exactly %v\nall: %+v", got, want, r.Findings)
	}
}

// onThisModule: no finding, and the judged list holds every item in must.
func onThisModule(t *testing.T, r gates.Report, err error, must ...string) {
	t.Helper()
	if err != nil {
		t.Fatalf("gate error on this module: %v", err)
	}
	t.Logf("judged %d item(s) in this module", len(r.Judged))
	for _, f := range r.Findings {
		t.Errorf("this module breaks the rule: %s:%d %s", f.File, f.Line, f.What)
	}
	for _, m := range must {
		if !slices.Contains(r.Judged, m) {
			t.Errorf("judged list does not hold %q, which is in this module; the gate did not look at it\njudged: %q", m, r.Judged)
		}
	}
}

// 方案「五」第 6 样「依赖无环、依赖方向、模块私有性（编译器加 go list 判定，三个系统各跑）」with the
// 布局 rules: only cmd/, internal/, contract/ in a component (tools: cmd/,
// internal/), not directly in its top directory; the module root holds
// test files only; a contract imports no
// internal or cmd package; shared/ imports no component and no tool; nobody
// outside a tool imports it; test files count, in-package and external
// (package x_test) alike. Oracle: the bad sample breaks
// each rule once — import lines marked "// want", misplaced packages named
// here — on macOS, Linux and Windows alike or on just one of them; the good
// sample uses every allowed edge.
//
//mingos:tier 2
func TestLayoutGateRefusesEveryMisplacedPackageAndForbiddenImport(t *testing.T) {
	cache := buildCache(t)
	ctx := context.Background()
	t.Run("refuses", func(t *testing.T) {
		m := sample(t, cache, "layout/bad")
		r, err := gates.Layout(ctx, m)
		expectFindings(t, r, err, wanted(t, m, "alpha/extra", "beta", "tools/t/pub", "."))
	})
	t.Run("passes", func(t *testing.T) {
		r, err := gates.Layout(ctx, sample(t, cache, "layout/good"))
		expectFindings(t, r, err, nil)
		if !slices.Contains(r.Judged, "sample.invalid/layout/beta/internal/b") {
			t.Errorf("judged %q does not hold beta/internal/b", r.Judged)
		}
	})
	t.Run("this module", func(t *testing.T) {
		r, err := gates.Layout(ctx, module(t, cache, projectRoot()))
		onThisModule(t, r, err, "github.com/mingosx/mingos/root/cmd/mingos", "github.com/mingosx/mingos/root/contract",
			"github.com/mingosx/mingos/shared/cli", "github.com/mingosx/mingos/tools/mingos-test/cmd/mingos-test")
	})
}

// 第一批门「环境读取只在入口（一个读源码的小程序）」(开发标准 1.5). The one excuse is the
// test seal, shared/testseal, where every test process starts and rebuilds
// its environment before code under test runs (测试标准 3.1「测试进程启动处的封死改写不在
// 此限」); not a package beside it, not one below it, not another package
// called testseal. Oracle: each way of
// reading the environment outside a main package once (the os calls,
// TempDir, Getwd (it reads PWD), filepath.Abs (through Getwd) and the user
// directories included, syscall.Getenv, os under
// another name, the function taken as a value, one file per system, and a
// second file of the main package — 开发标准 1.5: the reading lives in the
// entry file itself), the line marked "// want"; a method that happens to be
// called Getenv, the file holding func main, the seal and a test file are
// not findings.
//
//mingos:tier 2
func TestEnvReadsGateRefusesEveryReadOutsideAnEntryButTheSeal(t *testing.T) {
	cache := buildCache(t)
	t.Run("refuses", func(t *testing.T) {
		m := sample(t, cache, "env")
		r, err := gates.EnvReads(m)
		expectFindings(t, r, err, wanted(t, m))
		for _, f := range []string{"cmd/tool/main.go", "internal/x/x.go", "internal/x/winonly.go", "internal/x/linonly.go", "shared/testseal/seal.go"} {
			if !slices.Contains(r.Judged, f) {
				t.Errorf("judged %q does not hold %s", r.Judged, f)
			}
		}
	})
	t.Run("this module", func(t *testing.T) {
		r, err := gates.EnvReads(module(t, cache, projectRoot()))
		onThisModule(t, r, err, "tools/mingos-test/cmd/mingos-test/main.go", "root/cmd/mingos/main.go", "shared/cli/sys_windows.go",
			"tools/mingos-test/internal/gates/gates.go")
	})
}

// 第一批门 R8「源码里直接起协程、不经包装的拦下」. The one place allowed is the wrapper
// itself: the function Go of shared/cli — not another function of that
// package, not another function or method called Go, not a function Go of
// another package called cli. Oracle: every form of
// go statement elsewhere (a call, a literal, a method, in an entry, one
// file per system) and the standard library calls that start the caller's
// function on a goroutine of their own (time.AfterFunc, context.AfterFunc,
// runtime.SetFinalizer, runtime.AddCleanup — code review r1 中1, review r6;
// also under another import name and taken as a value), the line marked
// "// want"; a call of a function merely
// named Go and test files are not findings.
//
//mingos:tier 2
func TestGoroutinesGateRefusesEveryGoStatementOutsideTheSharedWrapper(t *testing.T) {
	cache := buildCache(t)
	t.Run("refuses", func(t *testing.T) {
		m := sample(t, cache, "goroutine")
		r, err := gates.Goroutines(m)
		expectFindings(t, r, err, wanted(t, m))
	})
	t.Run("this module", func(t *testing.T) {
		r, err := gates.Goroutines(module(t, cache, projectRoot()))
		onThisModule(t, r, err, "shared/cli/cli.go", "tools/mingos-test/internal/wrap/run.go", "shared/cli/sys_windows.go",
			"tools/mingos-test/internal/gates/gates.go")
	})
}

// 第一批门「路径字面片段只在一处」(方案「五」第 4 样「系统路径的字面片段（`.local/share`、`AppData`、
// `XDG_` 这类）只许出现在那个小函数所在的包里；只拦非测试文件」). Oracle: each fragment once —
// .local/share, AppData, XDG_, LOCALAPPDATA, inside a raw string, split
// over two literals, one file per system — on the line marked "// want";
// shared/basedir spelling them all out, a comment and a test file are not
// findings; a package below shared/basedir or another package called
// basedir is.
//
//mingos:tier 2
func TestPathLiteralsGateRefusesSystemPathFragmentsOutsideBasedir(t *testing.T) {
	cache := buildCache(t)
	t.Run("refuses", func(t *testing.T) {
		m := sample(t, cache, "pathlit")
		r, err := gates.PathLiterals(m)
		expectFindings(t, r, err, wanted(t, m))
		if !slices.Contains(r.Judged, "shared/basedir/basedir.go") {
			t.Errorf("judged %q does not hold shared/basedir/basedir.go", r.Judged)
		}
	})
	t.Run("this module", func(t *testing.T) {
		r, err := gates.PathLiterals(module(t, cache, projectRoot()))
		// The gates' own source is judged like any other (review r2 M1): it may
		// not hold the fragments it looks for as literals.
		onThisModule(t, r, err, "root/cmd/mingos/main.go", "root/contract/contract.go", "shared/cli/sys_windows.go",
			"tools/mingos-test/internal/gates/gates.go")
	})
}

// 第一批门「穷举测试（go/types 取全值集与全部消费方）」(R6; 开发标准 1.3「新增一个值时消费方在编译期
// 或测试期报错」). Oracle: Color's values come from every non-test file of its
// package for each system (Blue from another file, Violet declared through
// the alias Shade, Black on Windows only, Gray on Linux only; Pink in a test
// file and an untyped constant in the same block not at all; Silver on
// macOS only); a switch
// reached through the alias is a switch on Color; default is not coverage;
// the unmarked Plain is not judged. Each switch that misses a value is
// marked "// want" on its switch line. On this module the manifest problem
// codes are a closed set.
//
//mingos:tier 2
func TestExhaustiveGateRefusesASwitchMissingAValueOnAnySystem(t *testing.T) {
	cache := buildCache(t)
	ctx := context.Background()
	t.Run("refuses", func(t *testing.T) {
		m := sample(t, cache, "enum")
		r, err := gates.Exhaustive(ctx, m)
		expectFindings(t, r, err, wanted(t, m))
		if want := []string{"sample.invalid/enum/e.Color"}; !reflect.DeepEqual(r.Judged, want) {
			t.Errorf("judged types %q; want exactly %q (Plain is not marked)", r.Judged, want)
		}
	})
	t.Run("this module", func(t *testing.T) {
		r, err := gates.Exhaustive(ctx, module(t, cache, projectRoot()))
		onThisModule(t, r, err, "github.com/mingosx/mingos/root/contract.Problem")
		// 方案「五」第 6 样「根的清单状态与运行期 code 从第一张起就照这个形状写」(R6 changed how
		// values are found, not what is covered): the root's own error codes
		// are a closed set too (review r3 L6).
		if !slices.ContainsFunc(r.Judged, func(s string) bool {
			return strings.HasPrefix(s, "github.com/mingosx/mingos/root/") && s != "github.com/mingosx/mingos/root/contract.Problem"
		}) {
			t.Errorf("judged types %q hold no closed set of the root besides contract.Problem; its error codes must be one", r.Judged)
		}
	})
}

// 第一批门「go.mod 里不许有 toolchain 行」(方案「五」裁定块末条). Oracle: a toolchain
// directive, indented or not, is a finding on its line of go.mod; one only
// mentioned in a comment is not.
func TestToolchainGateRefusesAToolchainLineInGoMod(t *testing.T) {
	cache := buildCache(t)
	rows := []struct {
		name  string
		gomod string
		line  int // 0: no finding
	}{
		{"toolchain line", "module m\n\ngo 1.27\n\ntoolchain go1.27.4\n", 5},
		{"indented toolchain line", "module m\n\ngo 1.27\n\t toolchain go1.28.0\n", 4},
		{"only in a comment", "module m\n\ngo 1.27\n\n// toolchain go1.27.4 is not wanted here\n", 0},
		{"none", "module m\n\ngo 1.27\n", 0},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(r.gomod), 0o644); err != nil {
				t.Fatal(err)
			}
			rep, err := gates.Toolchain(gates.Module{Root: dir})
			var want []place
			if r.line > 0 {
				want = []place{{"go.mod", r.line}}
			}
			expectFindings(t, rep, err, want)
		})
	}
	t.Run("this module", func(t *testing.T) {
		r, err := gates.Toolchain(module(t, cache, projectRoot()))
		onThisModule(t, r, err, "go.mod")
	})
}
