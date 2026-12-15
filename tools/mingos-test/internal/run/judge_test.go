package run_test

// Tests of the block that judges each test's outcome from go test's events,
// at its owner, in process: the events are fed to run.Judge line by line,
// no process is started (intent 怎么做「判结局那一块（internal/run）照事故现场的好
// 设计重写：失败一到即定，通过与跳过等包结束；测试写在 internal/run 里进程内测，不再起完整
// 进程」).
//
// The event lines are go test -json output recorded from Go 1.27.4 on a
// throw-away module (packages p, q and b below; recorded 2026-12-15), with
// only the Time and Elapsed values evened out: they are not judged
// (test standard 1.4「样本取自或镜像真实形态」). Lines for a test that never
// ended (it was running when its process died or the run stopped) are the
// recorded lines cut where the process ended.

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
	"github.com/mingosx/mingos/tools/mingos-test/internal/discover"
	"github.com/mingosx/mingos/tools/mingos-test/internal/report"
	"github.com/mingosx/mingos/tools/mingos-test/internal/run"
)

func TestMain(m *testing.M) { testseal.Main(m) }

const (
	pkgP = "example.invalid/ev/p" // TestPass, TestFail, TestSkip, TestSub (a subtest skips); the package fails
	pkgQ = "example.invalid/ev/q" // TestOK passes, then TestMain exits 1
	pkgB = "example.invalid/ev/b" // does not compile
	pkgR = "example.invalid/ev/r" // TestHang runs until the time limit kills the package
	pkgS = "example.invalid/ev/s" // TestCrash runs, then the process dies
)

// judgeEvent renders one go test -json line the way go writes it.
func judgeEvent(fields string) string {
	return `{"Time":"2026-12-15T04:00:00.000000+08:00",` + fields + "}"
}

func judgeRun(pkg, test string) []string {
	return []string{
		judgeEvent(fmt.Sprintf(`"Action":"run","Package":%q,"Test":%q`, pkg, test)),
		judgeEvent(fmt.Sprintf(`"Action":"output","Package":%q,"Test":%q,"Output":"=== RUN   %s\n","OutputType":"frame"`, pkg, test, test)),
	}
}

func judgeEnd(pkg, test, action string) []string {
	word := map[string]string{"pass": "PASS", "fail": "FAIL", "skip": "SKIP"}[action]
	return []string{
		judgeEvent(fmt.Sprintf(`"Action":"output","Package":%q,"Test":%q,"Output":"--- %s: %s (0.00s)\n","OutputType":"frame"`, pkg, test, word, test)),
		judgeEvent(fmt.Sprintf(`"Action":%q,"Package":%q,"Test":%q,"Elapsed":0`, action, pkg, test)),
	}
}

func judgePkgStart(pkg string) []string {
	return []string{judgeEvent(fmt.Sprintf(`"Action":"start","Package":%q`, pkg))}
}

func judgePkgEnd(pkg, action string) []string {
	word := map[string]string{"pass": "ok  ", "fail": "FAIL"}[action]
	return []string{
		judgeEvent(fmt.Sprintf(`"Action":"output","Package":%q,"Output":"%s\t%s\t0.100s\n","OutputType":"frame"`, pkg, word, pkg)),
		judgeEvent(fmt.Sprintf(`"Action":%q,"Package":%q,"Elapsed":0`, action, pkg)),
	}
}

// The recorded stream of package p: TestPass passes, TestFail fails,
// TestSkip skips itself, TestSub passes while its subtest skips.
func judgeStreamP() []string {
	var l []string
	l = append(l, judgePkgStart(pkgP)...)
	l = append(l, judgeRun(pkgP, "TestPass")...)
	l = append(l, judgeEnd(pkgP, "TestPass", "pass")...)
	l = append(l, judgeRun(pkgP, "TestFail")...)
	l = append(l, judgeEvent(`"Action":"output","Package":"example.invalid/ev/p","Test":"TestFail","Output":"    p_test.go:4: broken\n","OutputType":"error"`))
	l = append(l, judgeEnd(pkgP, "TestFail", "fail")...)
	l = append(l, judgeRun(pkgP, "TestSkip")...)
	l = append(l, judgeEvent(`"Action":"output","Package":"example.invalid/ev/p","Test":"TestSkip","Output":"    p_test.go:5: not here\n"`))
	l = append(l, judgeEnd(pkgP, "TestSkip", "skip")...)
	l = append(l, judgeRun(pkgP, "TestSub")...)
	l = append(l, judgeRun(pkgP, "TestSub/s")...)
	l = append(l, judgeEvent(`"Action":"output","Package":"example.invalid/ev/p","Test":"TestSub/s","Output":"    p_test.go:6: x\n"`))
	l = append(l, judgeEnd(pkgP, "TestSub/s", "skip")...)
	l = append(l, judgeEnd(pkgP, "TestSub", "pass")...)
	l = append(l, judgePkgEnd(pkgP, "fail")...)
	return l
}

