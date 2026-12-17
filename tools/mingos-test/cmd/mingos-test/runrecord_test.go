//go:build unix

package main

// Command-boundary tests of a plain run that stands on its record (intent
// 2026-12-17「「跑」也认账：同一份已提交的内容绿过一次就不重跑」): a plain run
// (`mingos-test`, no verdict) of a clean checkout whose every selected test
// passed leaves a record below the cache base, and the same run again — the
// same tree, module, entry program, go settings, whitelisted values, word
// list and tier scope — starts no test and reports the run it stands on.
//
// Each test starts the real entry against the runrecord sample committed
// into a throw-away repository and made self-contained (rrSample): the part
// of this module its TestMain needs is committed inside the sample, and
// go.mod's replace leads there, so everything go builds is in the commit.
// The cache base is the test's own temporary directory (XDG_CACHE_HOME;
// intent:「测试自己用临时目录当缓存基准」). A go in front of the real one logs
// every go call (verdictGoShim), and the sample's TestLeavesAMark appends a
// line to a file outside the sample each time it runs: "no test started" is
// read off both — no go test call, no new mark — not off the time it took.
//
// Contract this file reads, fixed by the tester:
//   - run records live below <cache base>/mingos/test as regular files,
//     beside the verdict's pass records; one is a JSON object with
//     min_reader_version and min_writer_version (integers, at least 1), key
//     (a string) and written (RFC 3339) — the pass record's envelope;
//   - their format is "mingos-test.run-record": listed in help's formats with
//     the version its records carry as min_writer_version, and described in
//     tools/mingos-test/internal/record/FORMAT.md;
//   - a plain run's summary carries an object "run_record" when the run
//     looked its record up: reused (bool), true when a record was recognised
//     and no test ran; on reuse, run_id (the start line's run_id of the run
//     that wrote the record) and record_written (RFC 3339, when it was
//     written); rerun_reason — "", "expired", "broken" or "too_new", the
//     verdict's values — when a record of the key was there and was not
//     recognised. A run that does not look its record up leaves the object
//     out or says reused false;
//   - a reused run's counts, (package, test, outcome) list, switched_off,
//     scope, platform_excluded, out_of_scope and seed are those of the run
//     behind the record.
//
// What the tree settled for「盘上有而提交里没有、又会被 go 编进去或被测试读到的东西……由树照
// 「宁多勿漏」定」— pinned here on the side a caller sees, how is the
// developer's:
//   - an ignored file in the working tree counts by its path and its
//     content: one that turns up, goes or changes after the record was made
//     keeps the run from standing on it, one that stays as it was does not
//     (an ignored .DS_Store left alone does not stop the reuse; review r1
//     H2, M1);
//   - a change git status does not show is a change all the same: a tracked
//     file flagged assume-unchanged or skip-worktree, an untracked file
//     hidden by status.showUntrackedFiles=no (review r1 H1);
//   - a go.mod replace whose target, symlinks followed, lies outside the
//     repository's working tree, and a go.work found above the repository,
//     make the run run and record nothing
//     (「拿不准的情形一律照跑」);
//   - a variable that switches a test on is part of what the run stands on,
//     like the word list (「键宁多勿漏」): turned on or off, the record of
//     the other state does not stand.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/tools/mingos-test/internal/record"
)

// rrFormat is the run record's format name, as help reports it.
const rrFormat = "mingos-test.run-record"

// rrSwitchTest is a test behind a switch that fails once turned on.
const rrSwitchTest = "package r\n\nimport \"testing\"\n\n// TestBehindTheSwitch is off unless ZQV_RR_SWITCH is given; turned on it\n// fails, so a run standing on a record made while it was off would show a\n// green it does not have.\n//\n//mingos:switch ZQV_RR_SWITCH\nfunc TestBehindTheSwitch(t *testing.T) { t.Fatal(\"the switch is on and this test fails\") }\n"

// rrBrokenTest fails whenever it runs.
const rrBrokenTest = "package r\n\nimport \"testing\"\n\nfunc TestBroken(t *testing.T) { t.Fatal(\"deliberately broken\") }\n"

// rrSample copies the runrecord sample, plus gen, into a new repository with
// the file telling TestLeavesAMark where to leave its mark, and makes it
// self-contained (rrContain). It returns the sample and the mark file.
func rrSample(t *testing.T, gen map[string]string) (*sample, string) {
	t.Helper()
	mark := filepath.Join(t.TempDir(), "marks")
	all := map[string]string{"r/zz_mark_test.go": genConst("r", "markPath", mark)}
	for p, c := range gen {
		all[p] = c
	}
	s := newSample(t, "runrecord", all)
	rrContain(t, s)
	return s, mark
}

// rrContain commits into s a copy of what the samples' TestMain needs from
// this module — shared/testseal and shared/basedir, their non-test Go files,
// under zz_mingos/ with a go.mod of their own — and points go.mod's replace
// there, so nothing go builds for s lies outside its commit.
func rrContain(t *testing.T, s *sample) {
	t.Helper()
	root := projectRoot(t)
	for _, pkg := range []string{"shared/testseal", "shared/basedir"} {
		dir := filepath.Join(root, filepath.FromSlash(pkg))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			n := e.Name()
			if !e.Type().IsRegular() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, n))
			if err != nil {
				t.Fatal(err)
			}
			s.write(t, filepath.Join("zz_mingos", filepath.FromSlash(pkg), n), string(data))
		}
	}
	s.write(t, "zz_mingos/go.mod", "module "+moduleImportPath+"\n\ngo 1.27\n")
	s.write(t, "go.mod", fmt.Sprintf("module %s\n\ngo 1.27\n\nrequire %s v0.0.0\n\nreplace %s => ./zz_mingos\n",
		s.module, moduleImportPath, moduleImportPath))
	s.git(t, "add", "-A")
	s.git(t, "commit", "-q", "-m", "self-contained: the sealing module inside the repository")
}

// rrEnv is the environment a run here gets on top of the harness default:
// the cache base, PATH with the go shim first, and more name/value pairs.
func rrEnv(xdg, shim string, more ...string) map[string]string {
	env := map[string]string{"XDG_CACHE_HOME": xdg, "PATH": shim + ":" + childPath()}
	for i := 0; i+1 < len(more); i += 2 {
		env[more[i]] = more[i+1]
	}
	return env
}

// rrRun runs the entry with args (a plain run unless they say otherwise) in
// s and checks what it did to the cache base (rrCheckCache).
func rrRun(t *testing.T, s *sample, env map[string]string, wantWrite bool, what string, args ...string) *result {
	t.Helper()
	return rrRunBin(t, "", s, env, wantWrite, what, args...)
}

// rrRunBin is rrRun with another entry program than the harness's when bin
// is not empty.
func rrRunBin(t *testing.T, bin string, s *sample, env map[string]string, wantWrite bool, what string, args ...string) *result {
	t.Helper()
	xdg := env["XDG_CACHE_HOME"]
	if xdg == "" {
		t.Fatalf("%s: a run here always gets XDG_CACHE_HOME", what)
	}
	cacheBefore := snapshotTree(t, xdg)
	var r *result
	if bin == "" {
		r = runEntry(t, runSpec{dir: s.dir, args: args, env: env})
	} else {
		r = rrStartBin(t, bin, s, env, args)
	}
	rrCheckCache(t, xdg, cacheBefore, wantWrite, what)
	return r
}

// rrStartBin runs bin like runEntry runs the harness's entry.
func rrStartBin(t *testing.T, bin string, s *sample, env map[string]string, args []string) *result {
	t.Helper()
	home := t.TempDir()
	cmd, full := startEntry(t, runSpec{dir: s.dir, args: args, env: env}, home)
	cmd.Path, cmd.Args[0] = bin, bin
	before := snapshotTree(t, s.dir)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start entry: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(4 * time.Minute):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		t.Fatalf("entry %v did not finish within 4 minutes", cmd.Args)
	}
	r := &result{stdout: []byte(stdout.String()), stderr: []byte(stderr.String()), home: home}
	r.exitCode, r.signaled, r.signal = waitStatus(err, cmd)
	assertLeftNothing(t, full, home, s.dir, before)
	checkMachine(t, r)
	return r
}

// rrCheckCache: intent「全绿才记」「不认不记」and test standard 5.3「写入只限声明的产物」,
// 3.2「泄漏按单次运行的速率定罪」. A run that must not record leaves the cache
// base exactly as it was — directories, sizes, modes and modification times
// (so a recognised record is not rewritten either: its age counts from when
// it was written, test standard 5.2「按记录自己写下的时刻算」). A run that must
// record adds or changes exactly one regular file below mingos/test, may
// create the directories mingos and mingos/test, and changes nothing else.
func rrCheckCache(t *testing.T, xdg string, before map[string]string, wantWrite bool, what string) {
	t.Helper()
	after := snapshotTree(t, xdg)
	records := verdictRecordsDir(xdg)
	below := func(p string) bool { return strings.HasPrefix(p, records+string(filepath.Separator)) }
	var diff, written []string
	for p, v := range after {
		w, ok := before[p]
		switch {
		case ok && w == v:
		case wantWrite && !ok && v == "dir" && (p == filepath.Join(xdg, "mingos") || p == records):
		case wantWrite && below(p) && v != "dir":
			written = append(written, p)
		default:
			diff = append(diff, "added or changed "+p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			diff = append(diff, "removed "+p)
		}
	}
	if wantWrite && len(written) != 1 {
		slices.Sort(written)
		diff = append(diff, fmt.Sprintf("%d regular files added or changed below mingos/test, want exactly the one record: %v", len(written), written))
	}
	if len(diff) > 0 {
		slices.Sort(diff)
		t.Errorf("%s: the run (a record written wanted: %v) changed the cache base %s outside what it may: %v", what, wantWrite, xdg, diff)
	}
}

// rrRecordInfo is the summary's run_record object.
type rrRecordInfo struct {
	Reused        *bool   `json:"reused"`
	RunID         string  `json:"run_id"`
	RecordWritten string  `json:"record_written"`
	RerunReason   *string `json:"rerun_reason"`
}

// rrRecordOf reads the summary's run_record object; ok is false when there
// is none.
func rrRecordOf(t *testing.T, r *result) (rrRecordInfo, bool) {
	t.Helper()
	if r.termType != "summary" {
		t.Fatalf("terminal line is %q, want a summary (exit %d):\n%s", r.termType, r.exitCode, r.terminal)
	}
	var s struct {
		RunRecord *rrRecordInfo `json:"run_record"`
	}
	if err := json.Unmarshal(r.terminal, &s); err != nil {
		t.Fatalf("summary does not decode: %v\n%s", err, r.terminal)
	}
	if s.RunRecord == nil {
		return rrRecordInfo{}, false
	}
	if s.RunRecord.Reused == nil {
		t.Fatalf("run_record lacks reused:\n%s", r.terminal)
	}
	return *s.RunRecord, true
}

// rrReused says the summary claims the run stood on a record.
func rrReused(t *testing.T, r *result) bool {
	t.Helper()
	info, ok := rrRecordOf(t, r)
	return ok && *info.Reused
}

// rrRunID is the run_id of the run's start line.
func rrRunID(t *testing.T, r *result) string {
	t.Helper()
	if len(r.lines) < 2 {
		t.Fatalf("no start line:\n%s", r.stdout)
	}
	var id string
	_ = json.Unmarshal(r.lines[0]["run_id"], &id)
	return id
}

// rrMarks counts the marks TestLeavesAMark left in mark.
func rrMarks(t *testing.T, mark string) int {
	t.Helper()
	data, err := os.ReadFile(mark)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "\n")
}

