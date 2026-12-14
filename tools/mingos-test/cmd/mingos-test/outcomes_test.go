//go:build unix

package main

// Outcomes, scope, tiers and readings: what the entry reports after running
// a sample project's tests.

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Intent:「把测试跑完，告诉他通过几条、失败几条、跑的是哪个范围」——「样本项目全绿时退 0，
// 终态汇总的计数、范围与实际一致」; also「默认只选一、二档」「没有测试文件的包出的包级跳过
// 事件不算」「按平台排除一律靠文件的系统标签」「没写的按一档」, and the readings
// 「范围、命令、提交、条数、耗时、种子、并行度、内容指纹」plus「调用方给了（GOCACHE）就照用
// 并回显来源」([补] 19:19).
// Oracle: the green sample's source —
//   - selected and passing: a.TestAlpha (no directive → tier 1), a.TestBeta
//     (tier 2), a.TestWithSubtests (one top-level test; its subtests are not
//     units of their own — [裁] 19:38 ⑤), plat.TestPlatCommon,
//     twin.TestGamma (no directive, same name as a tier-3 test elsewhere: a
//     name-based global skip would wrongly drop it — the reason the intent
//     discarded that design);
//   - out of scope: tier3.TestGamma, tier3.TestGammaExtra (tier 3);
//   - excluded by platform: plat.TestOnlyOnWindows (//go:build windows line only, no suffix),
//     plat.TestSuffixWindows (_windows file-name suffix only), and
//     winonly.TestWinOnlyPkg (a package that exists only on Windows);
//   - package nofiles has no test files;
//   - a/testdata/ (one package Windows-only), a/_hidden/ and a/.dotted/ hold
//     test files that Go never builds: they appear in no list at all;
//   - HEAD of the sample's git repository.
//
//mingos:tier 2
func TestGreenSampleDefaultRunSelectsTiersOneAndTwoListsExclusionsAndReportsReadings(t *testing.T) {
	t.Parallel()
	s := newSample(t, "green", nil)
	r := runEntry(t, runSpec{dir: s.dir})
	if r.exitCode != 0 || r.signaled {
		t.Fatalf("exit %d (signaled %v); want 0 for an all-green sample\n%s", r.exitCode, r.signaled, r.terminal)
	}
	sum := r.summary(t)

	pass := [][2]string{{"a", "TestAlpha"}, {"a", "TestBeta"}, {"a", "TestWithSubtests"}, {"plat", "TestPlatCommon"}, {"twin", "TestGamma"}}
	for _, pt := range pass {
		sum.mustOutcomeIn(t, s.pkg(pt[0]), pt[1], "pass")
	}
	if a, ok := sum.findIn(s.pkg("a"), "TestAlpha"); ok && a.Tier != 1 {
		t.Errorf("TestAlpha has no tier directive; tier = %d, want 1", a.Tier)
	}
	if b, ok := sum.findIn(s.pkg("a"), "TestBeta"); ok && b.Tier != 2 {
		t.Errorf("TestBeta declares tier 2; tier = %d", b.Tier)
	}
	if sum.Counts.Selected != len(pass) || sum.Counts.Passed != len(pass) || sum.Counts.Failed != 0 || sum.Counts.Unprocessed != 0 {
		t.Errorf("counts = %+v; want %d selected and passed, 0 failed, 0 unprocessed", sum.Counts, len(pass))
	}
	for _, o := range sum.Outcomes {
		if strings.Contains(o.Test, "/") {
			t.Errorf("subtest %s counted as a unit of its own", o.Test)
		}
		if o.Package == s.pkg("nofiles") {
			t.Errorf("package without test files produced an outcome: %+v", o)
		}
	}
	for _, name := range []string{"TestInsideTestdata", "TestInsideTestdataWindows", "TestInsideUnderscoreDir", "TestInsideDotDir"} {
		if strings.Contains(string(r.terminal), name) {
			t.Errorf("%s lives under testdata/ and must appear in no list:\n%s", name, r.terminal)
		}
	}
	for _, name := range []string{"TestGamma", "TestGammaExtra"} {
		if _, ok := sum.findIn(s.pkg("tier3"), name); ok {
			t.Errorf("tier-3 tier3.%s was selected in a default run", name)
		}
		if !listed(sum.OutOfScope, s.pkg("tier3"), name) {
			t.Errorf("out_of_scope = %+v; want tier-3 tier3.%s listed", sum.OutOfScope, name)
		}
	}
	for _, pt := range [][2]string{{"plat", "TestOnlyOnWindows"}, {"plat", "TestSuffixWindows"}, {"winonly", "TestWinOnlyPkg"}} {
		if _, ok := sum.findIn(s.pkg(pt[0]), pt[1]); ok {
			t.Errorf("%s.%s (Windows only) appears among selected outcomes", pt[0], pt[1])
		}
		if !listed(sum.PlatformExcluded, s.pkg(pt[0]), pt[1]) {
			t.Errorf("platform_excluded = %+v; want %s.%s listed", sum.PlatformExcluded, pt[0], pt[1])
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
// TestTableWithSkippedRow passes as a whole while one of its subtests skips
// (go test -json reports the parent as pass): units are top-level tests
// ([裁] 19:38 ⑤), and a unit with a skipped row is not a clean pass
// ([裁] 19:52), so it is unprocessed too. Exit 1.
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
	sum.mustOutcome(t, "TestTableWithSkippedRow", "unprocessed")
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
		// Exactly the tests named TestGamma, in every package, whatever
		// their tier; not TestGammaExtra, whose name merely starts with it.
		sum.mustOutcomeIn(t, s.pkg("tier3"), "TestGamma", "pass")
		sum.mustOutcomeIn(t, s.pkg("twin"), "TestGamma", "pass")
		if len(sum.Outcomes) != 2 {
			t.Errorf("naming TestGamma selected %d tests: %+v; want exactly the two named TestGamma", len(sum.Outcomes), sum.Outcomes)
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
		sum.mustOutcomeIn(t, s.pkg("tier3"), "TestGamma", "pass")
		sum.mustOutcomeIn(t, s.pkg("tier3"), "TestGammaExtra", "pass")
		sum.mustOutcomeIn(t, s.pkg("a"), "TestAlpha", "pass")
		if !sum.Scope.Full || len(sum.OutOfScope) != 0 {
			t.Errorf("--full: scope.full = %v, out_of_scope = %+v; want full and nothing out of scope", sum.Scope.Full, sum.OutOfScope)
		}
	})
}

// Intent:「结局把 `go test -json` 的事件对成测试标准的三种结局」, test standard 5.3
// 「点了名却被排除的不在此列，算没处理完」.
// Oracle: TestOnlyOnWindows exists only in a windows-tagged file; naming it
// on this system selects it, it cannot run, nothing else is selected — so
// it is unprocessed and the run exits with a registered failure code.
//
//mingos:tier 2
func TestNamingAPlatformExcludedTestRecordsItUnprocessed(t *testing.T) {
	t.Parallel()
	s := newSample(t, "green", nil)
	r := runEntry(t, runSpec{dir: s.dir, args: []string{"TestOnlyOnWindows"}})
	assertRegisteredFailure(t, r)
	r.summary(t).mustOutcomeIn(t, s.pkg("plat"), "TestOnlyOnWindows", "unprocessed")
}

// Intent:「开跑了没有终态事件、包又失败的记处理完、结论不好；没开跑的记没处理完」; test
// standard 5.3「崩了——处理完，结论不好」「跳过的静默消失」.
// Oracle: in the crash sample every test of package c panics if it is the
// first to run, so whatever the order exactly one starts (and crashes) and
// three never start; Go prints no event at all for those three. Package
// exiter's only test calls os.Exit(3): it has a run event and no terminal
// event, and its package fails — processed, bad (and no timeout involved).
// Package fine is unaffected.
//
//mingos:tier 2
func TestCrashRecordsTheCrashedTestFailedAndTheNeverStartedUnprocessed(t *testing.T) {
	t.Parallel()
	s := newSample(t, "crash", nil)
	r := runEntry(t, runSpec{dir: s.dir})
	if r.exitCode != 1 || r.signaled {
		t.Errorf("exit %d (signaled %v); want 1", r.exitCode, r.signaled)
	}
	sum := r.summary(t)
	got := map[string]int{}
	for _, name := range []string{"TestC1", "TestC2", "TestC3", "TestC4"} {
		o, ok := sum.findIn(s.pkg("c"), name)
		if !ok {
			t.Errorf("c.%s vanished from the outcomes; every selected test needs one", name)
			continue
		}
		got[o.Outcome]++
	}
	if got["fail"] != 1 || got["unprocessed"] != 3 {
		t.Errorf("package c outcomes %v; want exactly 1 fail (the crash) and 3 unprocessed (never started)", got)
	}
	sum.mustOutcomeIn(t, s.pkg("fine"), "TestStillFine", "pass")
	if o := sum.mustOutcomeIn(t, s.pkg("exiter"), "TestExits", "fail"); o.Reason == "timeout" {
		t.Errorf("exiter.TestExits ended the process itself; reason %q must not claim a timeout", o.Reason)
	}
	if sum.Counts.Selected != 6 {
		t.Errorf("counts.selected = %d; want 6", sum.Counts.Selected)
	}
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

// Intent: readings carry the commit (「测试入口自己读 git 取提交号进读数」) and
// the content fingerprint, and every later ticket runs the entry inside a
// linked git worktree (where .git is a file, not a directory).
// Oracle: git itself — `git rev-parse HEAD` in the linked worktree; the same
// committed content checked out in the main tree gives the same fingerprint.
//
//mingos:tier 2
func TestReadingsAreRightInALinkedWorktree(t *testing.T) {
	t.Parallel()
	s := newSample(t, "green", nil)
	wt := filepath.Join(t.TempDir(), "linked")
	s.git(t, "worktree", "add", "-q", "-b", "linked", wt)
	if fi, err := os.Lstat(filepath.Join(wt, ".git")); err != nil || fi.IsDir() {
		t.Fatalf("precondition: %s/.git should be a file in a linked worktree (%v)", wt, err)
	}
	main := runEntry(t, runSpec{dir: s.dir}).summary(t)
	r := runEntry(t, runSpec{dir: wt})
	if r.exitCode != 0 {
		t.Fatalf("in a linked worktree: exit %d; want 0\n%s", r.exitCode, r.terminal)
	}
	sum := r.summary(t)
	if head := s.git(t, "-C", wt, "rev-parse", "HEAD"); sum.Commit != head {
		t.Errorf("commit in the linked worktree = %q; want %q", sum.Commit, head)
	}
	if sum.Fingerprint == "" || sum.Fingerprint != main.Fingerprint {
		t.Errorf("fingerprint in the linked worktree = %q, in the main tree = %q; same content, want equal and non-empty", sum.Fingerprint, main.Fingerprint)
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

// Intent:「用例顺序随机、带种子」——「读数里带种子；用同一个种子重放，顺序相同」 (test
// standard 3.6: a replay runs serially); also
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
	// Test standard 3.6「重放用同一个种子、串行跑」.
	if sum2.Parallelism != 1 {
		t.Errorf("replay with --seed reports parallelism %d; a replay runs serially (1)", sum2.Parallelism)
	}
	if got := rawString(sum2.Seed); got != seed {
		t.Errorf("replay reports seed %q; want %q", got, seed)
	}

	_, again := runOrder()
	if rawString(again.Seed) == seed {
		t.Errorf("two default runs both used seed %s; without --seed each run picks a new one", seed)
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

// Intent:「把测试跑完，告诉他通过几条、失败几条」and「故意弄坏一条测试再跑，它报红」;
// test standard 5.3「选中的每条用例都要有结局」. Added after code review r1
// (Example and Fuzz were never run nor listed, a failing one exited 0).
// Oracle: plain go test on the forms sample — Example_ok passes, Example_wrong
// fails (output mismatch), FuzzSeed fails on its seed corpus, TestPlain
// passes. Examples and fuzz tests are top-level tests like TestXxx.
//
//mingos:tier 2
func TestExamplesAndFuzzSeedsAreRunAndReported(t *testing.T) {
	t.Parallel()
	s := newSample(t, "forms", nil)
	r := runEntry(t, runSpec{dir: s.dir})
	if r.exitCode != 1 || r.signaled {
		t.Errorf("exit %d (signaled %v); want 1 — a failing example and a failing fuzz seed", r.exitCode, r.signaled)
	}
	sum := r.summary(t)
	sum.mustOutcome(t, "TestPlain", "pass")
	sum.mustOutcome(t, "Example_ok", "pass")
	sum.mustOutcome(t, "Example_wrong", "fail")
	sum.mustOutcome(t, "FuzzSeed", "fail")
	// Example_noOutput has no output comment: go test never runs it.
	if o, ok := sum.find("Example_noOutput"); ok {
		t.Errorf("Example_noOutput (never run by go test) got an outcome: %+v", o)
	}
}

// Intent:「故意弄坏一条测试再跑，它报红…退出时不报成功」and「时限落在包上…写明是超时」;
// dev standard 3.2「失败绝不退 0」. Added after code review r1 (a package
// whose tests all pass but which itself fails was reported green, exit 0).
// Oracle: plain go test on the pkgfail sample — package leak's TestMain runs
// every test (all pass) and then exits 1 (go test: FAIL); package stuck's
// TestMain hangs after its tests pass and is collected at the 3s limit;
// package fine is fine. Units are top-level tests ([裁] 19:38 ⑤), so the
// package's failure lands on its tests: a test whose test process went on
// to fail is not a clean pass — processed, bad — and the one stopped at its
// package's limit says timeout.
//
//mingos:tier 3
func TestPackageFailingAfterItsTestsPassedIsNotReportedGreen(t *testing.T) {
	t.Parallel()
	s := newSample(t, "pkgfail", nil)
	r := runEntry(t, runSpec{dir: s.dir, args: []string{"--timeout", "3s"}})
	if r.exitCode != 1 || r.signaled {
		t.Errorf("exit %d (signaled %v); want 1 — go test itself reports two packages as FAIL", r.exitCode, r.signaled)
	}
	sum := r.summary(t)
	sum.mustOutcomeIn(t, s.pkg("fine"), "TestReallyFine", "pass")
	sum.mustOutcomeIn(t, s.pkg("leak"), "TestLeakyButPasses", "fail")
	if o := sum.mustOutcomeIn(t, s.pkg("stuck"), "TestStuckButPasses", "fail"); o.Reason != "timeout" {
		t.Errorf("stuck.TestStuckButPasses reason = %q; its package was stopped at the limit, want \"timeout\"", o.Reason)
	}
}

// Intent:「编不过的包，静态列得出的用例逐个记没处理完」; dev standard 1.3: one unit
// not processed does not take the others down. Added after code review r1
// (a syntax error in one test file refused the whole run).
// Oracle: the syntax sample — package ok compiles and its test passes;
// package broken has a test file with a syntax error. Only part processed →
// exit 1; ok's test passes; the broken package is named.
//
//mingos:tier 2
func TestSyntaxErrorInOnePackageDoesNotStopTheOthers(t *testing.T) {
	t.Parallel()
	broken := "package broken\n\nimport \"testing\"\n\nfunc TestHalfWritten(t *testing.T) {\n\tif true {\n}\n"
	s := newSample(t, "syntax", map[string]string{"broken/broken_test.go": broken})
	r := runEntry(t, runSpec{dir: s.dir})
	if r.exitCode != 1 || r.signaled {
		t.Errorf("exit %d (signaled %v); want 1 — one package ran, one could not", r.exitCode, r.signaled)
	}
	sum := r.summary(t)
	sum.mustOutcomeIn(t, s.pkg("ok"), "TestStillRuns", "pass")
	if !strings.Contains(string(r.terminal), s.pkg("broken")) && !strings.Contains(string(r.terminal), "broken_test.go") {
		t.Errorf("summary names neither the broken package nor its file:\n%s", r.terminal)
	}
	// What cannot compile is not processed — never a processed-bad fail.
	unprocessed := 0
	for _, o := range sum.Outcomes {
		if o.Package != s.pkg("broken") {
			continue
		}
		switch o.Outcome {
		case "unprocessed":
			unprocessed++
		default:
			t.Errorf("broken package unit %+v; a package that cannot compile is unprocessed", o)
		}
	}
	if unprocessed == 0 {
		t.Errorf("no unprocessed unit for %s; outcomes: %+v", s.pkg("broken"), sum.Outcomes)
	}
}

// Intent:「默认只选一、二档」. Added after code review r1 (an unanchored
// per-package name filter ran a tier-3 test whose name starts with a tier-1
// test's name in the same package, and nothing noticed).
// Oracle: in the prefix sample, tier-3 TestGammaSlow leaves a marker file if
// it ever runs; a default run selects only TestGamma.
//
//mingos:tier 2
func TestDefaultRunDoesNotRunATierThreeTestSharingANamePrefix(t *testing.T) {
	t.Parallel()
	marker := filepath.Join(t.TempDir(), "ran")
	s := newSample(t, "prefix", map[string]string{"p/zz_gen_test.go": genConst("p", "marker", marker)})
	r := runEntry(t, runSpec{dir: s.dir})
	if r.exitCode != 0 || r.signaled {
		t.Errorf("exit %d (signaled %v); want 0", r.exitCode, r.signaled)
	}
	sum := r.summary(t)
	sum.mustOutcome(t, "TestGamma", "pass")
	if len(sum.Outcomes) != 1 {
		t.Errorf("default run selected %+v; want only TestGamma", sum.Outcomes)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Errorf("tier-3 TestGammaSlow ran in a default run")
	}

	// Positive control in the same test: named, TestGammaSlow does run and
	// does leave its marker, so the absence above means something.
	named := runEntry(t, runSpec{dir: s.dir, args: []string{"TestGammaSlow"}})
	named.summary(t).mustOutcome(t, "TestGammaSlow", "fail")
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("named TestGammaSlow left no marker (%v); the marker is not a working witness", err)
	}
}

// Test standard 3.6「重放用同一个种子、串行跑」, behind the intent's「用例顺序随机、
// 带种子…用同一个种子重放」. Oracle: the parallel sample's six t.Parallel
// tests (two packages) record how many tests were running at once. Without
// --seed and with parallelism above 1, some overlap must show (control: the
// detector works); with --seed nothing may overlap, within or across
// packages, and the reading says 1.
//
//mingos:tier 3
func TestSeedReplayReallyRunsSerially(t *testing.T) {
	t.Parallel()
	running, seen := t.TempDir(), t.TempDir()
	gen := map[string]string{}
	for _, p := range []string{"x", "y"} {
		gen[p+"/zz_gen_test.go"] = genConst(p, "runningDir", running, "seenDir", seen)
	}
	s := newSample(t, "parallel", gen)
	maxSeen := func() int {
		entries, err := os.ReadDir(seen)
		if err != nil || len(entries) != 6 {
			t.Fatalf("concurrency records: %d (%v); want 6", len(entries), err)
		}
		m := 0
		for _, e := range entries {
			data, _ := os.ReadFile(filepath.Join(seen, e.Name()))
			n, _ := strconv.Atoi(string(data))
			m = max(m, n)
			_ = os.Remove(filepath.Join(seen, e.Name()))
		}
		return m
	}

	free := runEntry(t, runSpec{dir: s.dir})
	if free.exitCode != 0 {
		t.Fatalf("default run: exit %d\n%s", free.exitCode, free.terminal)
	}
	if p := free.summary(t).Parallelism; p > 1 {
		if m := maxSeen(); m < 2 {
			t.Fatalf("control: parallelism %d but at most %d test running at once; the detector sees nothing", p, m)
		}
	} else {
		maxSeen()
	}

	replay := runEntry(t, runSpec{dir: s.dir, args: []string{"--seed", "5"}})
	if replay.exitCode != 0 {
		t.Fatalf("--seed 5: exit %d\n%s", replay.exitCode, replay.terminal)
	}
	if m := maxSeen(); m != 1 {
		t.Errorf("--seed replay had up to %d tests running at once; a replay runs serially", m)
	}
	if p := replay.summary(t).Parallelism; p != 1 {
		t.Errorf("--seed replay reports parallelism %d; want 1", p)
	}
}
