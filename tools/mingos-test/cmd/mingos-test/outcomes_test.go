//go:build unix

package main

// Outcomes, scope, tiers and readings: what the entry reports after running
// a sample project's tests.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Intent:「把测试跑完，告诉他通过几条、失败几条、跑的是哪个范围」——「样本项目全绿时退 0，
// 终态汇总的计数、范围与实际一致」; also「默认只选一、二档」「没有测试文件的包出的包级跳过
// 事件不算」「按平台排除一律靠文件的系统标签」「没写的按一档」, and the readings
// 「范围、命令、提交、条数、耗时、种子、并行度、内容指纹」plus「外部给了 GOCACHE 时用外部的、
// 回显来源」.
// Oracle: the green sample's source — TestAlpha (no directive → tier 1),
// TestBeta (tier 2), TestPlatCommon (no directive) pass; TestGamma (tier 3)
// is out of scope; TestOnlyOnWindows is excluded by its file's windows tag;
// package nofiles has no test files; HEAD of the sample's git repository.
//
//mingos:tier 2
func TestGreenSampleDefaultRunPassesTiersOneAndTwoAndReportsReadings(t *testing.T) {
	t.Parallel()
	s := newSample(t, "green", nil)
	r := runEntry(t, runSpec{dir: s.dir})
	if r.exitCode != 0 || r.signaled {
		t.Fatalf("exit %d (signaled %v); want 0 for an all-green sample\n%s", r.exitCode, r.signaled, r.terminal)
	}
	sum := r.summary(t)

	for _, name := range []string{"TestAlpha", "TestBeta", "TestPlatCommon"} {
		sum.mustOutcome(t, name, "pass")
	}
	if a, ok := sum.find("TestAlpha"); ok && a.Tier != 1 {
		t.Errorf("TestAlpha has no tier directive; tier = %d, want 1", a.Tier)
	}
	if b, ok := sum.find("TestBeta"); ok && b.Tier != 2 {
		t.Errorf("TestBeta declares tier 2; tier = %d", b.Tier)
	}
	if sum.Counts.Selected != 3 || sum.Counts.Passed != 3 || sum.Counts.Failed != 0 || sum.Counts.Unprocessed != 0 {
		t.Errorf("counts = %+v; want 3 selected, 3 passed, 0 failed, 0 unprocessed", sum.Counts)
	}
	if _, ok := sum.find("TestGamma"); ok {
		t.Errorf("tier-3 TestGamma was selected in a default run")
	}
	if !containsTest(sum.OutOfScope, "TestGamma") {
		t.Errorf("out_of_scope = %+v; want tier-3 TestGamma listed", sum.OutOfScope)
	}
	if _, ok := sum.find("TestOnlyOnWindows"); ok {
		t.Errorf("TestOnlyOnWindows (windows-tagged file) appears among selected outcomes")
	}
	if !containsTest(sum.PlatformExcluded, "TestOnlyOnWindows") {
		t.Errorf("platform_excluded = %+v; want TestOnlyOnWindows listed", sum.PlatformExcluded)
	}
	for _, o := range sum.Outcomes {
		if o.Package == s.pkg("nofiles") {
			t.Errorf("package without test files produced an outcome: %+v", o)
		}
	}

	// Readings.
	if !slices.Equal(sum.Scope.Tiers, []int{1, 2}) || sum.Scope.Full || len(sum.Scope.Named) != 0 {
		t.Errorf("scope = %+v; want tiers [1 2], not full, nothing named", sum.Scope)
	}
	if c := rawString(sum.Command); c == "" || c == "null" || c == "[]" {
		t.Errorf("command reading is empty: %s", sum.Command)
	}
	if head := s.git(t, "rev-parse", "HEAD"); sum.Commit != head {
		t.Errorf("commit = %q; want the sample's HEAD %q", sum.Commit, head)
	}
	if sum.DurationMS == nil || *sum.DurationMS < 0 {
		t.Errorf("duration_ms missing or negative")
	}
	if seed := rawString(sum.Seed); seed == "" || seed == "null" {
		t.Errorf("seed reading missing")
	}
	if sum.Parallelism < 1 {
		t.Errorf("parallelism = %d; want ≥ 1", sum.Parallelism)
	}
	if sum.Fingerprint == "" {
		t.Errorf("fingerprint reading missing")
	}
	if sum.GoCache.Path != shared.cache || sum.GoCache.Source != "GOCACHE" {
		t.Errorf("gocache = %+v; GOCACHE was given as %q, want it used and its source echoed as GOCACHE", sum.GoCache, shared.cache)
	}
}