// rrRan checks the run ran tests — the shim logged a go test call since
// calls, and the summary does not claim reuse — and returns the new count.
func rrRan(t *testing.T, r *result, log string, calls int, what string) int {
	t.Helper()
	n := verdictTestCalls(t, log)
	if n == calls {
		t.Errorf("%s: no go test call; want the tests run, not a record stood on", what)
	}
	if r.termType == "summary" && rrReused(t, r) {
		t.Errorf("%s: run_record says reused; want a real run\n%s", what, r.terminal)
	}
	return n
}

// rrStoodOn checks the run stood on a record: no go test call since calls,
// and run_record.reused true.
func rrStoodOn(t *testing.T, r *result, log string, calls int, what string) {
	t.Helper()
	if n := verdictTestCalls(t, log); n != calls {
		t.Errorf("%s: %d go test call(s); want none — the record stands for this run", what, n-calls)
	}
	if !rrReused(t, r) {
		t.Errorf("%s: run_record.reused is not true; want the record recognised\n%s", what, r.terminal)
	}
}

// rrOutcomes lists a summary's outcomes as package.test=outcome, sorted.
func rrOutcomes(s *summary) []string {
	var out []string
	for _, o := range s.Outcomes {
		out = append(out, o.Package+"."+o.Test+"="+o.Outcome)
	}
	slices.Sort(out)
	return out
}

// rrSwitchedOff lists switched_off as package.test=variable, sorted.
func rrSwitchedOff(t *testing.T, r *result) []string {
	t.Helper()
	var out []string
	for _, o := range switchedOffList(t, r) {
		out = append(out, o.Package+"."+o.Test+"="+o.Variable)
	}
	slices.Sort(out)
	return out
}

// Intent 他要什么「在一份干净检出的某个提交上敲 `go tool mingos-test` 跑绿一次；同一个目录再敲同一条，几秒
// 退 0、一条测试都不起，汇总里写明这次认的是记录、认的是哪一趟、几点跑的，不装成刚跑过」; 测什么「同一个目录再敲
// 同一条，几秒退 0、一条测试都不起」:「干净检出上跑绿之后再跑——没有任何测试进程被起（锚起进程的事实，不锚耗
// 时），退 0，汇总带认账标记、被认那一趟的运行身份与时刻，计数与 `switched_off` 照原样」; 怎么做「全绿才记……
// 被开关关掉的测试不挡记账，认账时照原样列在 `switched_off` 里」「认账就是同键的记录在、没过期（沿用 7
// 天）：不起测试，汇总带认账的标记、被认那一趟的运行身份与时刻、原来的计数，退 0」. It takes the place of
// TestRunStillWritesNoRecord, which pinned the rule this intent turns round
// (要改掉的旧规则「钉着旧行为的 `TestRunStillWritesNoRecord` 这张同批改」).
// Oracle: a clean commit whose default-scope tests all pass, with one more
// test behind a switch that is off. First run: exit 0; it ran (a go test
// call, a mark); the switched test is listed in switched_off, TestOnWindows
// in platform_excluded, the tier-3 TestDeep in out_of_scope; exactly one
// file appears below <XDG>/mingos/test. Second run, same directory, command
// and environment: exit 0; no go test call and no new mark; run_record
// says reused, names the first run's start-line run_id, and gives an RFC
// 3339 time within the first run's span; counts, the outcome list,
// switched_off, scope (tiers 1 and 2, not full), platform_excluded,
// out_of_scope and seed are the first run's (review r2 M2; test standard
// 7.1「跑的范围」); the cache base is unchanged.
//
//mingos:tier 2
func TestRunOfACleanCommitRecordsAndTheSameRunAgainStartsNoTest(t *testing.T) {
	t.Parallel()
	s, mark := rrSample(t, map[string]string{"r/zz_switch_test.go": rrSwitchTest})
	xdg := t.TempDir()
	shim, log := verdictGoShim(t)
	env := rrEnv(xdg, shim)

	begin := time.Now().Truncate(time.Second)
	first := rrRun(t, s, env, true, "first run of a clean green commit")
	end := time.Now()
	verdictMustExit(t, first, 0, "first run of a clean green commit")
	calls, marks := verdictTestCalls(t, log), rrMarks(t, mark)
	if calls == 0 || marks == 0 {
		t.Fatalf("control: the first run left %d go test call(s) and %d mark(s); want both above zero, else \"no test started\" below proves nothing", calls, marks)
	}
	if rrReused(t, first) {
		t.Errorf("first run: run_record says reused, with no record there before\n%s", first.terminal)
	}
	firstSum := first.summary(t)
	if !listed(firstSum.PlatformExcluded, s.pkg("r"), "TestOnWindows") || !listed(firstSum.OutOfScope, s.pkg("r"), "TestDeep") {
		t.Fatalf("precondition: the first run lists TestOnWindows platform-excluded and TestDeep out of scope\n%s", first.terminal)
	}
	firstOff := rrSwitchedOff(t, first)
	if !slices.ContainsFunc(firstOff, func(o string) bool { return strings.HasSuffix(o, ".TestBehindTheSwitch=ZQV_RR_SWITCH") }) {
		t.Fatalf("precondition: switched_off %v lacks TestBehindTheSwitch with ZQV_RR_SWITCH", firstOff)
	}

	second := rrRun(t, s, env, false, "the same run again")
	verdictMustExit(t, second, 0, "the same run again")
	if n := verdictTestCalls(t, log); n != calls {
		t.Errorf("the same run again called go test %d more time(s); want none", n-calls)
	}
	if m := rrMarks(t, mark); m != marks {
		t.Errorf("the same run again: TestLeavesAMark ran %d more time(s); want no test run", m-marks)
	}
	info, ok := rrRecordOf(t, second)
	if !ok || !*info.Reused {
		t.Fatalf("the same run again: want run_record.reused true\n%s", second.terminal)
	}
	if want := rrRunID(t, first); info.RunID != want {
		t.Errorf("run_record.run_id %q; want %q, the run_id of the run that recorded", info.RunID, want)
	}
	if w, err := time.Parse(time.RFC3339Nano, info.RecordWritten); err != nil {
		t.Errorf("run_record.record_written %q is not an RFC 3339 time: %v", info.RecordWritten, err)
	} else if w.Before(begin) || w.After(end) {
		t.Errorf("run_record.record_written %v lies outside the first run, %v to %v", w, begin, end)
	}
	sum := second.summary(t)
	if sum.Counts != firstSum.Counts {
		t.Errorf("counts %+v; want the recorded run's %+v", sum.Counts, firstSum.Counts)
	}
	if got, want := rrOutcomes(sum), rrOutcomes(firstSum); !slices.Equal(got, want) {
		t.Errorf("outcomes %v; want the recorded run's %v", got, want)
	}
	if got := rrSwitchedOff(t, second); !slices.Equal(got, firstOff) {
		t.Errorf("switched_off %v; want the recorded run's %v", got, firstOff)
	}
	if got, want := sum.Scope.Tiers, firstSum.Scope.Tiers; !slices.Equal(got, want) || sum.Scope.Full != firstSum.Scope.Full {
		t.Errorf("scope %+v; want the recorded run's %+v — a reuse of tiers 1 and 2 is not a full run", sum.Scope, firstSum.Scope)
	}
	names := func(list []outcome) []string {
		var out []string
		for _, o := range list {
			out = append(out, o.Package+"."+o.Test)
		}
		slices.Sort(out)
		return out
	}
	if got, want := names(sum.PlatformExcluded), names(firstSum.PlatformExcluded); !slices.Equal(got, want) {
		t.Errorf("platform_excluded %v; want the recorded run's %v", got, want)
	}
	if got, want := names(sum.OutOfScope), names(firstSum.OutOfScope); !slices.Equal(got, want) {
		t.Errorf("out_of_scope %v; want the recorded run's %v", got, want)
	}
	if got, want := strings.TrimSpace(string(sum.Seed)), strings.TrimSpace(string(firstSum.Seed)); got != want {
		t.Errorf("seed %s; want %s, the seed the recorded run ran with — a seed nothing ran with is a run that did not happen", got, want)
	}
}

// Intent 测什么「改一个字提交再敲，重跑」:「检出头的树变了，不认，真跑」; 怎么做「键照判决现有那几项的取法……
// 检出头的树对象号」(test standard 5.2「键也不多盖」).
// Oracle: after a recorded run, a commit that changes only the message has
// the same tree: the run stands on the record. A commit that changes one
// character of a comment in r/r.go has another tree: the run runs (exit 0)
// and records; run once more, it stands on that new record.
//
//mingos:tier 2
func TestRunRunsAgainWhenTheTreeChangesButNotWhenOnlyTheMessageDoes(t *testing.T) {
	t.Parallel()
	s, _ := rrSample(t, nil)
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	verdictMustExit(t, rrRun(t, s, env, true, "first run"), 0, "first run")
	calls := verdictTestCalls(t, log)

	s.git(t, "commit", "-q", "--allow-empty", "-m", "only the message differs")
	msg := rrRun(t, s, env, false, "commit with only a new message")
	verdictMustExit(t, msg, 0, "commit with only a new message")
	rrStoodOn(t, msg, log, calls, "commit with only a new message")

	s.write(t, "r/r.go", "// Package r is the code the run-record samples test.\npackage r\n\n// Value is what the tests check!\nfunc Value() int { return 1 }\n")
	s.git(t, "commit", "-q", "-am", "one character more in a comment")
	changed := rrRun(t, s, env, true, "commit with one character changed")
	verdictMustExit(t, changed, 0, "commit with one character changed")
	calls = rrRan(t, changed, log, calls, "commit with one character changed")

	again := rrRun(t, s, env, false, "the changed commit run again")
	verdictMustExit(t, again, 0, "the changed commit run again")
	rrStoodOn(t, again, log, calls, "the changed commit run again")
}