// Package b as go reports a compile failure of its test binary.
func judgeStreamB() []string {
	return []string{
		`{"ImportPath":"example.invalid/ev/b [example.invalid/ev/b.test]","Action":"build-output","Output":"# example.invalid/ev/b [example.invalid/ev/b.test]\n"}`,
		`{"ImportPath":"example.invalid/ev/b [example.invalid/ev/b.test]","Action":"build-output","Output":"b/b_test.go:3:28: undefined: undefined\n"}`,
		`{"ImportPath":"example.invalid/ev/b [example.invalid/ev/b.test]","Action":"build-fail"}`,
		judgeEvent(`"Action":"start","Package":"example.invalid/ev/b"`),
		judgeEvent(`"Action":"output","Package":"example.invalid/ev/b","Output":"FAIL\texample.invalid/ev/b [build failed]\n","OutputType":"frame"`),
		judgeEvent(`"Action":"fail","Package":"example.invalid/ev/b","Elapsed":0,"FailedBuild":"example.invalid/ev/b [example.invalid/ev/b.test]"`),
	}
}

func judgeTests(pkg string, names ...string) []discover.Test {
	var ts []discover.Test
	for _, n := range names {
		ts = append(ts, discover.Test{Package: pkg, Name: n, Tier: 1})
	}
	return ts
}

func judgeFeed(j *run.Judge, lines ...[]string) {
	for _, ls := range lines {
		for _, l := range ls {
			j.Event([]byte(l + "\n"))
		}
	}
}

func judgeOutcome(t *testing.T, outs []run.Outcome, pkg, test string) run.Outcome {
	t.Helper()
	for _, o := range outs {
		if o.Package == pkg && o.Test == test {
			return o
		}
	}
	t.Fatalf("no outcome for %s.%s among %+v", pkg, test, outs)
	return run.Outcome{}
}

// judgeExit is the run's exit code for these outcomes, as the summary
// computes it (report.Summary.Count, the one place that maps outcomes onto
// the exit code).
func judgeExit(outs []run.Outcome) int {
	s := report.Summary{Outcomes: outs}
	return s.Count()
}