func containsTest(list []outcome, test string) bool {
	for _, o := range list {
		if o.Test == test {
			return true
		}
	}
	return false
}

// Intent:「故意弄坏一条测试再跑，它报红、点名是哪一条」——「样本里一条断言失败时退 1，汇总
// 逐项结局里点名那一条、记处理完结论不好」.
// Oracle: the failing sample — TestBroken calls t.Fatal, TestPasses passes.
//
//mingos:tier 2
func TestOneFailingAssertionExitsOneAndNamesThatTest(t *testing.T) {
	t.Parallel()
	s := newSample(t, "failing", nil)
	r := runEntry(t, runSpec{dir: s.dir})
	if r.exitCode != 1 || r.signaled {
		t.Errorf("exit %d (signaled %v); want 1", r.exitCode, r.signaled)
	}
	sum := r.summary(t)
	sum.mustOutcome(t, "TestBroken", "fail")
	sum.mustOutcome(t, "TestPasses", "pass")
	if sum.Counts.Failed != 1 || sum.Counts.Passed != 1 {
		t.Errorf("counts = %+v; want 1 passed, 1 failed", sum.Counts)
	}
}

// Intent:「用例级的跳过记没处理完」——「样本里一条用例自己跳过，它记没处理完、整趟退 1」.
// Oracle: the skipping sample — TestSkipsItself calls t.Skip, TestRuns passes;
// one of two processed → only part processed → exit 1.
//
//mingos:tier 2
func TestCaseLevelSkipIsUnprocessedAndRunExitsOne(t *testing.T) {
	t.Parallel()
	s := newSample(t, "skipping", nil)
	r := runEntry(t, runSpec{dir: s.dir})
	if r.exitCode != 1 || r.signaled {
		t.Errorf("exit %d (signaled %v); want 1", r.exitCode, r.signaled)
	}
	sum := r.summary(t)
	sum.mustOutcome(t, "TestSkipsItself", "unprocessed")
	sum.mustOutcome(t, "TestRuns", "pass")
}

// Intent:「编不过的包，静态列得出的用例逐个记没处理完；一条都没处理完时退登记的失败码（不是
// 0、1、2）」.
// Oracle: the buildfail sample — b_test.go references an undefined symbol,
// so the package cannot compile; its source lists TestOne and TestTwo.
//
//mingos:tier 2
func TestCompileFailureListsEachStaticTestAsUnprocessedAndExitsRegisteredFailure(t *testing.T) {
	t.Parallel()
	s := newSample(t, "buildfail", nil)
	r := runEntry(t, runSpec{dir: s.dir})
	assertRegisteredFailure(t, r)
	sum := r.summary(t)
	sum.mustOutcome(t, "TestOne", "unprocessed")
	sum.mustOutcome(t, "TestTwo", "unprocessed")
	if sum.Counts.Unprocessed != 2 || sum.Counts.Passed != 0 || sum.Counts.Failed != 0 {
		t.Errorf("counts = %+v; want 2 unprocessed and nothing else", sum.Counts)
	}
}

// Intent:「选中零条」——「点名一个不存在的用例，退登记的失败码，不退 0」.
// Oracle: no test named TestNoSuchTest exists in the green sample.
//
//mingos:tier 2
func TestNamingANonexistentTestExitsRegisteredFailure(t *testing.T) {
	t.Parallel()
	s := newSample(t, "green", nil)
	r := runEntry(t, runSpec{dir: s.dir, args: []string{"TestNoSuchTest"}})
	assertRegisteredFailure(t, r)
}