// Intent 测什么「工作区留一个没提交的改动再敲，照跑，不认账也不记账」:「有记录时改了一个受跟踪的文件，不认；
// 多了一个未跟踪的文件，不认；脏着跑绿的不记——之后恢复干净再跑是真跑」; 怎么做「工作区就是检出头（没有没提交
// 的改动，未跟踪的文件也算改动）」; 不许弄坏「「跑」在脏工作区……照旧能跑、结局照旧」.
// Oracle: with a record of the clean commit, each row leaves the working
// tree differing from HEAD and runs; the rows that break a test exit 1 — a
// run standing on the record would say 0 — and the harmless untracked file
// exits 0 having run its tests; none of them touches the cache base. Two
// more rows leave every file on disk as committed and only the index
// different — r/r.go taken out of it, or a change to it staged — and run
// green (exit 0), having run, recording nothing (review code r1 H1). Six
// rows show in git status --porcelain; three do not, and differ all the
// same (review r1 H1; the verdict's dirty check meets the same three in
// internal/candidate): the broken r/r.go flagged assume-unchanged, the same
// flagged skip-worktree, and an untracked failing test file with
// status.showUntrackedFiles=no. Back to clean, the run stands on the record
// again. In a fresh cache base, a harmless change to a tracked file runs
// green (exit 0) and records nothing; restored to clean, the run runs and
// records.
//
//mingos:tier 2
func TestRunOnAWorkingTreeThatDiffersFromItsHeadNeitherRecognisesNorRecords(t *testing.T) {
	t.Parallel()
	s, _ := rrSample(t, nil)
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	verdictMustExit(t, rrRun(t, s, env, true, "the clean commit"), 0, "the clean commit")
	calls := verdictTestCalls(t, log)

	broken := "package r\n\nfunc Value() int { return 2 }\n"
	committed, err := os.ReadFile(filepath.Join(s.dir, "r", "r.go"))
	if err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		name     string
		dirty    func()
		undo     func()
		hidden   bool // git status --porcelain shows nothing
		wantExit int
	}{
		{"tracked file changed, breaking a test", func() { s.write(t, "r/r.go", broken) },
			func() { s.git(t, "checkout", "-q", "--", "r/r.go") }, false, 1},
		{"the same change only staged", func() { s.write(t, "r/r.go", broken); s.git(t, "add", "r/r.go") },
			func() { s.git(t, "reset", "-q"); s.git(t, "checkout", "-q", "--", "r/r.go") }, false, 1},
		// The index differs from HEAD while every file on disk is the
		// commit's: what go builds is the commit, yet the working tree is not
		// the checkout's head — the intent's「工作区就是检出头（没有没提交的改动……）」
		// — and a test that reads the index (git ls-files, as repo_test.go
		// and ci_test.go do) sees the first row's difference (review code r1
		// H1; review r9 L1).
		{"a tracked file taken out of the index only (git rm --cached)",
			func() { s.git(t, "rm", "-q", "--cached", "r/r.go") },
			func() { s.git(t, "reset", "-q") }, false, 0},
		{"a change staged, the file on disk put back as committed",
			func() {
				s.write(t, "r/r.go", broken)
				s.git(t, "add", "r/r.go")
				s.write(t, "r/r.go", string(committed))
			},
			func() { s.git(t, "reset", "-q") }, false, 0},
		{"untracked failing test file", func() { s.write(t, "r/zz_untracked_test.go", rrBrokenTest) },
			func() { rrRemove(t, s, "r/zz_untracked_test.go") }, false, 1},
		{"untracked harmless file", func() { s.write(t, "notes.txt", "not committed\n") },
			func() { rrRemove(t, s, "notes.txt") }, false, 0},
		{"tracked file changed and flagged assume-unchanged",
			func() { s.write(t, "r/r.go", broken); s.git(t, "update-index", "--assume-unchanged", "r/r.go") },
			func() {
				s.git(t, "update-index", "--no-assume-unchanged", "r/r.go")
				s.git(t, "checkout", "-q", "--", "r/r.go")
			}, true, 1},
		{"tracked file changed and flagged skip-worktree",
			func() { s.write(t, "r/r.go", broken); s.git(t, "update-index", "--skip-worktree", "r/r.go") },
			func() {
				s.git(t, "update-index", "--no-skip-worktree", "r/r.go")
				s.git(t, "checkout", "-q", "--", "r/r.go")
			}, true, 1},
		{"untracked failing test file hidden by status.showUntrackedFiles=no",
			func() {
				s.git(t, "config", "status.showUntrackedFiles", "no")
				s.write(t, "r/zz_untracked_test.go", rrBrokenTest)
			},
			func() {
				rrRemove(t, s, "r/zz_untracked_test.go")
				s.git(t, "config", "--unset", "status.showUntrackedFiles")
			}, true, 1},
	}
	for _, row := range rows {
		row.dirty()
		if shown := s.git(t, "status", "--porcelain") != ""; shown == row.hidden {
			t.Fatalf("%s: precondition: git status --porcelain shows something: %v; want %v", row.name, shown, !row.hidden)
		}
		r := rrRun(t, s, env, false, row.name)
		verdictMustExit(t, r, row.wantExit, row.name)
		calls = rrRan(t, r, log, calls, row.name)
		row.undo()
		if out := s.git(t, "status", "--porcelain"); out != "" {
			t.Fatalf("%s: precondition: undoing it left %q", row.name, out)
		}
	}
	clean := rrRun(t, s, env, false, "clean again")
	verdictMustExit(t, clean, 0, "clean again")
	rrStoodOn(t, clean, log, calls, "clean again")

	d, _ := rrSample(t, nil)
	dShim, dLog := verdictGoShim(t)
	dEnv := rrEnv(t.TempDir(), dShim)
	d.write(t, "r/r.go", "// Package r is the code the run-record samples test.\npackage r\n\n// Value is what the tests check, changed and not committed.\nfunc Value() int { return 1 }\n")
	dirty := rrRun(t, d, dEnv, false, "green with a tracked file changed")
	verdictMustExit(t, dirty, 0, "green with a tracked file changed")
	dCalls := rrRan(t, dirty, dLog, 0, "green with a tracked file changed")
	d.git(t, "checkout", "-q", "--", "r/r.go")
	restored := rrRun(t, d, dEnv, true, "restored to clean")
	verdictMustExit(t, restored, 0, "restored to clean")
	rrRan(t, restored, dLog, dCalls, "restored to clean")
}