// Intent 测什么「Go 已报失败的测试……该退 1」:「在 `internal/run` 里进程内喂事件：一条测试已报
// 失败后收到停下或断管，整趟退 1、那一条记失败；没开跑的记没处理完；有失败时不退 0、不退 3」;
// 他要什么「停下或断管时 Go 已报失败的测试现在记没处理完、整趟退 3，该退 1」.
// Oracle: test standard 5.3 — a test go test reported as failed is processed
// with a bad conclusion, whatever happens to its package afterwards; a test
// whose package never ended has no final pass; exit 1 when something is
// processed and bad (dev standard 3.2). A stop and a reader that went away
// both reach the judge as Stop (the run stops at a safe point either way).
// Each row is a stop arriving at a different moment; TestRunning had
// started and not ended, TestNever never started.
func TestFailureReportedBeforeAStopStaysAFailureAndTheRunExitsOne(t *testing.T) {
	selected := judgeTests(pkgP, "TestFail", "TestRunning", "TestNever")
	failed := slices.Concat(judgePkgStart(pkgP), judgeRun(pkgP, "TestFail"),
		[]string{judgeEvent(`"Action":"output","Package":"example.invalid/ev/p","Test":"TestFail","Output":"    p_test.go:4: broken\n","OutputType":"error"`)},
		judgeEnd(pkgP, "TestFail", "fail"), judgeRun(pkgP, "TestRunning"))
	rows := []struct {
		name  string
		after []string // events go still reports after the stop
	}{
		{"stop, then go ends without reporting the package", nil},
		// When go is asked to end, the package it was running is reported
		// failed: that end says nothing about TestRunning.
		{"stop, then go reports the package failed", judgePkgEnd(pkgP, "fail")},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			j := run.NewJudge(selected)
			judgeFeed(j, failed)
			j.Stop()
			judgeFeed(j, r.after)
			outs := j.Outcomes()
			if len(outs) != len(selected) {
				t.Fatalf("%d outcomes %+v; want one per selected test (%d)", len(outs), outs, len(selected))
			}
			if o := judgeOutcome(t, outs, pkgP, "TestFail"); o.Outcome != run.Fail || o.Reason != run.ReasonFailed {
				t.Errorf("TestFail, reported failed before the stop: %s/%s; want fail/failed", o.Outcome, o.Reason)
			}
			if o := judgeOutcome(t, outs, pkgP, "TestRunning"); o.Outcome != run.Unprocessed || o.Reason != run.ReasonStopped {
				t.Errorf("TestRunning, started and cut by the stop: %s/%s; want unprocessed/stopped", o.Outcome, o.Reason)
			}
			if o := judgeOutcome(t, outs, pkgP, "TestNever"); o.Outcome != run.Unprocessed {
				t.Errorf("TestNever, never started: %s/%s; want unprocessed", o.Outcome, o.Reason)
			}
			if code := judgeExit(outs); code != 1 {
				t.Errorf("exit %d for %+v; want 1 (a failure is processed: not 0, and not 3)", code, outs)
			}
		})
	}
}

// Intent 怎么做「失败一到即定，通过与跳过等包结束」. Oracle: the two halves of the
// rule, each against its wrong twin. A pass reported before the stop is not
// final (the process could still fail after it, test standard 5.3 and the
// incident in the previous intent: r3, a pass of a package that had not
// ended was taken as final and the run exited 0); so with nothing else
// processed the run exits 3. A failure is final at once: the progress
// stream says so the moment it arrives, before its package ends.
func TestAPassIsFinalOnlyWhenItsPackageEndsAndAFailureAtOnce(t *testing.T) {
	t.Run("a pass whose package has not ended is not final", func(t *testing.T) {
		j := run.NewJudge(judgeTests(pkgP, "TestPass", "TestRunning"))
		judgeFeed(j, judgePkgStart(pkgP), judgeRun(pkgP, "TestPass"), judgeEnd(pkgP, "TestPass", "pass"), judgeRun(pkgP, "TestRunning"))
		j.Stop()
		outs := j.Outcomes()
		if o := judgeOutcome(t, outs, pkgP, "TestPass"); o.Outcome != run.Unprocessed || o.Reason != run.ReasonStopped {
			t.Errorf("TestPass, passed in a package the stop cut off: %s/%s; want unprocessed/stopped", o.Outcome, o.Reason)
		}
		if code := judgeExit(outs); code != 3 {
			t.Errorf("exit %d; want 3 (nothing processed)", code)
		}
	})
	t.Run("a pass of a package that ended before the stop stays a pass", func(t *testing.T) {
		j := run.NewJudge(slices.Concat(judgeTests(pkgQ, "TestOK"), judgeTests(pkgS, "TestLong")))
		judgeFeed(j, judgePkgStart(pkgQ), judgeRun(pkgQ, "TestOK"), judgeEnd(pkgQ, "TestOK", "pass"), judgePkgEnd(pkgQ, "pass"),
			judgePkgStart(pkgS), judgeRun(pkgS, "TestLong"))
		j.Stop()
		outs := j.Outcomes()
		if o := judgeOutcome(t, outs, pkgQ, "TestOK"); o.Outcome != run.Pass {
			t.Errorf("TestOK, its package ended passing before the stop: %s/%s; want pass", o.Outcome, o.Reason)
		}
		if o := judgeOutcome(t, outs, pkgS, "TestLong"); o.Outcome != run.Unprocessed {
			t.Errorf("TestLong, cut by the stop: %s/%s; want unprocessed", o.Outcome, o.Reason)
		}
		if code := judgeExit(outs); code != 1 {
			t.Errorf("exit %d; want 1 (only part processed)", code)
		}
	})
	t.Run("a failure is decided the moment it arrives", func(t *testing.T) {
		j := run.NewJudge(judgeTests(pkgP, "TestFail", "TestRunning"))
		var decided []run.Progress
		j.Progress = func(p run.Progress) {
			if p.Stage == run.StageDecided {
				decided = append(decided, p)
			}
		}
		judgeFeed(j, judgePkgStart(pkgP), judgeRun(pkgP, "TestFail"), judgeEnd(pkgP, "TestFail", "fail"))
		if len(decided) != 1 || decided[0].Test != "TestFail" || decided[0].Outcome.Outcome != run.Fail {
			t.Fatalf("decided progress after TestFail's fail event, before its package ended: %+v; want exactly one: TestFail fail", decided)
		}
		// Control in the same stream: a pass is not decided before its
		// package ends.
		judgeFeed(j, judgeRun(pkgP, "TestRunning"), judgeEnd(pkgP, "TestRunning", "pass"))
		if len(decided) != 1 {
			t.Errorf("a pass was decided before its package ended: %+v", decided)
		}
		judgeFeed(j, judgePkgEnd(pkgP, "fail"))
		got := map[string]string{}
		for _, p := range decided {
			got[p.Test] = p.Outcome.Outcome
		}
		if len(decided) != 2 || got["TestRunning"] != run.Pass || got["TestFail"] != run.Fail {
			t.Errorf("decided progress after the package ended: %+v; want TestFail fail once and TestRunning pass once", decided)
		}
	})
}