// Intent:「默认只选一、二档」——「点名它时照跑；「全量」选项把它选上」.
// Oracle: TestGamma declares tier 3 in the green sample's source.
//
//mingos:tier 2
func TestTierThreeRunsWhenNamedOrWithFull(t *testing.T) {
	t.Parallel()
	t.Run("named", func(t *testing.T) {
		t.Parallel()
		s := newSample(t, "green", nil)
		r := runEntry(t, runSpec{dir: s.dir, args: []string{"TestGamma"}})
		if r.exitCode != 0 {
			t.Errorf("exit %d; want 0", r.exitCode)
		}
		sum := r.summary(t)
		sum.mustOutcome(t, "TestGamma", "pass")
		if len(sum.Outcomes) != 1 {
			t.Errorf("naming TestGamma selected %d tests: %+v; want only it", len(sum.Outcomes), sum.Outcomes)
		}
		if !slices.Equal(sum.Scope.Named, []string{"TestGamma"}) {
			t.Errorf("scope.named = %v; want [TestGamma]", sum.Scope.Named)
		}
	})
	t.Run("full", func(t *testing.T) {
		t.Parallel()
		s := newSample(t, "green", nil)
		r := runEntry(t, runSpec{dir: s.dir, args: []string{"--full"}})
		if r.exitCode != 0 {
			t.Errorf("exit %d; want 0", r.exitCode)
		}
		sum := r.summary(t)
		sum.mustOutcome(t, "TestGamma", "pass")
		sum.mustOutcome(t, "TestAlpha", "pass")
		if !sum.Scope.Full || len(sum.OutOfScope) != 0 {
			t.Errorf("--full: scope.full = %v, out_of_scope = %+v; want full and nothing out of scope", sum.Scope.Full, sum.OutOfScope)
		}
	})
}

// Intent:「每条测试用一行指令注释声明自己是几档」——「写错的档位指令被拒绝、报错点名是哪个文件」.
// Oracle: a directive with an out-of-range tier and a misspelled directive
// verb, each in bad_test.go; the run must not succeed, must not be a usage
// error (the command line is fine), and must name the file.
//
//mingos:tier 2
func TestMalformedTierDirectiveIsRejectedNamingTheFile(t *testing.T) {
	t.Parallel()
	for name, directive := range map[string]string{
		"tier value out of range": "//mingos:tier 4",
		"unknown directive":       "//mingos:teir 2",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bad := "package a\n\nimport \"testing\"\n\n// TestBad carries a malformed directive.\n//\n" + directive + "\nfunc TestBad(t *testing.T) {}\n"
			s := newSample(t, "baddirective", map[string]string{"a/bad_test.go": bad})
			r := runEntry(t, runSpec{dir: s.dir})
			if r.exitCode == 0 || r.exitCode == 2 || r.signaled {
				t.Errorf("exit %d (signaled %v); want a failure that is not a usage error", r.exitCode, r.signaled)
			}
			if !strings.Contains(string(r.terminal), "bad_test.go") {
				t.Errorf("terminal line does not name bad_test.go:\n%s", r.terminal)
			}
		})
	}
}