// rrRemove removes a file of s.
func rrRemove(t *testing.T, s *sample, rel string) {
	t.Helper()
	if err := os.Remove(filepath.Join(s.dir, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
}

// Intent 怎么做「盘上有而提交里没有、又会被 go 编进去或被测试读到的东西（被忽略规则盖住的源文件这类）怎么判，由
// 树照「宁多勿漏」定」; 他要什么「这张最坏的事是认错账——该红的被当成绿：键宁多勿漏，拿不准的情形一律照跑」;
// 做完那天「在一份干净检出的某个提交上……同一个目录再敲同一条……一条测试都不起」(his checkouts hold an
// ignored .DS_Store).
// Oracle, ignored files: the commit's .gitignore covers r/zz_gen_test.go,
// zz_finder.ds, r/zz_ignored_test.go and r/zz_fixture.txt; git status
// --porcelain stays empty throughout. With the first two in the working tree
// (a passing generated test go builds, and a file nothing reads) the run
// records, and the same run again stands on the record — ignored files left
// as they were do not stop it. zz_gen_test.go's content changed to a
// failing one: the run exits 1, having run; its content put back: stands on
// the record again. r/zz_ignored_test.go turning up, failing: exit 1,
// having run; gone again: stands on the record. The ignored fixture that
// TestNoStrayFixture reads turning up: exit 1, having run.
// Oracle, a replace or a go.work outside the repository: each of these runs twice, both
// times running its tests (exit 0), and leaves the cache base untouched — a
// sample whose go.mod replace leads to this module's directory, outside its
// working tree (the harness's usual sample); a self-contained sample whose
// zz_mingos is a committed symbolic link to a directory outside its working
// tree; a self-contained sample with a go.work, using it, in the directory
// above its repository. (GOWORK naming a go.work file is left out: the entry
// already ends such a run with exit 4 and writes a module cache into the
// home, before this intent — reported, not pinned here.)
//
//mingos:tier 2
func TestRunCountsIgnoredFilesAndRecordsNothingWithAReplaceOrGoWorkOutsideTheRepository(t *testing.T) {
	t.Parallel()
	t.Run("ignored files", func(t *testing.T) {
		t.Parallel()
		gen := "package r\n\nimport \"testing\"\n\n// TestGenerated stands for a generated, ignored test file.\nfunc TestGenerated(t *testing.T) {}\n"
		s, _ := rrSample(t, map[string]string{".gitignore": "r/zz_gen_test.go\nzz_finder.ds\nr/zz_ignored_test.go\nr/zz_fixture.txt\n"})
		s.write(t, "r/zz_gen_test.go", gen)
		s.write(t, "zz_finder.ds", "zqv finder state\n")
		shim, log := verdictGoShim(t)
		env := rrEnv(t.TempDir(), shim)
		clean := func(what string) {
			t.Helper()
			if out := s.git(t, "status", "--porcelain"); out != "" {
				t.Fatalf("%s: precondition: git status --porcelain shows %q", what, out)
			}
		}
		clean("before the first run")
		first := rrRun(t, s, env, true, "two ignored files in the working tree")
		verdictMustExit(t, first, 0, "two ignored files in the working tree")
		first.summary(t).mustOutcomeIn(t, s.pkg("r"), "TestGenerated", "pass")
		calls := verdictTestCalls(t, log)
		same := rrRun(t, s, env, false, "the same ignored files, unchanged")
		verdictMustExit(t, same, 0, "the same ignored files, unchanged")
		rrStoodOn(t, same, log, calls, "the same ignored files, unchanged")

		s.write(t, "r/zz_gen_test.go", rrBrokenTest)
		clean("the ignored generated test changed")
		r := rrRun(t, s, env, false, "the ignored generated test changed to fail")
		verdictMustExit(t, r, 1, "the ignored generated test changed to fail")
		calls = rrRan(t, r, log, calls, "the ignored generated test changed to fail")
		s.write(t, "r/zz_gen_test.go", gen)
		put := rrRun(t, s, env, false, "the ignored generated test put back")
		verdictMustExit(t, put, 0, "the ignored generated test put back")
		rrStoodOn(t, put, log, calls, "the ignored generated test put back")

		s.write(t, "r/zz_ignored_test.go", rrBrokenTest)
		clean("an ignored failing test file")
		r = rrRun(t, s, env, false, "an ignored failing test file turning up")
		verdictMustExit(t, r, 1, "an ignored failing test file turning up, which go builds")
		calls = rrRan(t, r, log, calls, "an ignored failing test file turning up")
		rrRemove(t, s, "r/zz_ignored_test.go")
		back := rrRun(t, s, env, false, "the ignored file gone again")
		verdictMustExit(t, back, 0, "the ignored file gone again")
		rrStoodOn(t, back, log, calls, "the ignored file gone again")

		s.write(t, "r/zz_fixture.txt", "only in the working tree\n")
		clean("an ignored fixture")
		f := rrRun(t, s, env, false, "an ignored fixture a test reads")
		verdictMustExit(t, f, 1, "an ignored fixture a test reads")
		rrRan(t, f, log, calls, "an ignored fixture a test reads")
	})
	twice := func(t *testing.T, s *sample, env map[string]string, log, what string) {
		t.Helper()
		calls := verdictTestCalls(t, log)
		for i := 1; i <= 2; i++ {
			w := fmt.Sprintf("run %d, %s", i, what)
			r := rrRun(t, s, env, false, w)
			verdictMustExit(t, r, 0, w)
			calls = rrRan(t, r, log, calls, w)
		}
	}
	t.Run("replace leading outside the repository", func(t *testing.T) {
		t.Parallel()
		mark := filepath.Join(t.TempDir(), "marks")
		s := newSample(t, "runrecord", map[string]string{"r/zz_mark_test.go": genConst("r", "markPath", mark)})
		shim, log := verdictGoShim(t)
		twice(t, s, rrEnv(t.TempDir(), shim), log, "the replace leading outside")
	})
	t.Run("replace through a committed link leading outside", func(t *testing.T) {
		t.Parallel()
		s, _ := rrSample(t, nil)
		outside := filepath.Join(t.TempDir(), "zz_mingos")
		if err := os.Rename(filepath.Join(s.dir, "zz_mingos"), outside); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(s.dir, "zz_mingos")); err != nil {
			t.Fatal(err)
		}
		s.git(t, "add", "-A")
		s.git(t, "commit", "-q", "-m", "zz_mingos is a link to a directory outside the repository")
		if out := s.git(t, "status", "--porcelain"); out != "" {
			t.Fatalf("precondition: git status --porcelain shows %q", out)
		}
		shim, log := verdictGoShim(t)
		twice(t, s, rrEnv(t.TempDir(), shim), log, "the replace through a link leading outside")
	})
	t.Run("go.work above the repository", func(t *testing.T) {
		t.Parallel()
		s, _ := rrSample(t, nil)
		work := filepath.Join(filepath.Dir(s.dir), "go.work")
		if err := os.WriteFile(work, []byte("go 1.27\n\nuse ./"+filepath.Base(s.dir)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		shim, log := verdictGoShim(t)
		twice(t, s, rrEnv(t.TempDir(), shim), log, "under a go.work above the repository")
	})
}

// Intent 测什么「点名只跑几条，照跑，不认不记」，带 `--seed`、带 `--timeout` 的同样; 怎么做「这次调用没点名
// 测试也没带 `--seed`、`--timeout`（点名种子是要重放、放宽时限跑出的绿比缺省宽，都照跑、不认不记）」.
// Oracle: in an empty cache base, a run naming TestValue, one with --seed
// 7 and one with --timeout 5m each exit 0 and leave the cache base as it
// was; a plain run then records (control: the commit can be recorded).
// With that record there, the same three each run their tests again and
// leave the cache base — the record included — as it was.
//
//mingos:tier 2
func TestNamedSeededOrTimedRunsNeitherRecogniseNorRecord(t *testing.T) {
	t.Parallel()
	s, _ := rrSample(t, nil)
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	rows := []struct {
		name string
		args []string
	}{
		{"naming TestValue", []string{"TestValue"}},
		{"--seed 7", []string{"--seed", "7"}},
		{"--timeout 5m", []string{"--timeout", "5m"}},
	}
	calls := 0
	for _, row := range rows {
		r := rrRun(t, s, env, false, row.name+", no record yet", row.args...)
		verdictMustExit(t, r, 0, row.name+", no record yet")
		calls = rrRan(t, r, log, calls, row.name+", no record yet")
	}
	plain := rrRun(t, s, env, true, "control: a plain run")
	verdictMustExit(t, plain, 0, "control: a plain run")
	calls = verdictTestCalls(t, log)
	for _, row := range rows {
		r := rrRun(t, s, env, false, row.name+", with the record there", row.args...)
		verdictMustExit(t, r, 0, row.name+", with the record there")
		calls = rrRan(t, r, log, calls, row.name+", with the record there")
	}
}

// Intent 测什么「`--full` 与缺省互不顶」:「两个方向各一条」; 怎么做「再加这次跑的档位范围」「全量的记录顶一二档……
// 这一版先不省这一趟」.
// Oracle: one cache base: a plain run records; --full then runs (TestDeep,
// tier 3, passes) and records its own; --full again and the plain run again
// each stand on their own record. Another cache base: --full records first;
// the plain run then runs (TestDeep is not among its outcomes) and records.
//
//mingos:tier 2
func TestFullAndDefaultRunsDoNotStandForEachOther(t *testing.T) {
	t.Parallel()
	s, _ := rrSample(t, nil)
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	verdictMustExit(t, rrRun(t, s, env, true, "plain first"), 0, "plain first")
	calls := verdictTestCalls(t, log)
	full := rrRun(t, s, env, true, "--full after a plain record", "--full")
	verdictMustExit(t, full, 0, "--full after a plain record")
	calls = rrRan(t, full, log, calls, "--full after a plain record")
	full.summary(t).mustOutcomeIn(t, s.pkg("r"), "TestDeep", "pass")
	fullAgain := rrRun(t, s, env, false, "--full again", "--full")
	verdictMustExit(t, fullAgain, 0, "--full again")
	rrStoodOn(t, fullAgain, log, calls, "--full again")
	if sc := fullAgain.summary(t).Scope; !sc.Full || !slices.Equal(sc.Tiers, []int{1, 2, 3}) {
		t.Errorf("--full again, reused: scope %+v; want the recorded --full run's, full with tiers [1 2 3]", sc)
	}
	plainAgain := rrRun(t, s, env, false, "plain again")
	verdictMustExit(t, plainAgain, 0, "plain again")
	rrStoodOn(t, plainAgain, log, calls, "plain again")
	if sc := plainAgain.summary(t).Scope; sc.Full || !slices.Equal(sc.Tiers, []int{1, 2}) {
		t.Errorf("plain again, reused: scope %+v; want the recorded plain run's, tiers [1 2], not full", sc)
	}

	env2 := rrEnv(t.TempDir(), shim)
	verdictMustExit(t, rrRun(t, s, env2, true, "--full first", "--full"), 0, "--full first")
	calls = verdictTestCalls(t, log)
	plain := rrRun(t, s, env2, true, "plain after a --full record")
	verdictMustExit(t, plain, 0, "plain after a --full record")
	rrRan(t, plain, log, calls, "plain after a --full record")
	if _, ok := plain.summary(t).findIn(s.pkg("r"), "TestDeep"); ok {
		t.Errorf("plain after a --full record lists TestDeep among its outcomes; a plain run runs tiers 1 and 2")
	}
}

// Intent 他要什么「红过的、有没处理完的不记也不认」; 测什么「红过的、有没处理完的不记也不认」:「选中零条的也不
// 记」; 怎么做「全绿才记：选中的全过、零红、零没处理完、选中不为零」.
// Oracle: each row's commit is clean and has one reason not to be a pass —
// a test that fails, a test that skips itself (unprocessed), no test at
// all. Each is run twice: exit 1, 1 and 4 (nothing_selected) both times;
// the second run of the first two runs its tests again; the cache base is
// never touched.
//
//mingos:tier 2
func TestRunThatFailedLeftTestsUnprocessedOrSelectedNothingRecordsNothing(t *testing.T) {
	t.Parallel()
	skip := "package r\n\nimport \"testing\"\n\nfunc TestSkipsItself(t *testing.T) { t.Skip(\"this case skips itself\") }\n"
	noTests := newSample(t, "verdict/notests", nil)
	rrContain(t, noTests)
	failing, _ := rrSample(t, map[string]string{"r/zz_broken_test.go": rrBrokenTest})
	skipping, _ := rrSample(t, map[string]string{"r/zz_skip_test.go": skip})
	rows := []struct {
		name     string
		s        *sample
		wantExit int
		ran      bool
	}{
		{"a failing test", failing, 1, true},
		{"a test that skips itself", skipping, 1, true},
		{"no test at all", noTests, 4, false},
	}
	for _, row := range rows {
		shim, log := verdictGoShim(t)
		env := rrEnv(t.TempDir(), shim)
		calls := 0
		for i := 1; i <= 2; i++ {
			what := fmt.Sprintf("%s, run %d", row.name, i)
			r := rrRun(t, row.s, env, false, what)
			verdictMustExit(t, r, row.wantExit, what)
			if row.ran {
				calls = rrRan(t, r, log, calls, what)
			}
		}
	}
}

// Intent 测什么「键宁多勿漏」:「入口程序变了、go 设置变了、一个白名单环境变量的取值变了、词表从没给变成给了，各
// 一条只变它一样的反例，都不认」; 怎么做「键照判决现有那几项的取法、用同一份实现不另抄一份：……go 设置、白名单环境
// 变量的取值、词表给没给与内容」; 他要什么「该红的被当成绿：键宁多勿漏」(a variable that turns a test on
// changes which tests run, as the word list does). Test standard 5.2「环境值进键取指纹，
// 不落明文」(the verdict's way of taking the key).
// Oracle: one cache base; a plain run records and the same run again stands
// on it (control). Then, one thing changed at a time: GOFLAGS=-tags=zqvtag
// — runs, records its own; the plain environment again stands on the first
// record; one more directory at the end of PATH (whitelisted) — runs; the
// word list given (it was not) — runs; the same list again — stands on its
// record; the list's content changed at the same path — runs; a GOENV file
// setting GOFLAGS=-tags=zqvenvone (what go env -w writes) — runs, the same
// file again stands on its record, and the same path with its content
// changed to -tags=zqvenvtwo runs (the path alone is in go env -changed:
// only reading go's settings tells the two apart; review r2 M1); ZQV_RR_SWITCH given, turning on a
// test that fails — runs and exits 1; ZQV_RR_ON given, turning on a test
// that passes — runs and records its own; then the plain environment again
// stands on the first record and still lists TestOnlyWhenOn in
// switched_off, not among its outcomes (review r1 L2: a record made with a
// switch on must not stand for the switch off). Then no file below the
// cache base holds a word of either list, the list's path, the extra PATH
// directory's name, the tags, the GOENV file's path or the GOCACHE value
// in plain text.
//
//mingos:tier 2
func TestRunKeyCoversGoSettingsWhitelistedValuesTheWordListAndSwitches(t *testing.T) {
	t.Parallel()
	onTest := "package r\n\nimport \"testing\"\n\n// TestOnlyWhenOn is off unless ZQV_RR_ON is given; it passes.\n//\n//mingos:switch ZQV_RR_ON\nfunc TestOnlyWhenOn(t *testing.T) {}\n"
	s, _ := rrSample(t, map[string]string{"r/zz_switch_test.go": rrSwitchTest, "r/zz_on_test.go": onTest})
	xdg := t.TempDir()
	shim, log := verdictGoShim(t)
	base := rrEnv(xdg, shim)
	verdictMustExit(t, rrRun(t, s, base, true, "plain"), 0, "plain")
	calls := verdictTestCalls(t, log)
	again := rrRun(t, s, base, false, "control: plain again")
	verdictMustExit(t, again, 0, "control: plain again")
	rrStoodOn(t, again, log, calls, "control: plain again")

	changed := func(what string, env map[string]string, wantExit int, wantWrite bool) {
		t.Helper()
		r := rrRun(t, s, env, wantWrite, what)
		verdictMustExit(t, r, wantExit, what)
		calls = rrRan(t, r, log, calls, what)
	}
	changed("GOFLAGS=-tags=zqvtag given", rrEnv(xdg, shim, "GOFLAGS", "-tags=zqvtag"), 0, true)
	plain := rrRun(t, s, base, false, "plain once more")
	verdictMustExit(t, plain, 0, "plain once more")
	rrStoodOn(t, plain, log, calls, "plain once more")

	extra := filepath.Join(t.TempDir(), "zqvextrapathdir")
	if err := os.Mkdir(extra, 0o755); err != nil {
		t.Fatal(err)
	}
	withPath := rrEnv(xdg, shim)
	withPath["PATH"] += ":" + extra
	changed("one more directory at the end of PATH", withPath, 0, true)

	wordsA := []string{"zqvrrwordone", "zqvrrwordtwo"}
	wordsB := []string{"zqvrrwordthree"}
	list := verdictWords(t, wordsA...)
	withWords := rrEnv(xdg, shim, verdictWordsVar, list)
	changed("the word list given", withWords, 0, true)
	same := rrRun(t, s, withWords, false, "the same word list again")
	verdictMustExit(t, same, 0, "the same word list again")
	rrStoodOn(t, same, log, calls, "the same word list again")
	if err := os.WriteFile(list, []byte(strings.Join(wordsB, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed("another word list at the same path", withWords, 0, true)

	goenv := filepath.Join(t.TempDir(), "goenv")
	if err := os.WriteFile(goenv, []byte("GOFLAGS=-tags=zqvenvone\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withGoEnv := rrEnv(xdg, shim, "GOENV", goenv)
	changed("a GOENV file setting GOFLAGS=-tags=zqvenvone", withGoEnv, 0, true)
	sameGoEnv := rrRun(t, s, withGoEnv, false, "the same GOENV file again")
	verdictMustExit(t, sameGoEnv, 0, "the same GOENV file again")
	rrStoodOn(t, sameGoEnv, log, calls, "the same GOENV file again")
	if err := os.WriteFile(goenv, []byte("GOFLAGS=-tags=zqvenvtwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed("the same GOENV path now setting GOFLAGS=-tags=zqvenvtwo", withGoEnv, 0, true)

	changed("ZQV_RR_SWITCH given, turning on a failing test", rrEnv(xdg, shim, "ZQV_RR_SWITCH", "on"), 1, false)
	changed("ZQV_RR_ON given, turning on a passing test", rrEnv(xdg, shim, "ZQV_RR_ON", "on"), 0, true)
	off := rrRun(t, s, base, false, "plain after a run with ZQV_RR_ON")
	verdictMustExit(t, off, 0, "plain after a run with ZQV_RR_ON")
	rrStoodOn(t, off, log, calls, "plain after a run with ZQV_RR_ON")
	if offList := rrSwitchedOff(t, off); !slices.ContainsFunc(offList, func(o string) bool { return strings.HasSuffix(o, ".TestOnlyWhenOn=ZQV_RR_ON") }) {
		t.Errorf("plain after a run with ZQV_RR_ON: switched_off %v lacks TestOnlyWhenOn; the record it stood on was made with the switch on", offList)
	}
	if _, ok := off.summary(t).findIn(s.pkg("r"), "TestOnlyWhenOn"); ok {
		t.Errorf("plain after a run with ZQV_RR_ON lists TestOnlyWhenOn among its outcomes; with ZQV_RR_ON not given it did not run")
	}

	secrets := append(append([]string{list, "zqvextrapathdir", "zqvtag", "zqvenvone", "zqvenvtwo", goenv, shared.cache}, wordsA...), wordsB...)
	for _, f := range verdictFiles(t, xdg) {
		data, err := os.ReadFile(filepath.Join(xdg, f))
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range secrets {
			if strings.Contains(string(data), secret) {
				t.Errorf("%s below the cache base holds %q in plain text; the key keeps fingerprints only", f, secret)
			}
		}
	}
}

// Intent 测什么「键宁多勿漏」:「入口程序变了……不认」; 怎么做「键照判决现有那几项的取法……入口程序指纹」; 他
// 要什么「判决的键含入口程序的字节」.
// Oracle: two copies of this module's source, B differing from A in one
// string the program uses at run time, built with the same settings to the
// same path (verdictCopySource, verdictBuildEntry). A runs a clean commit
// and records; B at that path runs the same commit in the same cache base:
// it runs its tests (go test called) and records its own; A rebuilt over it
// (the same bytes as before) stands on its record.
//
//mingos:tier 2
func TestRunKeyCoversTheEntryProgramItself(t *testing.T) {
	t.Parallel()
	entryBin(t) // sets up the shared build cache the builds below use
	srcA := verdictCopySource(t)
	srcB := verdictCopySource(t)
	help := filepath.Join(srcB, "tools", "mingos-test", "internal", "command", "help.go")
	data, err := os.ReadFile(help)
	if err != nil {
		t.Fatal(err)
	}
	const from = `Summary: "Runs the Go tests`
	if !strings.Contains(string(data), from) {
		t.Fatalf("precondition: %s holds no %q to change", help, from)
	}
	if err := os.WriteFile(help, []byte(strings.Replace(string(data), from, `Summary: "Runs (zqv) the Go tests`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "bin", "mingos-test")
	bytesA := verdictBuildEntry(t, srcA, bin)

	s, _ := rrSample(t, nil)
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	verdictMustExit(t, rrRunBin(t, bin, s, env, true, "entry A"), 0, "entry A")
	calls := verdictTestCalls(t, log)

	if bytesB := verdictBuildEntry(t, srcB, bin); string(bytesA) == string(bytesB) {
		t.Fatalf("precondition: entries A and B have the same bytes")
	}
	other := rrRunBin(t, bin, s, env, true, "entry B at the same path")
	verdictMustExit(t, other, 0, "entry B at the same path")
	calls = rrRan(t, other, log, calls, "entry B at the same path")

	if again := verdictBuildEntry(t, srcA, bin); string(again) != string(bytesA) {
		t.Fatalf("precondition: rebuilding A did not give the same bytes")
	}
	back := rrRunBin(t, bin, s, env, false, "entry A again")
	verdictMustExit(t, back, 0, "entry A again")
	rrStoodOn(t, back, log, calls, "entry A again")
}

// Intent 怎么做「「跑」的记录与判决的记录是两种，判决永远认不到「跑」的记录，反过来第一版也不认」; 不许弄坏
// 「判决一切照旧」「判决不因为「跑」绿过就不跑」; 测什么「只有「跑」的记录时判决照跑；只有判决的记录时「跑」照跑」.
// Oracle: one cache base and one environment with the word list (a verdict
// needs it): `--full` — the run closest to a verdict, every tier — records;
// the verdict of HEAD then runs (go test called, verdict.reused false),
// exits 0 and records its own; `--full` again stands on its own record.
// Another cache base: the verdict records first; `--full` then runs and
// records its own.
//
//mingos:tier 2
func TestRunRecordsAndVerdictRecordsNeverStandForEachOther(t *testing.T) {
	t.Parallel()
	s, _ := rrSample(t, nil)
	shim, log := verdictGoShim(t)
	words := verdictWords(t, "zqvrrwordone")
	env := rrEnv(t.TempDir(), shim, verdictWordsVar, words)
	verdictMustExit(t, rrRun(t, s, env, true, "--full first", "--full"), 0, "--full first")
	calls := verdictTestCalls(t, log)
	v := verdictRun(t, s, env, "HEAD")
	verdictMustExit(t, v, 0, "verdict after a --full run record")
	if vi := verdictOf(t, v); vi.reused() || !vi.recorded() {
		t.Errorf("verdict after a --full run record: reused %v, recorded %v; want a real verdict that recorded", vi.reused(), vi.recorded())
	}
	if n := verdictTestCalls(t, log); n == calls {
		t.Errorf("verdict after a --full run record called no go test; a green run does not stand for a verdict")
	} else {
		calls = n
	}
	fullAgain := rrRun(t, s, env, false, "--full again, beside the verdict's record", "--full")
	verdictMustExit(t, fullAgain, 0, "--full again, beside the verdict's record")
	rrStoodOn(t, fullAgain, log, calls, "--full again, beside the verdict's record")

	env2 := rrEnv(t.TempDir(), shim, verdictWordsVar, words)
	first := verdictRun(t, s, env2, "HEAD")
	verdictMustExit(t, first, 0, "verdict first")
	if vi := verdictOf(t, first); vi.reused() || !vi.recorded() {
		t.Fatalf("verdict first: reused %v, recorded %v; want a real verdict that recorded", vi.reused(), vi.recorded())
	}
	calls = verdictTestCalls(t, log)
	full := rrRun(t, s, env2, true, "--full after a verdict record", "--full")
	verdictMustExit(t, full, 0, "--full after a verdict record")
	rrRan(t, full, log, calls, "--full after a verdict record")
}

// Intent 不许弄坏「「跑」在……不是 git 仓的目录里照旧能跑、结局照旧」; 测什么「不是 git 仓的目录里照旧能跑、结局
// 照旧」:「不认不记」.
// Oracle: the self-contained sample with its .git removed — git rev-parse
// there fails, so no repository encloses it (review r2 L3) — runs twice: exit
// 0 both times, its tests run both times, the cache base untouched.
//
//mingos:tier 2
func TestRunOutsideAGitRepositoryRunsAsBeforeAndRecordsNothing(t *testing.T) {
	t.Parallel()
	s, mark := rrSample(t, nil)
	if err := os.RemoveAll(filepath.Join(s.dir, ".git")); err != nil {
		t.Fatal(err)
	}
	probe := exec.Command(gitBin(), "-C", s.dir, "rev-parse", "--git-dir")
	probe.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	if out, err := probe.CombinedOutput(); err == nil {
		t.Fatalf("precondition: %s still lies in a git repository (%s)", s.dir, strings.TrimSpace(string(out)))
	}
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	calls, marks := 0, 0
	for i := 1; i <= 2; i++ {
		what := fmt.Sprintf("run %d outside any git repository", i)
		r := rrRun(t, s, env, false, what)
		verdictMustExit(t, r, 0, what)
		calls = rrRan(t, r, log, calls, what)
		if m := rrMarks(t, mark); m == marks {
			t.Errorf("%s: TestLeavesAMark did not run", what)
		} else {
			marks = m
		}
	}
}

// Intent 测什么「记录过期不认；记录坏了不认、照跑，照判决现有的处置留痕」; 怎么做「认账就是同键的记录在、没过期
// （沿用 7 天）」; the verdict's handling (FORMAT.md「How a verdict uses a record」): broken
// records are discarded and replaced, expired ones replaced, records in a
// newer format left exactly as they are and nothing written.
// Oracle: one run writes the record; each row starts from a fresh cache base
// holding a changed copy of it at the same relative path. Cut in half, or
// keyed to another key: runs, rerun_reason "broken", exit 0, records — and
// the next run stands on what it wrote. Written 8 days ago: runs, "expired",
// records — and the next run stands on it. Written 6 days ago: stands on it.
// Written by a newer writer version, or needing a newer reader: runs,
// "too_new", and that file — bytes, inode, modification time — stays as it
// was, nothing else written. "Runs" means tests started — a go test call
// the shim logged — not only what run_record says (review r3 M1: a run
// that hands a stale record on as a rerun and rewrites it would keep a
// chance green alive for ever).
//
//mingos:tier 2
func TestRunDoesNotTrustARecordThatIsBrokenExpiredOrNewer(t *testing.T) {
	t.Parallel()
	s, _ := rrSample(t, nil)
	shim, log := verdictGoShim(t)
	seed := t.TempDir()
	verdictMustExit(t, rrRun(t, s, rrEnv(seed, shim), true, "the run that writes the record"), 0, "the run that writes the record")
	recs := verdictRecords(t, seed)
	if len(recs) != 1 {
		t.Fatalf("records after the first run: %v; want one", recs)
	}
	rel := recs[0]
	orig, err := os.ReadFile(filepath.Join(verdictRecordsDir(seed), rel))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rows := []struct {
		name       string
		data       []byte
		reused     bool
		reason     string
		recognised bool // the run records, and the next run stands on it
		untouched  bool // the file stays exactly as it was, nothing written
	}{
		{name: "record cut in half", data: orig[:len(orig)/2], reason: "broken", recognised: true},
		{name: "record keyed to another key", data: verdictEditJSON(t, orig, "key", "zqv-not-this-key"), reason: "broken", recognised: true},
		{name: "record written 8 days ago", data: verdictEditJSON(t, orig, "written", now.Add(-8*24*time.Hour).Format(time.RFC3339)), reason: "expired", recognised: true},
		{name: "record written 6 days ago", data: verdictEditJSON(t, orig, "written", now.Add(-6*24*time.Hour).Format(time.RFC3339)), reused: true},
		{name: "record written by a newer writer version", data: verdictEditJSON(t, orig, "min_writer_version", 99), reason: "too_new", untouched: true},
		{name: "record needing a newer reader", data: verdictEditJSON(t, verdictEditJSON(t, orig, "min_writer_version", 99), "min_reader_version", 99), reason: "too_new", untouched: true},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			// One after another: the rows share the go shim's log, and the
			// shim's directory is part of PATH, so of the key.
			xdg := t.TempDir()
			path := filepath.Join(verdictRecordsDir(xdg), rel)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, row.data, 0o644); err != nil {
				t.Fatal(err)
			}
			before := verdictIdentity(t, path)
			env := rrEnv(xdg, shim) // the seed run's PATH: the same key
			calls := verdictTestCalls(t, log)
			r := rrRun(t, s, env, row.recognised, row.name)
			verdictMustExit(t, r, 0, row.name)
			if row.reused {
				rrStoodOn(t, r, log, calls, row.name)
			} else {
				calls = rrRan(t, r, log, calls, row.name)
			}
			info, ok := rrRecordOf(t, r)
			if !ok {
				t.Fatalf("no run_record object; want one saying what became of the record\n%s", r.terminal)
			}
			if *info.Reused != row.reused {
				t.Fatalf("run_record.reused %v; want %v\n%s", *info.Reused, row.reused, r.terminal)
			}
			if row.reused {
				return
			}
			if info.RerunReason == nil || *info.RerunReason != row.reason {
				t.Errorf("run_record.rerun_reason %v; want %q\n%s", info.RerunReason, row.reason, r.terminal)
			}
			if row.untouched {
				if after := verdictIdentity(t, path); after != before {
					t.Errorf("the newer-format record was touched: before inode %d mtime %d, after inode %d mtime %d, bytes equal %v",
						before.ino, before.mtime, after.ino, after.mtime, before.data == after.data)
				}
			}
			if row.recognised {
				again := rrRun(t, s, env, false, row.name+", run once more")
				verdictMustExit(t, again, 0, row.name+", run once more")
				rrStoodOn(t, again, log, calls, row.name+", run once more")
			}
		})
	}
}

// Intent 怎么做「记录是别人会读的落盘数据：格式带版本、写进 `FORMAT.md`、在入口自述里报出」; 测什么「格式带
// 版本、写进 `FORMAT.md`、在入口自述里报出」.
// Oracle: the record a run writes is one JSON object with
// min_reader_version and min_writer_version integers of at least 1, a
// non-empty key and an RFC 3339 written. help (JSON) lists the format
// mingos-test.run-record with the version those records carry as
// min_writer_version, and still the verdict's format; the run command's
// writes declares mingos/test, where its records go (intent「自述里「Writes no
// pass record」跟着改」, review r1 M3); FORMAT.md in internal/record names
// mingos-test.run-record.
//
//mingos:tier 2
func TestRunRecordFormatIsVersionedPublishedAndSelfDescribed(t *testing.T) {
	t.Parallel()
	s, _ := rrSample(t, nil)
	shim, _ := verdictGoShim(t)
	xdg := t.TempDir()
	verdictMustExit(t, rrRun(t, s, rrEnv(xdg, shim), true, "the run that writes a record"), 0, "the run that writes a record")
	recs := verdictRecords(t, xdg)
	if len(recs) != 1 {
		t.Fatalf("records: %v; want one", recs)
	}
	data, err := os.ReadFile(filepath.Join(verdictRecordsDir(xdg), recs[0]))
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Reader  *int    `json:"min_reader_version"`
		Writer  *int    `json:"min_writer_version"`
		Key     *string `json:"key"`
		Written *string `json:"written"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatalf("the run record is not one JSON object: %v\n%s", err, data)
	}
	if rec.Reader == nil || rec.Writer == nil || *rec.Reader < 1 || *rec.Writer < 1 {
		t.Fatalf("the run record's min_reader_version %v and min_writer_version %v; want both integers of at least 1\n%s", rec.Reader, rec.Writer, data)
	}
	if rec.Key == nil || *rec.Key == "" {
		t.Errorf("the run record has no key\n%s", data)
	}
	if rec.Written == nil {
		t.Errorf("the run record has no written\n%s", data)
	} else if _, err := time.Parse(time.RFC3339Nano, *rec.Written); err != nil {
		t.Errorf("the run record's written %q is not RFC 3339: %v", *rec.Written, err)
	}

	r := runEntryRaw(t, runSpec{dir: t.TempDir(), args: []string{"--help"}})
	verdictMustExit(t, r, 0, "--help")
	var h struct {
		Formats []struct {
			Name    string `json:"name"`
			Version int    `json:"version"`
		} `json:"formats"`
		Commands []struct {
			Name    string `json:"name"`
			Summary string `json:"summary"`
			Writes  string `json:"writes"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(r.stdout, &h); err != nil {
		t.Fatalf("--help stdout is not one JSON object: %v\n%s", err, r.stdout)
	}
	runDeclared := false
	for _, c := range h.Commands {
		if c.Name == "run" {
			runDeclared = strings.Contains(c.Writes, "mingos/test")
			if strings.Contains(c.Summary, "no pass record") || strings.Contains(c.Writes, "no pass record") {
				t.Errorf("help's run command still says it writes no pass record (intent「自述里「Writes no pass record」跟着改」):\n%s\n%s", c.Summary, c.Writes)
			}
		}
	}
	if !runDeclared {
		t.Errorf("help's run command does not declare in writes that it writes below mingos/test; it is a writing command now (test standard 5.3「在命令定义里声明」)\n%+v", h.Commands)
	}
	var run, pass bool
	for _, f := range h.Formats {
		switch f.Name {
		case rrFormat:
			run = true
			if f.Version != *rec.Writer {
				t.Errorf("help reports %s version %d; the run record carries min_writer_version %d", rrFormat, f.Version, *rec.Writer)
			}
		case record.FormatName:
			pass = true
		}
	}
	if !run {
		t.Errorf("help formats %+v lack %s", h.Formats, rrFormat)
	}
	if !pass {
		t.Errorf("help formats %+v lack the verdict's %s", h.Formats, record.FormatName)
	}
	doc, err := os.ReadFile(filepath.Join(projectRoot(t), "tools", "mingos-test", "internal", "record", "FORMAT.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), rrFormat) {
		t.Errorf("internal/record/FORMAT.md does not name %s", rrFormat)
	}
}

// Intent 不许弄坏「「跑」……照旧能跑、结局照旧」; 他要什么「拿不准的情形一律照跑」: where no record can be
// looked up or written, the run is what it was before this intent.
// Oracle: XDG_CACHE_HOME naming a regular file — no records directory can
// be made under it — and, separately, no HOME and no XDG_CACHE_HOME at all
// (no cache base): the clean green commit runs twice, exit 0 both times,
// its tests run both times (TestLeavesAMark leaves a mark each time), and
// the file named by XDG_CACHE_HOME is left as it was.
//
//mingos:tier 2
func TestRunWhoseCacheBaseIsUnusableStillRunsAsBefore(t *testing.T) {
	t.Parallel()
	s, mark := rrSample(t, nil)
	shim, log := verdictGoShim(t)
	file := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(file, []byte("zqv not a directory\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls, marks := 0, 0
	ran := func(what string, r *result) {
		t.Helper()
		verdictMustExit(t, r, 0, what)
		calls = rrRan(t, r, log, calls, what)
		if m := rrMarks(t, mark); m == marks {
			t.Errorf("%s: TestLeavesAMark did not run", what)
		} else {
			marks = m
		}
	}
	for i := 1; i <= 2; i++ {
		what := fmt.Sprintf("run %d with XDG_CACHE_HOME naming a regular file", i)
		ran(what, rrRun(t, s, rrEnv(file, shim), false, what))
	}
	for i := 1; i <= 2; i++ {
		what := fmt.Sprintf("run %d with no HOME and no XDG_CACHE_HOME", i)
		env := rrEnv("", shim)
		env["HOME"] = ""
		ran(what, runEntry(t, runSpec{dir: s.dir, env: env}))
	}
}

// rrTwoModules is the self-contained sample with two more modules, a/ (its
// test passes) and b/ (its test fails), each replacing this module with
// the committed copy in zz_mingos/.
func rrTwoModules(t *testing.T) *sample {
	t.Helper()
	gomod := func(m string) string {
		return fmt.Sprintf("module %s\n\ngo 1.27\n\nrequire %s v0.0.0\n\nreplace %s => ../zz_mingos\n", m, moduleImportPath, moduleImportPath)
	}
	testMain := func(pkg string) string {
		return "package " + pkg + "\n\nimport (\n\t\"testing\"\n\n\t\"github.com/mingosx/mingos/shared/testseal\"\n)\n\nfunc TestMain(m *testing.M) { testseal.Main(m) }\n"
	}
	s, _ := rrSample(t, map[string]string{
		"a/go.mod":         gomod("sample.invalid/runrecord/a"),
		"a/x/main_test.go": testMain("x"),
		"a/x/x_test.go":    "package x\n\nimport \"testing\"\n\nfunc TestInA(t *testing.T) {}\n",
		"b/go.mod":         gomod("sample.invalid/runrecord/b"),
		"b/y/main_test.go": testMain("y"),
		"b/y/y_test.go":    "package y\n\nimport \"testing\"\n\nfunc TestInB(t *testing.T) { t.Fatal(\"module b fails\") }\n",
	})
	return s
}

// rrIn is a sample rooted at a directory inside s.
func rrIn(s *sample, rel string) *sample {
	return &sample{dir: filepath.Join(s.dir, filepath.FromSlash(rel)), module: s.module}
}

// Intent 怎么做「键照判决现有那几项的取法……检出头的树对象号、模块目录……」(review r1 M4; the
// verdict's TestVerdictKeyFollowsTheModuleNotTheDirectoryItIsGivenIn); 他要什么「该红的被当成绿：
// 键宁多勿漏」.
// Oracle: in rrTwoModules, the run in a/ records; the run in a/x/, inside
// module a, stands on that record; the run in b/ runs its tests and exits
// 1 — a run standing on a/'s record would say 0.
//
//mingos:tier 2
func TestRunKeyFollowsTheModuleNotTheDirectoryItIsGivenIn(t *testing.T) {
	t.Parallel()
	s := rrTwoModules(t)
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	a := rrRun(t, rrIn(s, "a"), env, true, "run in a/")
	verdictMustExit(t, a, 0, "run in a/")
	calls := verdictTestCalls(t, log)
	sub := rrRun(t, rrIn(s, "a/x"), env, false, "run in a/x/, inside module a")
	verdictMustExit(t, sub, 0, "run in a/x/, inside module a")
	rrStoodOn(t, sub, log, calls, "run in a/x/, inside module a")
	b := rrRun(t, rrIn(s, "b"), env, false, "run in b/")
	verdictMustExit(t, b, 1, "run in b/, whose test fails")
	rrRan(t, b, log, calls, "run in b/")
}

// Intent 怎么做「工作区就是检出头（没有没提交的改动，未跟踪的文件也算改动）」— the whole working
// tree, not the module the run is given in (review r2 L2, r3 L1, r4 L1:
// split out of the module-key test, where it was reported three times).
// Oracle: in rrTwoModules, the run in a/ records. Each row then changes
// something outside a/ and runs in a/, which must run its tests and leave
// the cache base untouched; undone, the run in a/ stands on its record
// again: a tracked file of zz_mingos changed (built into a/ through the
// replace); an untracked Go file added to zz_mingos/shared/basedir (built
// into a/ as well); a tracked file of b/ changed (built into nothing a/
// builds).
//
//mingos:tier 2
func TestRunCleanCheckCoversTheWholeWorkingTreeNotTheModule(t *testing.T) {
	t.Parallel()
	s := rrTwoModules(t)
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	verdictMustExit(t, rrRun(t, rrIn(s, "a"), env, true, "run in a/"), 0, "run in a/")
	calls := verdictTestCalls(t, log)

	basedir := filepath.Join(s.dir, "zz_mingos", "shared", "basedir")
	entries, err := os.ReadDir(basedir)
	if err != nil {
		t.Fatal(err)
	}
	var tracked string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".go") {
			tracked = filepath.Join(basedir, e.Name())
			break
		}
	}
	trackedData, err := os.ReadFile(tracked)
	if err != nil {
		t.Fatal(err)
	}
	bTest := filepath.Join(s.dir, "b", "y", "y_test.go")
	bData, err := os.ReadFile(bTest)
	if err != nil {
		t.Fatal(err)
	}
	untracked := filepath.Join(basedir, "zz_untracked.go")
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		name        string
		dirty, undo func()
	}{
		{"a tracked file of zz_mingos changed",
			func() {
				write(tracked, append(slices.Clone(trackedData), []byte("\n// zqv: changed and not committed.\n")...))
			},
			func() { write(tracked, trackedData) }},
		{"an untracked Go file in zz_mingos/shared/basedir",
			func() {
				write(untracked, []byte("package basedir\n\n// zqvUntracked is not committed.\nconst zqvUntracked = 1\n"))
			},
			func() {
				if err := os.Remove(untracked); err != nil {
					t.Fatal(err)
				}
			}},
		{"a tracked file of b/ changed",
			func() { write(bTest, append(slices.Clone(bData), []byte("\n// zqv: changed and not committed.\n")...)) },
			func() { write(bTest, bData) }},
	}
	for _, row := range rows {
		row.dirty()
		if s.git(t, "status", "--porcelain") == "" {
			t.Fatalf("%s: precondition: git status --porcelain shows nothing", row.name)
		}
		r := rrRun(t, rrIn(s, "a"), env, false, "run in a/, "+row.name)
		verdictMustExit(t, r, 0, "run in a/, "+row.name)
		calls = rrRan(t, r, log, calls, "run in a/, "+row.name)
		row.undo()
		if out := s.git(t, "status", "--porcelain"); out != "" {
			t.Fatalf("%s: precondition: undoing it left %q", row.name, out)
		}
		back := rrRun(t, rrIn(s, "a"), env, false, "run in a/, "+row.name+" undone")
		verdictMustExit(t, back, 0, "run in a/, "+row.name+" undone")
		rrStoodOn(t, back, log, calls, "run in a/, "+row.name+" undone")
	}
}

// Intent 测什么「真仓上验……这张自己的树里，开发提交实现之后同一个提交的第二趟「跑」」: the runs this
// intent saves happen in checkouts made by git worktree add, whose .git is a
// file, while the main checkout holds another commit and is often not clean
// (review r3 L2, r4 M1).
// Oracle: a linked worktree of the self-contained sample at commit c1
// (detached, clean), with the main checkout holding an untracked file. The
// run in the linked worktree records, and the same run again stands on that
// record. A commit c2 made in the linked worktree breaks Value: the run
// there runs and exits 1 — the main checkout's HEAD is still c1, so a run
// that read the main checkout's tree would stand on c1's record and say 0.
// Back at c1, the run stands on the record.
//
//mingos:tier 2
func TestRunInALinkedWorktreeRecordsAndStandsOnItsRecord(t *testing.T) {
	t.Parallel()
	s, _ := rrSample(t, nil)
	c1 := s.git(t, "rev-parse", "HEAD")
	dir := filepath.Join(t.TempDir(), "linked")
	s.git(t, "worktree", "add", "-q", "--detach", dir)
	if fi, err := os.Lstat(filepath.Join(dir, ".git")); err != nil || fi.IsDir() {
		t.Fatalf("precondition: %s/.git should be a file in a linked worktree (%v)", dir, err)
	}
	wt := &sample{dir: dir, module: s.module}
	s.write(t, "zz_main_only.txt", "untracked, in the main checkout only\n")
	if s.git(t, "status", "--porcelain") == "" {
		t.Fatalf("precondition: the main checkout should not be clean")
	}
	if out := wt.git(t, "status", "--porcelain"); out != "" {
		t.Fatalf("precondition: the linked worktree is not clean: %q", out)
	}
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	verdictMustExit(t, rrRun(t, wt, env, true, "first run in the linked worktree"), 0, "first run in the linked worktree")
	calls := verdictTestCalls(t, log)
	again := rrRun(t, wt, env, false, "the same run again in the linked worktree")
	verdictMustExit(t, again, 0, "the same run again in the linked worktree")
	rrStoodOn(t, again, log, calls, "the same run again in the linked worktree")

	wt.write(t, "r/r.go", "package r\n\nfunc Value() int { return 2 }\n")
	wt.git(t, "commit", "-q", "-am", "break Value, in the linked worktree")
	if main := s.git(t, "rev-parse", "HEAD"); main != c1 {
		t.Fatalf("precondition: the main checkout's HEAD moved to %s", main)
	}
	broken := rrRun(t, wt, env, false, "the linked worktree at a commit that breaks Value")
	verdictMustExit(t, broken, 1, "the linked worktree at a commit that breaks Value")
	calls = rrRan(t, broken, log, calls, "the linked worktree at a commit that breaks Value")
	wt.git(t, "checkout", "-q", "--detach", c1)
	back := rrRun(t, wt, env, false, "the linked worktree back at c1")
	verdictMustExit(t, back, 0, "the linked worktree back at c1")
	rrStoodOn(t, back, log, calls, "the linked worktree back at c1")
}

// rrRunMayRecord runs the entry like rrRun but lets the run either leave the
// cache base as it was or add exactly one new file below mingos/test: for a
// state the run may key (and record) or refuse to record, both being「宁多勿漏」.
// Every file that was there before must be there after, unchanged; whether
// a new file is a record under a new key is not looked at here (review r9
// L3) — the rows' later runs show which record stands.
func rrRunMayRecord(t *testing.T, s *sample, env map[string]string, what string) *result {
	t.Helper()
	xdg := env["XDG_CACHE_HOME"]
	before := snapshotTree(t, xdg)
	r := runEntry(t, runSpec{dir: s.dir, env: env})
	after := snapshotTree(t, xdg)
	records := verdictRecordsDir(xdg)
	var bad, written []string
	for p, v := range after {
		w, ok := before[p]
		switch {
		case ok && w == v:
		case !ok && v == "dir" && (p == filepath.Join(xdg, "mingos") || p == records):
		case !ok && v != "dir" && strings.HasPrefix(p, records+string(filepath.Separator)):
			written = append(written, p)
		default:
			bad = append(bad, "added or changed "+p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			bad = append(bad, "removed "+p)
		}
	}
	if len(written) > 1 {
		bad = append(bad, fmt.Sprintf("%d new files below mingos/test, want at most one record", len(written)))
	}
	if len(bad) > 0 {
		slices.Sort(bad)
		t.Errorf("%s: the run changed the cache base %s beyond adding one record (an existing record is never rewritten): %v", what, xdg, bad)
	}
	return r
}

// Intent 怎么做「盘上有而提交里没有、又会被 go 编进去或被测试读到的东西（被忽略规则盖住的源文件这类）怎么判，由
// 树照「宁多勿漏」定」; 他要什么「这张最坏的事是认错账——该红的被当成绿：键宁多勿漏，拿不准的情形一律照跑」.
// A plain run runs where it stands, so its tests can ask git about the
// repository they are in — this module's ci_test.go asks `git check-attr`
// — and git answers from more than the tree: the repository's
// info/attributes and its configuration (core.attributesFile, say, and the
// file it names). A verdict never meets this (it runs in a copy with a
// repository of its own); a run standing on a record made before such a
// change shows a green the tests would not give now (review code r1 M1).
// The sample has no .gitattributes, so these reach git's answer; in this
// module's own repository a committed `* -text` outranks core.attributesFile
// for that one attribute (review r9 L2) — the rule is about what git
// answers, not about that attribute.
// Oracle: with a record of the clean commit, a line written into the
// repository's info/attributes, and separately core.attributesFile set in
// the repository's configuration to a file outside it, each leave git status
// empty and the files on disk as committed; the run runs (a go test call,
// run_record not reused), exits 0, and either records or not but never
// changes a file the cache base held. The rows share one cache base, so a
// later row's run also may not stand on what an earlier row's run recorded
// (review r9). Each undone, the run stands on the first record again. Last,
// with core.attributesFile set again and a run done (which may stand on what
// the second row recorded, the state being the same), the file it names changes
// (git check-attr now answers differently): the run runs again — a record
// made while the file held its old content does not stand for the new one
// (review r9 M1); undone, the first record stands again. Ruled by the
// tester under「盘上有而提交里没有……被测试读到的东西……由树照「宁多勿漏」定」, confirmed
// as the intent's [裁] (2026-12-18).
//
//mingos:tier 2
func TestRunDoesNotStandOnARecordWhenGitStateTestsCanReadBesideTheTreeChanged(t *testing.T) {
	t.Parallel()
	s, _ := rrSample(t, nil)
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	verdictMustExit(t, rrRun(t, s, env, true, "the clean commit"), 0, "the clean commit")
	calls := verdictTestCalls(t, log)

	gitDir := s.git(t, "rev-parse", "--absolute-git-dir")
	attrs := filepath.Join(gitDir, "info", "attributes")
	outside := filepath.Join(t.TempDir(), "attributes")
	if err := os.WriteFile(outside, []byte("* text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		name  string
		apply func()
		undo  func()
	}{
		{"a line in the repository's info/attributes",
			func() {
				if err := os.MkdirAll(filepath.Dir(attrs), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(attrs, []byte("* text\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			func() {
				if err := os.Remove(attrs); err != nil {
					t.Fatal(err)
				}
			}},
		{"core.attributesFile set in the repository's configuration",
			func() { s.git(t, "config", "core.attributesFile", outside) },
			func() { s.git(t, "config", "--unset", "core.attributesFile") }},
	}
	config := filepath.Join(gitDir, "config")
	for _, row := range rows {
		configBefore, err := os.ReadFile(config)
		if err != nil {
			t.Fatal(err)
		}
		row.apply()
		if out := s.git(t, "status", "--porcelain"); out != "" {
			t.Fatalf("%s: precondition: git status shows %q; want nothing", row.name, out)
		}
		if got := s.git(t, "check-attr", "text", "--", "r/r.go"); !strings.HasSuffix(got, ": text: set") {
			t.Fatalf("%s: precondition: git check-attr says %q; want text set", row.name, got)
		}
		r := rrRunMayRecord(t, s, env, row.name)
		verdictMustExit(t, r, 0, row.name)
		calls = rrRan(t, r, log, calls, row.name)
		row.undo()
		if configAfter, err := os.ReadFile(config); err != nil || string(configAfter) != string(configBefore) {
			t.Fatalf("%s: precondition: undoing it did not leave the repository's configuration byte for byte as it was (err %v):\n%s\nwant\n%s", row.name, err, configAfter, configBefore)
		}
		back := rrRun(t, s, env, false, row.name+" undone")
		verdictMustExit(t, back, 0, row.name+" undone")
		rrStoodOn(t, back, log, calls, row.name+" undone")
	}

	const pointed = "the file core.attributesFile names changes"
	s.git(t, "config", "core.attributesFile", outside)
	first := rrRunMayRecord(t, s, env, pointed+": before the change")
	verdictMustExit(t, first, 0, pointed+": before the change")
	// Same state as the second row's: standing on what that row recorded is
	// as right as running; only what follows the change is pinned.
	calls = verdictTestCalls(t, log)
	if err := os.WriteFile(outside, []byte("* text\n* diff=zqv\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := s.git(t, "status", "--porcelain"); out != "" {
		t.Fatalf("%s: precondition: git status shows %q; want nothing", pointed, out)
	}
	if got := s.git(t, "check-attr", "diff", "--", "r/r.go"); !strings.HasSuffix(got, ": diff: zqv") {
		t.Fatalf("%s: precondition: git check-attr says %q; want diff zqv", pointed, got)
	}
	after := rrRunMayRecord(t, s, env, pointed)
	verdictMustExit(t, after, 0, pointed)
	calls = rrRan(t, after, log, calls, pointed)
	s.git(t, "config", "--unset", "core.attributesFile")
	back := rrRun(t, s, env, false, pointed+", undone")
	verdictMustExit(t, back, 0, pointed+", undone")
	rrStoodOn(t, back, log, calls, pointed+", undone")
}

// rrTouchTest stands for another session sharing the working tree: when the
// file touchFlag names exists, it writes an untracked file at the root of
// the repository while the run is going (the test's directory is r/); when
// that file says "commit", it commits the new file too, so the run ends on a
// clean working tree whose head has moved on.
const rrTouchTest = "package r\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"path/filepath\"\n\t\"testing\"\n)\n\n// TestTouchesTheTreeWhenAsked writes ../zz_touched.txt while the run is\n// going, when the file touchFlag names exists, and commits it when that file\n// says commit.\nfunc TestTouchesTheTreeWhenAsked(t *testing.T) {\n\tflag, err := os.ReadFile(touchFlag)\n\tif err != nil {\n\t\treturn\n\t}\n\tif err := os.WriteFile(filepath.Join(\"..\", \"zz_touched.txt\"), []byte(\"written while the run was going\\n\"), 0o644); err != nil {\n\t\tt.Fatal(err)\n\t}\n\tif string(flag) != \"commit\" {\n\t\treturn\n\t}\n\tfor _, args := range [][]string{{\"add\", \"zz_touched.txt\"}, {\"-c\", \"user.name=sample\", \"-c\", \"user.email=sample@sample.invalid\", \"-c\", \"commit.gpgsign=false\", \"commit\", \"-q\", \"-m\", \"committed while the run was going\"}} {\n\t\tif out, err := exec.Command(\"git\", append([]string{\"-C\", \"..\"}, args...)...).CombinedOutput(); err != nil {\n\t\t\tt.Fatalf(\"git %v: %v\\n%s\", args, err, out)\n\t\t}\n\t}\n}\n"

// rrRunTouched runs the entry in s like rrRun with wantWrite false, but lets
// the sample's tree gain the file touched and, when committed, change what
// lies below .git (the only changes the run may leave there, made by a test
// of the sample, not by the entry); home, TMPDIR and the cache base are
// checked as rrRun checks them.
func rrRunTouched(t *testing.T, s *sample, env map[string]string, touched string, committed bool, what string) *result {
	t.Helper()
	xdg := env["XDG_CACHE_HOME"]
	cacheBefore := snapshotTree(t, xdg)
	treeBefore := snapshotTree(t, s.dir)
	home := t.TempDir()
	cmd, full := startEntry(t, runSpec{dir: s.dir, env: env}, home)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start entry: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(4 * time.Minute):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		t.Fatalf("%s: entry did not finish within 4 minutes", what)
	}
	r := &result{stdout: []byte(stdout.String()), stderr: []byte(stderr.String()), home: home}
	r.exitCode, r.signaled, r.signal = waitStatus(err, cmd)
	empty := t.TempDir()
	assertLeftNothing(t, full, home, empty, snapshotTree(t, empty))
	treeAfter := snapshotTree(t, s.dir)
	if _, ok := treeAfter[touched]; !ok {
		t.Fatalf("%s: precondition: the sample's test did not write %s during the run", what, touched)
	}
	delete(treeAfter, touched)
	gitDir := filepath.Join(s.dir, ".git")
	underGit := func(p string) bool {
		return committed && (p == gitDir || strings.HasPrefix(p, gitDir+string(filepath.Separator)))
	}
	for p, v := range treeAfter {
		if underGit(p) {
			continue
		}
		if w, ok := treeBefore[p]; !ok || (w != v && v != "dir") {
			t.Errorf("%s: %s added or changed in the sample during the run; want only %s", what, p, touched)
		}
	}
	for p := range treeBefore {
		if _, ok := treeAfter[p]; !ok && !underGit(p) {
			t.Errorf("%s: %s removed from the sample during the run", what, p)
		}
	}
	checkMachine(t, r)
	rrCheckCache(t, xdg, cacheBefore, false, what)
	return r
}

// Intent 怎么做「全绿才记」「「跑」在三样都成立时走记账的路：……工作区就是检出头（没有没提交的改动，未跟踪的文件也算
// 改动）」; 他要什么「这张最坏的事是认错账——该红的被当成绿」. The working tree is shared by the
// sessions of a tree; a plain run takes minutes, and a record stands for the
// state the run was keyed on. A run during which the working tree stopped
// being the checkout's head ran on something other than what its key says
// (review code r2 M1: a change made after the key was taken was recorded and
// then stood on).
// Oracle: a clean commit whose sample has TestTouchesTheTreeWhenAsked, its
// flag set: the run runs, exits 0, and the test writes an untracked file
// into the working tree while the run is going — the run records nothing
// (the cache base is as it was). The file and the flag removed, the tree is
// the commit again: the run runs (no record to stand on) and records; the
// same run again stands on that record. Then, in a fresh cache base, the flag
// says commit: while the run is going the test writes the file and commits it, so the run ends on a
// clean working tree at a new head — it records nothing either, neither for
// the head it started at nor for the one it ended at (review r11 M1: a run
// that only checks for a clean tree when it ends, or takes its key only then,
// records a run of the one content as the other's). The flag removed, the
// new head runs and records; the same run again stands on that record.
//
//mingos:tier 2
func TestRunDuringWhichTheWorkingTreeChangedRecordsNothing(t *testing.T) {
	t.Parallel()
	flag := filepath.Join(t.TempDir(), "touch")
	s, _ := rrSample(t, map[string]string{
		"r/zz_touch_test.go":     rrTouchTest,
		"r/zz_touchflag_test.go": genConst("r", "touchFlag", flag),
	})
	shim, log := verdictGoShim(t)
	env := rrEnv(t.TempDir(), shim)
	if err := os.WriteFile(flag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	touched := filepath.Join(s.dir, "zz_touched.txt")
	during := rrRunTouched(t, s, env, touched, false, "a run during which the tree changed")
	verdictMustExit(t, during, 0, "a run during which the tree changed")
	calls := rrRan(t, during, log, 0, "a run during which the tree changed")

	rrRemove(t, s, "zz_touched.txt")
	if err := os.Remove(flag); err != nil {
		t.Fatal(err)
	}
	if out := s.git(t, "status", "--porcelain"); out != "" {
		t.Fatalf("precondition: the tree is not the commit again: %q", out)
	}
	clean := rrRun(t, s, env, true, "the clean commit after that run")
	verdictMustExit(t, clean, 0, "the clean commit after that run")
	calls = rrRan(t, clean, log, calls, "the clean commit after that run")
	again := rrRun(t, s, env, false, "the same run again")
	verdictMustExit(t, again, 0, "the same run again")
	rrStoodOn(t, again, log, calls, "the same run again")

	// A cache base of its own: the head is the one just recorded, and the
	// flag lies outside what the key covers, so on the first cache base the
	// run would stand on that record and start no test.
	env = rrEnv(t.TempDir(), shim)
	if err := os.WriteFile(flag, []byte("commit"), 0o644); err != nil {
		t.Fatal(err)
	}
	headBefore := s.git(t, "rev-parse", "HEAD")
	moved := rrRunTouched(t, s, env, touched, true, "a run during which a commit was made")
	verdictMustExit(t, moved, 0, "a run during which a commit was made")
	calls = rrRan(t, moved, log, calls, "a run during which a commit was made")
	if out := s.git(t, "status", "--porcelain"); out != "" || s.git(t, "rev-parse", "HEAD") == headBefore {
		t.Fatalf("precondition: the run did not end on a clean tree at a new head: status %q", out)
	}
	if err := os.Remove(flag); err != nil {
		t.Fatal(err)
	}
	newHead := rrRun(t, s, env, true, "the new head after that run")
	verdictMustExit(t, newHead, 0, "the new head after that run")
	calls = rrRan(t, newHead, log, calls, "the new head after that run")
	newAgain := rrRun(t, s, env, false, "the new head again")
	verdictMustExit(t, newAgain, 0, "the new head again")
	rrStoodOn(t, newAgain, log, calls, "the new head again")
}