// Intent 怎么做「判结局那一块……重写」: the rewrite keeps every ending the
// previous intent registered (test standard 5.3 three outcomes, intent of
// 2026-12-14 [裁] 19:52 and 21:02 for subtest skips and a package that
// fails after its tests). Oracle: the reasons in run's contract, one row per
// way a package's run can end, each fed as go reports it, no stop.
func TestJudgeGivesEveryEndingOfAPackageItsOutcome(t *testing.T) {
	selected := slices.Concat(
		judgeTests(pkgP, "TestPass", "TestFail", "TestSkip", "TestSub", "TestNotRun"),
		judgeTests(pkgQ, "TestOK"),
		judgeTests(pkgB, "TestX"),
		judgeTests(pkgR, "TestHang"),
		judgeTests(pkgS, "TestCrash"),
		judgeTests("example.invalid/ev/never", "TestUnreported"),
	)
	j := run.NewJudge(selected)
	j.TimedOut = func(importPath string) bool { return importPath == pkgR }
	judgeFeed(j,
		judgeStreamP(),
		judgePkgStart(pkgQ), judgeRun(pkgQ, "TestOK"), judgeEnd(pkgQ, "TestOK", "pass"),
		[]string{judgeEvent(`"Action":"output","Package":"example.invalid/ev/q","Output":"PASS\n","OutputType":"frame"`)},
		judgePkgEnd(pkgQ, "fail"),
		judgeStreamB(),
		judgePkgStart(pkgR), judgeRun(pkgR, "TestHang"), judgePkgEnd(pkgR, "fail"),
		judgePkgStart(pkgS), judgeRun(pkgS, "TestCrash"),
		[]string{judgeEvent(`"Action":"output","Package":"example.invalid/ev/s","Test":"TestCrash","Output":"panic: boom\n"`)},
		judgePkgEnd(pkgS, "fail"),
	)
	outs := j.Outcomes()
	want := []struct{ pkg, test, outcome, reason string }{
		{pkgP, "TestPass", run.Pass, ""},
		{pkgP, "TestFail", run.Fail, run.ReasonFailed},
		{pkgP, "TestSkip", run.Unprocessed, run.ReasonSkipped},
		{pkgP, "TestSub", run.Unprocessed, run.ReasonSubtestSkipped},
		{pkgP, "TestNotRun", run.Unprocessed, run.ReasonNotStarted},
		{pkgQ, "TestOK", run.Fail, run.ReasonPackageFailed},
		{pkgB, "TestX", run.Unprocessed, run.ReasonBuildFailed},
		{pkgR, "TestHang", run.Fail, run.ReasonTimeout},
		{pkgS, "TestCrash", run.Fail, run.ReasonProcessEnded},
		{"example.invalid/ev/never", "TestUnreported", run.Unprocessed, ""},
	}
	if len(outs) != len(want) {
		t.Errorf("%d outcomes; want %d, one per selected test: %+v", len(outs), len(want), outs)
	}
	for _, w := range want {
		o := judgeOutcome(t, outs, w.pkg, w.test)
		if o.Outcome != w.outcome || (w.reason != "" && o.Reason != w.reason) {
			t.Errorf("%s.%s: %s/%s; want %s/%s", w.pkg, w.test, o.Outcome, o.Reason, w.outcome, w.reason)
		}
	}
	// A failing test carries what it printed, so the reader sees why.
	if o := judgeOutcome(t, outs, pkgP, "TestFail"); !strings.Contains(o.Output, "broken") {
		t.Errorf("TestFail output %q; want its own output (the line holding \"broken\")", o.Output)
	}
	if !slices.IsSortedFunc(outs, func(a, b run.Outcome) int {
		if c := strings.Compare(a.Package, b.Package); c != 0 {
			return c
		}
		return strings.Compare(a.Test, b.Test)
	}) {
		t.Errorf("outcomes not sorted by package, then test: %+v", outs)
	}
}