// Intent: readings carry「内容指纹（对模块下全部受版本控制的文件取哈希）」.
// Oracle: git decides what is tracked — an untracked file must not move the
// fingerprint; editing a tracked file must.
//
//mingos:tier 2
func TestFingerprintFollowsTrackedFilesOnly(t *testing.T) {
	t.Parallel()
	s := newSample(t, "green", nil)
	base := runEntry(t, runSpec{dir: s.dir}).summary(t).Fingerprint

	s.write(t, "notes-untracked.txt", "not under version control\n")
	afterUntracked := runEntry(t, runSpec{dir: s.dir}).summary(t).Fingerprint
	if afterUntracked != base {
		t.Errorf("adding an untracked file changed the fingerprint %q → %q", base, afterUntracked)
	}

	f, err := os.OpenFile(filepath.Join(s.dir, "a", "a.go"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("\n// edited after the commit\n")
	_ = f.Close()
	afterTracked := runEntry(t, runSpec{dir: s.dir}).summary(t).Fingerprint
	if afterTracked == base {
		t.Errorf("editing tracked a/a.go left the fingerprint unchanged (%q)", base)
	}
}

// Intent:「用例顺序随机、带种子」——「读数里带种子；用同一个种子重放，顺序相同」; also
// 「参数用自己写的小解析器」(options and test names may come in any order).
// Oracle: the order sample's eight tests append their names to a log as they
// run; the log is the observed order.
//
//mingos:tier 2
func TestOrderIsShuffledAndReplaysFromTheReportedSeed(t *testing.T) {
	t.Parallel()
	logPath := filepath.Join(t.TempDir(), "order.log")
	s := newSample(t, "order", map[string]string{"o/zz_gen_test.go": genConst("o", "orderLog", logPath)})
	runOrder := func(args ...string) ([]string, *summary) {
		t.Helper()
		_ = os.Remove(logPath)
		r := runEntry(t, runSpec{dir: s.dir, args: args})
		if r.exitCode != 0 {
			t.Fatalf("%v: exit %d; want 0\n%s", args, r.exitCode, r.terminal)
		}
		data, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatalf("%v: order log: %v", args, err)
		}
		order := strings.Fields(string(data))
		if len(order) != 8 {
			t.Fatalf("%v: %d tests logged; want 8: %v", args, len(order), order)
		}
		return order, r.summary(t)
	}

	first, sum := runOrder()
	seed := rawString(sum.Seed)
	if seed == "" || seed == "null" {
		t.Fatalf("default run reports no seed")
	}
	replay, sum2 := runOrder("--seed", seed)
	if !slices.Equal(first, replay) {
		t.Errorf("replaying seed %s gave order %v; the original run gave %v", seed, replay, first)
	}
	if got := rawString(sum2.Seed); got != seed {
		t.Errorf("replay reports seed %q; want %q", got, seed)
	}

	orders := map[string]bool{}
	for _, sd := range []string{"1", "2", "3", "4"} {
		o, _ := runOrder("--seed", sd)
		orders[strings.Join(o, ",")] = true
	}
	if len(orders) < 2 {
		t.Errorf("seeds 1–4 all produced the same order %v; order is not shuffled", orders)
	}

	// Options after a test name are still options.
	_, sum3 := runOrder("TestO1", "TestO2", "TestO3", "TestO4", "TestO5", "TestO6", "TestO7", "TestO8", "--seed", "7")
	if got := rawString(sum3.Seed); got != "7" {
		t.Errorf("--seed 7 after the test names: seed reading %q; want 7", got)
	}
}

// Intent [补] 19:19: the entry does not set GOCACHE — Go's default location
// is used, a caller-given GOCACHE is used as is with its source echoed
// (covered in the green default-run test). Here GOCACHE is not given:
// the go children build into Go's default cache under the fake home (the
// harness accepts exactly that and telemetry, nothing else), and the reading
// reports Go's default path with a source other than GOCACHE.
// Oracle for the default path: `go env GOCACHE` with the same HOME.
//
//mingos:tier 2
func TestWithoutGOCACHEGoBuildsIntoItsDefaultCacheAndNothingElseLandsInHome(t *testing.T) {
	t.Parallel()
	s := newSample(t, "green", nil)
	r := runEntry(t, runSpec{dir: s.dir, env: map[string]string{"GOCACHE": ""}})
	if r.exitCode != 0 {
		t.Fatalf("exit %d; want 0\n%s", r.exitCode, r.terminal)
	}
	want := goOwnDirs(t, r.home, map[string]string{})[0]
	sum := r.summary(t)
	if sum.GoCache.Path != want || sum.GoCache.Source == "GOCACHE" || sum.GoCache.Source == "" {
		t.Errorf("gocache = %+v; want Go's default %s with a non-GOCACHE source", sum.GoCache, want)
	}
}