// Review r1 M2: go runs several test binaries at once (-p), and their
// events come interleaved — recorded from Go 1.27.4 with -p=4 over p, q
// and b: all three packages start, then their tests' lines alternate. A
// judge that keeps "the current package" passes the package-by-package
// streams above and judges these wrong. Oracle: the same rules as above
// (test standard 5.3; intent 怎么做「失败一到即定，通过与跳过等包结束」), applied per
// package whatever the order of the lines; one row stops while both
// packages are still open.
func TestJudgeKeepsInterleavedPackagesApart(t *testing.T) {
	selected := slices.Concat(judgeTests(pkgP, "TestFail", "TestLater"), judgeTests(pkgQ, "TestOK"))
	interleaved := slices.Concat(
		judgePkgStart(pkgP), judgePkgStart(pkgQ),
		judgeRun(pkgQ, "TestOK"), judgeRun(pkgP, "TestFail"),
		judgeEnd(pkgP, "TestFail", "fail"), judgeEnd(pkgQ, "TestOK", "pass"),
		judgeRun(pkgP, "TestLater"),
	)
	t.Run("stopped while both packages are open", func(t *testing.T) {
		j := run.NewJudge(selected)
		judgeFeed(j, interleaved)
		j.Stop()
		outs := j.Outcomes()
		want := map[string][2]string{
			"TestFail":  {run.Fail, run.ReasonFailed},
			"TestLater": {run.Unprocessed, run.ReasonStopped},
			"TestOK":    {run.Unprocessed, run.ReasonStopped},
		}
		for _, o := range outs {
			if w := want[o.Test]; o.Outcome != w[0] || o.Reason != w[1] {
				t.Errorf("%s.%s: %s/%s; want %s/%s", o.Package, o.Test, o.Outcome, o.Reason, w[0], w[1])
			}
		}
		if len(outs) != 3 {
			t.Errorf("%d outcomes %+v; want 3", len(outs), outs)
		}
		if code := judgeExit(outs); code != 1 {
			t.Errorf("exit %d; want 1", code)
		}
	})
	t.Run("q ends passing while p still runs, then p ends failing", func(t *testing.T) {
		j := run.NewJudge(selected)
		judgeFeed(j, interleaved, judgePkgEnd(pkgQ, "pass"), judgeEnd(pkgP, "TestLater", "pass"), judgePkgEnd(pkgP, "fail"))
		outs := j.Outcomes()
		want := map[string]string{"TestFail": run.Fail, "TestLater": run.Pass, "TestOK": run.Pass}
		for _, o := range outs {
			if o.Outcome != want[o.Test] {
				t.Errorf("%s.%s: %s/%s; want %s", o.Package, o.Test, o.Outcome, o.Reason, want[o.Test])
			}
		}
		if len(outs) != 3 {
			t.Errorf("%d outcomes %+v; want 3", len(outs), outs)
		}
	})
}
