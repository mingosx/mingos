//go:build unix

package main

// Command-boundary tests of the verdict: `mingos-test verdict <commit>`
// judges one committed version — it takes the commit's content out of the
// repository into a copy, runs every test of every tier there, and when
// every selected test passed leaves a pass record, so the same content is
// recognised next time instead of run again.
//
// Each test starts the real entry against a sample committed into a
// throw-away git repository (newSample). The cache base is pointed at the
// test's own temporary directory through XDG_CACHE_HOME (intent:「判决的测试
// 一律把缓存基准指到测试的临时目录」), the private word list at a list the
// test writes itself, holding only meaningless made-up words.
//
// Contract this file reads, fixed by the tester:
//   - command: `verdict <commit>`, exactly one positional argument;
//   - records: regular files below <cache base>/mingos/test, one per record;
//     a record is a JSON object with min_reader_version, min_writer_version,
//     key, written (RFC 3339) and attempt;
//   - the verdict's summary (type "summary") carries an object "verdict":
//     commit, tree, reused, recorded, record_written, attempt, rerun_reason
//     ("", "expired", "broken" or "too_new"), records{path,source};
//     "broken" covers both a record file internal/record cannot read (its
//     problem "unparsable") and a readable record of another key found
//     where this key's record belongs;
//     its scope is full, tiers 1, 2 and 3;
//   - help (JSON) carries commands[{name}] with "verdict" and
//     formats[{name,version}] with the record format.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/tools/mingos-test/internal/record"
)

const verdictWordsVar = "MINGOS_FORBIDDEN_WORDS_FILE"

// verdictInfo is the summary's "verdict" object. Pointers tell a missing
// field from a zero one.
type verdictInfo struct {
	Commit        string  `json:"commit"`
	Tree          string  `json:"tree"`
	Reused        *bool   `json:"reused"`
	Recorded      *bool   `json:"recorded"`
	RecordWritten string  `json:"record_written"`
	Attempt       *int    `json:"attempt"`
	RerunReason   *string `json:"rerun_reason"`
	Records       *struct {
		Path   string `json:"path"`
		Source string `json:"source"`
	} `json:"records"`
}

// verdictOf reads the verdict object from the raw terminal line, which must
// be a summary carrying reused and recorded.
func verdictOf(t *testing.T, r *result) verdictInfo {
	t.Helper()
	if r.termType != "summary" {
		t.Fatalf("terminal line is %q, want a summary with a verdict object (exit %d):\n%s", r.termType, r.exitCode, r.terminal)
	}
	var s struct {
		Verdict *verdictInfo `json:"verdict"`
	}
	if err := json.Unmarshal(r.terminal, &s); err != nil {
		t.Fatalf("summary does not decode: %v\n%s", err, r.terminal)
	}
	if s.Verdict == nil {
		t.Fatalf("summary has no verdict object:\n%s", r.terminal)
	}
	if s.Verdict.Reused == nil || s.Verdict.Recorded == nil {
		t.Fatalf("verdict object lacks reused or recorded:\n%s", r.terminal)
	}
	return *s.Verdict
}

func (v verdictInfo) reused() bool   { return *v.Reused }
func (v verdictInfo) recorded() bool { return *v.Recorded }

func (v verdictInfo) attempt(t *testing.T, raw json.RawMessage) int {
	t.Helper()
	if v.Attempt == nil {
		t.Fatalf("verdict object has no attempt:\n%s", raw)
	}
	return *v.Attempt
}

func (v verdictInfo) rerunReason(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	if v.RerunReason == nil {
		t.Fatalf("verdict object has no rerun_reason:\n%s", raw)
	}
	return *v.RerunReason
}

func (v verdictInfo) written(t *testing.T, raw json.RawMessage) time.Time {
	t.Helper()
	w, err := time.Parse(time.RFC3339Nano, v.RecordWritten)
	if err != nil {
		t.Fatalf("record_written %q is not an RFC 3339 time: %v\n%s", v.RecordWritten, err, raw)
	}
	return w
}

// verdictWords writes a word list of made-up words and returns its path.
func verdictWords(t *testing.T, words ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "words")
	if err := os.WriteFile(p, []byte(strings.Join(words, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// verdictEnv is the environment every verdict here gets on top of the
// harness default: the cache base and the word list.
func verdictEnv(xdg, words string, more ...string) map[string]string {
	env := map[string]string{"XDG_CACHE_HOME": xdg, verdictWordsVar: words}
	for i := 0; i+1 < len(more); i += 2 {
		env[more[i]] = more[i+1]
	}
	return env
}

// verdictRun runs a verdict and checks what it did to the cache base
// (verdictCheckCache).
func verdictRun(t *testing.T, s *sample, env map[string]string, args ...string) *result {
	t.Helper()
	xdg := env["XDG_CACHE_HOME"]
	before := verdictSnapshot(t, xdg)
	r := runEntry(t, runSpec{dir: s.dir, args: append([]string{"verdict"}, args...), env: env})
	verdictCheckCache(t, xdg, before, r)
	return r
}

// verdictSnapshot records the whole cache base, directories included; a
// missing one is empty.
func verdictSnapshot(t *testing.T, xdg string) map[string]string {
	t.Helper()
	if xdg == "" {
		t.Fatal("a verdict here always gets XDG_CACHE_HOME")
	}
	return snapshotTree(t, xdg)
}

// verdictCheckCache: test standard 3.2「泄漏按单次运行的速率定罪」and 5.3「写入只限声明的
// 产物」, on every way a verdict ends. A verdict that recorded nothing
// (recorded false, or an error object: usage error, failure code) leaves
// the cache base exactly as it was, directories included; one that
// recorded adds or changes at most one regular file below mingos/test (the
// record; a record it replaced may be gone), creates no directory there
// beyond mingos and mingos/test themselves, and changes nothing else.
func verdictCheckCache(t *testing.T, xdg string, before map[string]string, r *result) {
	t.Helper()
	after := snapshotTree(t, xdg)
	recorded := false
	if r.termType == "summary" {
		var s struct {
			Verdict *struct {
				Recorded bool `json:"recorded"`
			} `json:"verdict"`
		}
		if json.Unmarshal(r.terminal, &s) == nil && s.Verdict != nil {
			recorded = s.Verdict.Recorded
		}
	}
	records := verdictRecordsDir(xdg)
	below := func(p string) bool { return strings.HasPrefix(p, records+string(filepath.Separator)) }
	var diff, written []string
	for p, v := range after {
		w, ok := before[p]
		switch {
		case ok && w == v:
		case recorded && (p == filepath.Join(xdg, "mingos") || p == records):
		case recorded && below(p) && v != "dir":
			written = append(written, p)
		default:
			diff = append(diff, "added or changed "+p)
		}
	}
	for p, v := range before {
		if _, ok := after[p]; !ok && !(recorded && below(p) && v != "dir") {
			diff = append(diff, "removed "+p)
		}
	}
	if len(written) > 1 {
		slices.Sort(written)
		diff = append(diff, fmt.Sprintf("%d files added or changed below mingos/test, want at most the one record: %v", len(written), written))
	}
	if len(diff) > 0 {
		slices.Sort(diff)
		t.Errorf("verdict (recorded %v, exit %d) changed the cache base %s outside what it may: %v", recorded, r.exitCode, xdg, diff)
	}
}

// verdictSample copies the verdict/green sample (plus gen) into a new
// repository and commits one more generated file naming the repository's
// directory, which its TestCopyIsNotTheOriginalRepository compares against.
func verdictSample(t *testing.T, gen map[string]string) *sample {
	t.Helper()
	s := newSample(t, "verdict/green", gen)
	verdictCommitOrigins(t, s, s.dir)
	return s
}

// verdictCommitOrigins writes, in s, the generated file listing dirs — each
// as given and as its real path, one per line — as the originals the copy
// must not be or lead back to, and commits it there.
func verdictCommitOrigins(t *testing.T, s *sample, dirs ...string) {
	t.Helper()
	var lines []string
	for _, d := range dirs {
		lines = append(lines, d)
		real, err := filepath.EvalSymlinks(d)
		if err != nil {
			t.Fatal(err)
		}
		if real != d {
			lines = append(lines, real)
		}
	}
	s.write(t, "v/zz_origin_test.go", genConst("v", "originRepos", strings.Join(lines, "\n")))
	s.git(t, "add", "-A")
	s.git(t, "commit", "-q", "-m", "where the originals are")
}

// verdictFiles lists the regular files below dir, relative to it; a missing
// dir holds none.
func verdictFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir && os.IsNotExist(err) {
				return filepath.SkipAll
			}
			return err
		}
		if d.Type().IsRegular() {
			rel, _ := filepath.Rel(dir, p)
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("listing %s: %v", dir, err)
	}
	slices.Sort(files)
	return files
}

// verdictRecords lists the record files below <xdg>/mingos/test.
func verdictRecords(t *testing.T, xdg string) []string {
	t.Helper()
	return verdictFiles(t, filepath.Join(xdg, "mingos", "test"))
}

func verdictRecordsDir(xdg string) string { return filepath.Join(xdg, "mingos", "test") }

// verdictGoShim puts a go in front of the real one that logs each call's
// arguments, one line per call, then becomes the real go.
func verdictGoShim(t *testing.T) (dir, log string) {
	t.Helper()
	dir = t.TempDir()
	log = filepath.Join(t.TempDir(), "go-calls")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> '%s'\nexec '%s' \"$@\"\n", log, goBin())
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, log
}

// verdictTestCalls counts the logged go calls whose subcommand is test.
func verdictTestCalls(t *testing.T, log string) int {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	n := 0
	for _, l := range strings.Split(string(data), "\n") {
		if f := strings.Fields(l); len(f) > 0 && f[0] == "test" {
			n++
		}
	}
	return n
}

func verdictMustExit(t *testing.T, r *result, want int, what string) {
	t.Helper()
	if r.signaled || r.exitCode != want {
		t.Fatalf("%s: exit %d (signaled %v); want %d\n%s", what, r.exitCode, r.signaled, want, r.terminal)
	}
}

// Intent 测什么「对一个已提交的版本下判决，跑全量、退 0、落一张记录」:「临时仓里一个全绿的提交，
// 判决退 0，缓存基准下多出一张记录，读数写明真跑、三档在选中范围里」; 怎么做「在那里跑全量
// （一、二、三档全选）——不取工作区的文件，也不在副本里留指回真仓库的 `.git`」「判决固定跑全量、
// 三档也跑」, 「取基准目录的小函数补缓存基准……回显来源」.
// Oracle: the sample's commit is all green, so a verdict must exit 0; the
// verdict object says it ran (not reused), recorded, first attempt, no rerun
// reason; it names the commit and tree git itself reports; the scope is
// full with tiers 1–3 and the tier-3 TestDeep passed;
// TestCopyIsNotTheOriginalRepository passed (the tests ran outside the
// original repository and git there leads nowhere into it) and
// TestModuleRootListsItsCommittedFiles passed (git works in the copy and
// knows the committed files, as the real repository's own tests need);
// exactly one
// record lies below <XDG>/mingos/test and nothing else below <XDG>; the
// records directory and its source echo XDG_CACHE_HOME. Positive control
// for the go shim used by the reuse test: this run's log holds a go test.
//
//mingos:tier 2
func TestVerdictOnACommittedGreenVersionRunsEverythingAndLeavesOneRecord(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	xdg := t.TempDir()
	shim, log := verdictGoShim(t)
	env := verdictEnv(xdg, verdictWords(t, "zqvfakeone", "zqvfaketwo"), "PATH", shim+":"+childPath())
	r := verdictRun(t, s, env, "HEAD")
	verdictMustExit(t, r, 0, "verdict HEAD on a green commit")
	v := verdictOf(t, r)
	if v.reused() || !v.recorded() {
		t.Errorf("reused %v, recorded %v; want a real run that recorded\n%s", v.reused(), v.recorded(), r.terminal)
	}
	if a := v.attempt(t, r.terminal); a != 1 {
		t.Errorf("attempt %d; want 1", a)
	}
	if why := v.rerunReason(t, r.terminal); why != "" {
		t.Errorf("rerun_reason %q; want \"\" on a first verdict", why)
	}
	if want := s.git(t, "rev-parse", "HEAD"); v.Commit != want {
		t.Errorf("verdict commit %q; want %q (HEAD)", v.Commit, want)
	}
	if want := s.git(t, "rev-parse", "HEAD^{tree}"); v.Tree != want {
		t.Errorf("verdict tree %q; want %q (HEAD^{tree})", v.Tree, want)
	}
	if v.Records == nil || v.Records.Path != verdictRecordsDir(xdg) || v.Records.Source != "XDG_CACHE_HOME" {
		t.Errorf("verdict records %+v; want path %s from XDG_CACHE_HOME", v.Records, verdictRecordsDir(xdg))
	}
	sum := r.summary(t)
	if !sum.Scope.Full || !slices.Equal(sum.Scope.Tiers, []int{1, 2, 3}) {
		t.Errorf("scope %+v; want full with tiers [1 2 3]", sum.Scope)
	}
	for _, name := range []string{"TestValue", "TestValueAgain", "TestDeep", "TestCopyIsNotTheOriginalRepository", "TestModuleRootListsItsCommittedFiles"} {
		sum.mustOutcomeIn(t, s.pkg("v"), name, "pass")
	}
	if recs := verdictRecords(t, xdg); len(recs) != 1 {
		t.Errorf("records below %s: %v; want exactly one", verdictRecordsDir(xdg), recs)
	}
	for _, f := range verdictFiles(t, xdg) {
		if !strings.HasPrefix(f, filepath.Join("mingos", "test")+string(filepath.Separator)) {
			t.Errorf("the verdict wrote %s below the cache base, outside mingos/test", f)
		}
	}
	if n := verdictTestCalls(t, log); n == 0 {
		t.Errorf("control: the go shim logged no go test call for a verdict that ran; the shim is not in use, so the reuse test's \"no test started\" would prove nothing")
	}
}

// Intent 测什么「同一个版本再判一次……认记录退 0、读数写明是复用的」:「第二次判同一个提交不起
// 任何测试进程、退 0，读数写明复用与那张记录的时刻」; 「改一个字再提交，判决重跑」:「在上一个
// 提交上改一个被测文件再提交，判决真跑；只改提交说明、内容不变的另一个提交认同一张记录」; 怎么做
// 「通过记录的键：候选提交的树对象号……种子不进键」「环境白名单里各值」(and test standard 5.2
// 「键也不多盖」).
// Oracle: the same content judged again — under another TMPDIR (the harness
// gives each run a fresh one, and the -exec layer gives each test program
// its own, so the caller's never reaches a test), with a variable outside
// the whitelist added, and with a fresh random seed — is recognised: exit
// 0, reused, the record time equal to the one the first verdict wrote, the
// pass count of the first run equal to what it selected; the go shim logs
// no go test for it, and still one record. A commit that changes only the
// message has a new id and the same tree: recognised. A commit that changes
// one character of a tested file's comment: run for real, a second record.
//
//mingos:tier 2
func TestVerdictOfTheSameContentIsRecognisedAndAChangedOneRunsAgain(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	xdg := t.TempDir()
	shim, log := verdictGoShim(t)
	words := verdictWords(t, "zqvfakeone")
	env := verdictEnv(xdg, words, "PATH", shim+":"+childPath())

	first := verdictRun(t, s, env, "HEAD")
	verdictMustExit(t, first, 0, "first verdict")
	fv := verdictOf(t, first)
	if fv.reused() || !fv.recorded() {
		t.Fatalf("first verdict: reused %v, recorded %v; want a real run that recorded\n%s", fv.reused(), fv.recorded(), first.terminal)
	}
	firstWritten := fv.written(t, first.terminal)
	firstSum := first.summary(t)
	callsAfterFirst := verdictTestCalls(t, log)
	if callsAfterFirst == 0 {
		t.Fatalf("control: the go shim logged no go test call for the first verdict, which ran; the shim is not in use, so \"no test started\" below would prove nothing")
	}

	again := verdictEnv(xdg, words, "PATH", shim+":"+childPath(), "ZQV_UNRELATED", "zqvunrelatedvalue")
	second := verdictRun(t, s, again, "HEAD")
	verdictMustExit(t, second, 0, "same commit judged again")
	sv := verdictOf(t, second)
	if !sv.reused() {
		t.Errorf("same commit judged again: reused false; want the record recognised\n%s", second.terminal)
	}
	if w := sv.written(t, second.terminal); !w.Equal(firstWritten) {
		t.Errorf("reused record_written %v; want the time the first verdict wrote it, %v", w, firstWritten)
	}
	secondSum := second.summary(t)
	if secondSum.Counts.Passed != firstSum.Counts.Passed || secondSum.Counts.Passed != secondSum.Counts.Selected || secondSum.Counts.Passed == 0 {
		t.Errorf("reused counts %+v; want passed = selected = the first run's passed (%d)", secondSum.Counts, firstSum.Counts.Passed)
	}
	if n := verdictTestCalls(t, log); n != callsAfterFirst {
		t.Errorf("the recognised verdict started go test %d more time(s); want none", n-callsAfterFirst)
	}
	if recs := verdictRecords(t, xdg); len(recs) != 1 {
		t.Errorf("records after the reuse: %v; want still one", recs)
	}

	tree := s.git(t, "rev-parse", "HEAD^{tree}")
	s.git(t, "commit", "-q", "--allow-empty", "-m", "only the message differs")
	msgOnly := verdictRun(t, s, env, "HEAD")
	verdictMustExit(t, msgOnly, 0, "commit with only a new message")
	mv := verdictOf(t, msgOnly)
	if want := s.git(t, "rev-parse", "HEAD"); mv.Commit != want || mv.Commit == fv.Commit {
		t.Errorf("message-only commit: verdict commit %q; want the new commit %q (not the first %q)", mv.Commit, want, fv.Commit)
	}
	if mv.Tree != tree {
		t.Errorf("message-only commit: tree %q; want the unchanged %q", mv.Tree, tree)
	}
	if !mv.reused() {
		t.Errorf("message-only commit: reused false; want the same record recognised\n%s", msgOnly.terminal)
	}

	s.write(t, "v/v.go", "// Package v is the code the verdict samples test.\npackage v\n\n// Value is what the tests check!\nfunc Value() int { return 1 }\n")
	s.git(t, "commit", "-q", "-am", "one character more in a comment")
	changed := verdictRun(t, s, env, "HEAD")
	verdictMustExit(t, changed, 0, "commit with one character changed")
	cv := verdictOf(t, changed)
	if cv.reused() || !cv.recorded() {
		t.Errorf("changed content: reused %v, recorded %v; want a real run that recorded\n%s", cv.reused(), cv.recorded(), changed.terminal)
	}
	if recs := verdictRecords(t, xdg); len(recs) != 2 {
		t.Errorf("records after judging changed content: %v; want two", recs)
	}
}

// Intent 测什么「在工作目录里留一处没提交的改动，判决不受它影响」:「工作区里留一处会让测试失败的
// 未提交改动，判决仍按提交的内容跑、退 0；反过来提交里有失败、工作区里修好了，判决仍退 1」;
// 怎么做「不取工作区的文件」.
// Oracle: the committed content alone decides. Green commit, broken working
// tree (a tracked tested file changed so TestValue fails, plus an untracked
// test file that always fails): exit 0. Broken commit, working tree fixed:
// exit 1, TestValue failed.
//
//mingos:tier 2
func TestVerdictJudgesTheCommitNotTheWorkingTree(t *testing.T) {
	t.Parallel()
	words := verdictWords(t, "zqvfakeone")

	green := verdictSample(t, nil)
	green.write(t, "v/v.go", "package v\n\nfunc Value() int { return 2 }\n")
	green.write(t, "v/zz_untracked_test.go", "package v\n\nimport \"testing\"\n\nfunc TestUntrackedAlwaysFails(t *testing.T) { t.Fatal(\"untracked\") }\n")
	r := verdictRun(t, green, verdictEnv(t.TempDir(), words), "HEAD")
	verdictMustExit(t, r, 0, "green commit, broken working tree")

	broken := verdictSample(t, nil)
	broken.write(t, "v/v.go", "package v\n\nfunc Value() int { return 2 }\n")
	broken.git(t, "commit", "-q", "-am", "break Value")
	broken.write(t, "v/v.go", "package v\n\nfunc Value() int { return 1 }\n")
	b := verdictRun(t, broken, verdictEnv(t.TempDir(), words), "HEAD")
	verdictMustExit(t, b, 1, "broken commit, working tree fixed")
	b.summary(t).mustOutcomeIn(t, broken.pkg("v"), "TestValue", "fail")
}

// Intent 测什么「故意弄坏一条测试再提交，判决退 1、不落记录」:「判决退 1、点名那一条，缓存基准下
// 没有新记录；再判一次照样真跑」; 怎么做「只复用通过：判决全过才落记录」.
// Oracle: TestValue fails on the commit, so exit 1 naming it; no record
// below <XDG>/mingos/test and recorded false; the second verdict of the same
// commit runs again (reused false) and exits 1 again.
//
//mingos:tier 2
func TestVerdictOnABrokenCommitExitsOneAndRecordsNothing(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	s.write(t, "v/v.go", "package v\n\nfunc Value() int { return 2 }\n")
	s.git(t, "commit", "-q", "-am", "break Value")
	xdg := t.TempDir()
	env := verdictEnv(xdg, verdictWords(t, "zqvfakeone"))
	for i := 1; i <= 2; i++ {
		r := verdictRun(t, s, env, "HEAD")
		verdictMustExit(t, r, 1, fmt.Sprintf("verdict %d of a broken commit", i))
		r.summary(t).mustOutcomeIn(t, s.pkg("v"), "TestValue", "fail")
		v := verdictOf(t, r)
		if v.reused() || v.recorded() {
			t.Errorf("verdict %d: reused %v, recorded %v; want a real run that recorded nothing", i, v.reused(), v.recorded())
		}
		if recs := verdictRecords(t, xdg); len(recs) != 0 {
			t.Errorf("verdict %d of a broken commit left records %v", i, recs)
		}
	}
}

// verdictRunRawEnv runs a verdict like runEntry, with extra raw entries
// appended to the environment (the harness drops empty values; this keeps
// them).
func verdictRunRawEnv(t *testing.T, s *sample, env map[string]string, extra []string, args ...string) *result {
	t.Helper()
	home := t.TempDir()
	cmd, full := startEntry(t, runSpec{dir: s.dir, args: append([]string{"verdict"}, args...), env: env}, home)
	cmd.Env = append(cmd.Env, extra...)
	xdg := env["XDG_CACHE_HOME"]
	cacheBefore := verdictSnapshot(t, xdg)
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
	verdictCheckCache(t, xdg, cacheBefore, r)
	return r
}

// Intent 他要什么「私有词表没给的那次判决不算通过」; 测什么「不给私有词表时判决不算通过」:「不给词表时
// 判决不退 0、不落记录」.
// Oracle: the commit is all green, so only the word list differs between
// the rows and the control. The variable unset, set empty (counts as not
// given), or naming a file that does not exist: no test outcome can stand
// for the verdict, so it is not processed — a registered failure code
// (3–125, in the code table; not 0, 1 or 2) — with no record, and the
// terminal line names the variable the caller has to give. Control:
// the same commit with a word list exits 0 and leaves one record.
//
//mingos:tier 2
func TestVerdictWithoutTheWordListIsNotAPass(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	rows := []struct {
		name  string
		env   map[string]string
		extra []string
	}{
		{"variable not given", map[string]string{verdictWordsVar: ""}, nil},
		{"variable given empty", map[string]string{verdictWordsVar: ""}, []string{verdictWordsVar + "="}},
		{"variable names a file that does not exist", map[string]string{verdictWordsVar: filepath.Join(t.TempDir(), "no-such-list")}, nil},
	}
	for _, row := range rows {
		xdg := t.TempDir()
		env := map[string]string{"XDG_CACHE_HOME": xdg}
		for k, v := range row.env {
			env[k] = v
		}
		r := verdictRunRawEnv(t, s, env, row.extra, "HEAD")
		t.Run(row.name, func(t *testing.T) { assertRegisteredFailure(t, r) })
		if recs := verdictRecords(t, xdg); len(recs) != 0 {
			t.Errorf("%s: records %v; want none", row.name, recs)
		}
		if !strings.Contains(string(r.terminal), verdictWordsVar) {
			t.Errorf("%s: the terminal line does not name %s:\n%s", row.name, verdictWordsVar, r.terminal)
		}
	}
	xdg := t.TempDir()
	ok := verdictRun(t, s, verdictEnv(xdg, verdictWords(t, "zqvfakeone")), "HEAD")
	verdictMustExit(t, ok, 0, "control: the same commit with a word list")
	if recs := verdictRecords(t, xdg); len(recs) != 1 {
		t.Errorf("control: records %v; want one", recs)
	}
}

// Intent 测什么「不给私有词表时判决不算通过」:「给了词表 A 落的记录，换成内容不同的词表 B 时不认、
// 重跑」; 怎么做「通过记录的键……环境白名单里各值的指纹（不落明文）、私有词表内容的指纹」; 他要什么
// 「通过记录的键要含私有词表的内容」.
// Oracle: one path, content A then B then A again: A runs and records, B is
// not recognised (the key follows the content, not the path), A again is
// recognised (B's record did not replace A's). One more directory at the end
// of PATH, a whitelisted variable: not recognised. Then no file below <XDG>
// holds any word of A or B, the word list's path, the extra PATH
// directory's name or the GOCACHE value.
//
//mingos:tier 2
func TestVerdictKeyCoversTheWordListContentAndWhitelistedValuesInFingerprintsOnly(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	xdg := t.TempDir()
	wordsA := []string{"zqvfakeone", "zqvfaketwo"}
	wordsB := []string{"zqvfakethree"}
	list := verdictWords(t, wordsA...)
	env := verdictEnv(xdg, list)
	write := func(words []string) {
		if err := os.WriteFile(list, []byte(strings.Join(words, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	judge := func(what string, env map[string]string, wantReused bool) {
		t.Helper()
		r := verdictRun(t, s, env, "HEAD")
		verdictMustExit(t, r, 0, what)
		if v := verdictOf(t, r); v.reused() != wantReused {
			t.Errorf("%s: reused %v; want %v\n%s", what, v.reused(), wantReused, r.terminal)
		}
	}
	judge("word list A", env, false)
	write(wordsB)
	judge("word list B at the same path", env, false)
	write(wordsA)
	judge("word list A again", env, true)

	extra := filepath.Join(t.TempDir(), "zqvextrapathdir")
	if err := os.Mkdir(extra, 0o755); err != nil {
		t.Fatal(err)
	}
	withPath := verdictEnv(xdg, list, "PATH", childPath()+":"+extra)
	judge("one more directory at the end of PATH", withPath, false)

	// The main session's ruling that replaced [裁] 2026-12-15 12:58: go's
	// settings in the key are GOVERSION, GOOS, GOARCH and the whole of
	// go env -changed -json, asked with the caller's environment as it came
	// (before the entry adds what it sets afresh each run). A build tag
	// given through the environment's GOFLAGS is such a setting.
	withFlags := verdictEnv(xdg, list, "GOFLAGS", "-tags=zqvtag")
	judge("GOFLAGS=-tags=zqvtag given", withFlags, false)
	judge("GOFLAGS left out again: the default record is still there", env, true)

	// The other half of the same ruling: what go env -w writes, in go's own
	// settings file (GOENV), takes part in the key too; the same file twice
	// is the same environment and is recognised.
	goenv := filepath.Join(t.TempDir(), "goenv")
	writeGoEnv := func(flags string) {
		if err := os.WriteFile(goenv, []byte("GOFLAGS="+flags+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	withGoEnv := verdictEnv(xdg, list, "GOENV", goenv)
	writeGoEnv("-tags=zqvenvone")
	judge("GOENV file setting GOFLAGS=-tags=zqvenvone", withGoEnv, false)
	judge("the same GOENV file again", withGoEnv, true)
	writeGoEnv("-tags=zqvenvtwo")
	judge("the same GOENV path now setting GOFLAGS=-tags=zqvenvtwo", withGoEnv, false)

	secrets := append(append([]string{list, "zqvextrapathdir", shared.cache, "zqvtag", "zqvenvone", "zqvenvtwo", goenv}, wordsA...), wordsB...)
	if real, err := filepath.EvalSymlinks(goenv); err == nil && real != goenv {
		secrets = append(secrets, real) // the GOENV file's path, as given and as its real path
	}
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

// verdictEditJSON returns data with field set to value (JSON-encoded).
func verdictEditJSON(t *testing.T, data []byte, field string, value any) []byte {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("the record is not a JSON object: %v\n%s", err, data)
	}
	if _, ok := m[field]; !ok {
		t.Fatalf("the record has no field %q:\n%s", field, data)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	m[field] = raw
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type verdictFileID struct {
	ino   uint64
	mtime int64
	data  string
}

func verdictIdentity(t *testing.T, path string) verdictFileID {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("no inode for %s", path)
	}
	return verdictFileID{ino: uint64(st.Ino), mtime: fi.ModTime().UnixNano(), data: string(data)}
}

// Intent 测什么「把记录删掉，下一次照常重跑」:「删掉记录后判决真跑；记录被截断或改坏时丢弃重跑；记录
// 格式版本比本程序新的不删、不认、重跑」; 「有期限（7 天）」; 怎么做「记录坏了丢弃重跑，格式版本比本
// 程序新的只读不删」「读数……写明这一次是复用还是真跑……真跑的是第几趟」(test standard 7.1「重跑过
// 的，另带这是第几趟、为什么重跑」).
// Oracle: one verdict writes a record; each row then starts from a fresh
// cache base holding a changed copy of it at the same relative path
// (changed through the published fields). Deleted: a first run again
// (attempt 1, no rerun reason), recorded. Cut in half, or keyed to another
// key: run again, reason "broken", exit 0, and the next verdict recognises
// the record it wrote instead. Written 8 days ago: run again, reason
// "expired", attempt 2. Written 6 days ago: recognised. Written by a newer
// format (writer version 99; reader and writer version 99): run again,
// exit 0, reason "too_new", and that file — its bytes, inode and
// modification time — is left exactly as it was.
//
//mingos:tier 2
func TestVerdictDoesNotTrustARecordThatIsGoneBrokenExpiredOrNewer(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	words := verdictWords(t, "zqvfakeone")
	seed := t.TempDir()
	first := verdictRun(t, s, verdictEnv(seed, words), "HEAD")
	verdictMustExit(t, first, 0, "the verdict that writes the record")
	recs := verdictRecords(t, seed)
	if len(recs) != 1 {
		t.Fatalf("records after the first verdict: %v; want one", recs)
	}
	rel := recs[0]
	orig, err := os.ReadFile(filepath.Join(verdictRecordsDir(seed), rel))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rows := []struct {
		name       string
		data       []byte // nil: no record at all
		reused     bool
		reason     string
		attempt    int  // checked when not reused and non-zero
		untouched  bool // the file must stay exactly as it was
		recognised bool // a further verdict recognises what this one left
	}{
		{name: "record deleted", data: nil, reason: "", attempt: 1, recognised: true},
		{name: "record cut in half", data: orig[:len(orig)/2], reason: "broken", recognised: true},
		{name: "record keyed to another key", data: verdictEditJSON(t, orig, "key", "zqv-not-this-key"), reason: "broken", recognised: true},
		{name: "record written 8 days ago", data: verdictEditJSON(t, orig, "written", now.Add(-8*24*time.Hour).Format(time.RFC3339)), reason: "expired", attempt: 2},
		{name: "record written 6 days ago", data: verdictEditJSON(t, orig, "written", now.Add(-6*24*time.Hour).Format(time.RFC3339)), reused: true},
		{name: "record written by a newer writer version", data: verdictEditJSON(t, orig, "min_writer_version", 99), reason: "too_new", untouched: true},
		{name: "record needing a newer reader", data: verdictEditJSON(t, verdictEditJSON(t, orig, "min_writer_version", 99), "min_reader_version", 99), reason: "too_new", untouched: true},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			xdg := t.TempDir()
			path := filepath.Join(verdictRecordsDir(xdg), rel)
			var before verdictFileID
			if row.data != nil {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, row.data, 0o644); err != nil {
					t.Fatal(err)
				}
				before = verdictIdentity(t, path)
			}
			env := verdictEnv(xdg, words)
			r := verdictRun(t, s, env, "HEAD")
			verdictMustExit(t, r, 0, row.name)
			v := verdictOf(t, r)
			if v.reused() != row.reused {
				t.Fatalf("reused %v; want %v\n%s", v.reused(), row.reused, r.terminal)
			}
			if row.reused {
				return
			}
			if why := v.rerunReason(t, r.terminal); why != row.reason {
				t.Errorf("rerun_reason %q; want %q", why, row.reason)
			}
			if row.attempt != 0 {
				if a := v.attempt(t, r.terminal); a != row.attempt {
					t.Errorf("attempt %d; want %d", a, row.attempt)
				}
			}
			if row.untouched {
				if after := verdictIdentity(t, path); after != before {
					t.Errorf("the newer-format record was touched: before inode %d mtime %d, after inode %d mtime %d, bytes equal %v",
						before.ino, before.mtime, after.ino, after.mtime, before.data == after.data)
				}
			}
			if row.recognised {
				if !v.recorded() {
					t.Errorf("recorded false; want the run to leave a record")
				}
				again := verdictRun(t, s, env, "HEAD")
				verdictMustExit(t, again, 0, row.name+", judged once more")
				if av := verdictOf(t, again); !av.reused() {
					t.Errorf("judged once more: reused false; want the record the rerun wrote recognised\n%s", again.terminal)
				}
			}
		})
	}
}

// Intent 测什么「选中零条」:「候选里一条测试都没有时判决不退 0、不落记录」; 怎么做「判决全过才落记录，
// 有失败、有没处理完、选中零条、开关关着的测试不为空的都不落、不算通过」.
// Oracle: each row's commit has nothing failing, so only the named reason
// keeps it from being a pass: no test at all (its terminal line carries the
// code table's nothing_selected), a test behind a switch whose variable is
// not given, a test that skips itself. Each: not exit 0, no
// record, and when a verdict object is there, recorded false. Control: the
// switch row with its variable given exits 0.
//
//mingos:tier 2
func TestVerdictThatSelectedNothingOrLeftTestsOutRecordsNothing(t *testing.T) {
	t.Parallel()
	words := verdictWords(t, "zqvfakeone")
	switchTest := "package v\n\nimport \"testing\"\n\n// TestBehindASwitch is off unless ZQV_SWITCH is given.\n//\n//mingos:switch ZQV_SWITCH\nfunc TestBehindASwitch(t *testing.T) {}\n"
	skipTest := "package v\n\nimport \"testing\"\n\nfunc TestSkipsItself(t *testing.T) { t.Skip(\"this case skips itself\") }\n"
	rows := []struct {
		name     string
		sample   *sample
		wantCode string // the terminal line's code, when the row pins one
	}{
		{"commit without any test", newSample(t, "verdict/notests", nil), "nothing_selected"},
		{"test behind a switch that is off", verdictSample(t, map[string]string{"v/zz_switch_test.go": switchTest}), ""},
		{"test that skips itself", verdictSample(t, map[string]string{"v/zz_skip_test.go": skipTest}), ""},
	}
	for _, row := range rows {
		xdg := t.TempDir()
		r := verdictRun(t, row.sample, verdictEnv(xdg, words), "HEAD")
		if r.signaled || r.exitCode == 0 {
			t.Errorf("%s: exit %d (signaled %v); want a verdict that is not a pass\n%s", row.name, r.exitCode, r.signaled, r.terminal)
		}
		if recs := verdictRecords(t, xdg); len(recs) != 0 {
			t.Errorf("%s: records %v; want none", row.name, recs)
		}
		var top map[string]json.RawMessage
		_ = json.Unmarshal(r.terminal, &top)
		if row.wantCode != "" {
			if got := rawString(top["code"]); got != row.wantCode {
				t.Errorf("%s: terminal code %q; want %q (the code table's name for this failure)\n%s", row.name, got, row.wantCode, r.terminal)
			}
		}
		if _, has := top["verdict"]; r.termType == "summary" && has {
			if v := verdictOf(t, r); v.recorded() {
				t.Errorf("%s: recorded true; want false", row.name)
			}
		}
	}
	xdg := t.TempDir()
	on := verdictRun(t, rows[1].sample, verdictEnv(xdg, words, "ZQV_SWITCH", "on"), "HEAD")
	verdictMustExit(t, on, 0, "control: the switch row with ZQV_SWITCH given")
}

// Intent 怎么做「命令面怎么叫由树定，判据是 AI 照 `go`、`git` 的惯例一猜就中，写进 `--help`」
// 「记录的格式由测试入口发布格式说明与样本、在自描述里报出」; 「判决固定跑全量」; dev standard 3.2
// (用法错退 2; 参数合法但指的对象不存在按运行期错), 3.5 (help 先于一切、自描述报出拥有的格式及版本).
// Oracle: the command definition alone rejects a verdict with no commit,
// with two, or with a test name after the commit (a verdict selects
// nothing): exit 2, one error line. A well-formed commit id that does not
// exist, and a directory that is no git repository, are runtime errors:
// a registered failure code, no record. `verdict --help` exits 0 with the
// help document; the top-level help lists the verdict command and the
// record format with the name and version internal/record defines.
//
//mingos:tier 2
func TestVerdictCommandLineAndSelfDescription(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	words := verdictWords(t, "zqvfakeone")
	for _, args := range [][]string{{}, {"HEAD", "HEAD"}, {"HEAD", "TestValue"}} {
		r := verdictRun(t, s, verdictEnv(t.TempDir(), words), args...)
		if r.signaled || r.exitCode != 2 {
			t.Errorf("verdict %v: exit %d (signaled %v); want 2\n%s", args, r.exitCode, r.signaled, r.terminal)
		}
		if r.termType != "error" || len(r.lines) != 1 {
			t.Errorf("verdict %v: want exactly one line, an error object; got %d line(s), terminal %q", args, len(r.lines), r.termType)
		}
	}

	xdg := t.TempDir()
	missing := verdictRun(t, s, verdictEnv(xdg, words), "0123456789abcdef0123456789abcdef01234567")
	assertRegisteredFailure(t, missing)
	if recs := verdictRecords(t, xdg); len(recs) != 0 {
		t.Errorf("verdict of a commit that does not exist left records %v", recs)
	}
	notRepo := &sample{dir: t.TempDir()}
	assertRegisteredFailure(t, verdictRun(t, notRepo, verdictEnv(t.TempDir(), words), "HEAD"))

	readHelp(t, "verdict", "--help")

	r := runEntryRaw(t, runSpec{dir: t.TempDir(), args: []string{"--help"}})
	verdictMustExit(t, r, 0, "--help")
	var h struct {
		Commands []struct {
			Name string `json:"name"`
		} `json:"commands"`
		Formats []struct {
			Name    string `json:"name"`
			Version int    `json:"version"`
		} `json:"formats"`
	}
	if err := json.Unmarshal(r.stdout, &h); err != nil {
		t.Fatalf("--help stdout is not one JSON object: %v\n%s", err, r.stdout)
	}
	if !slices.ContainsFunc(h.Commands, func(c struct {
		Name string `json:"name"`
	}) bool {
		return c.Name == "verdict"
	}) {
		t.Errorf("help commands %+v lack verdict", h.Commands)
	}
	found := false
	for _, f := range h.Formats {
		if f.Name == record.FormatName {
			found = true
			if f.Version != record.FormatVersion {
				t.Errorf("help reports format %s version %d; want %d", f.Name, f.Version, record.FormatVersion)
			}
		}
	}
	if !found {
		t.Errorf("help formats %+v lack %s", h.Formats, record.FormatName)
	}
}

// Intent 他要什么「「跑」照旧能用、照旧不写记录」; 测什么「「跑」照旧能用、照旧不写记录」:「「跑」跑
// 完缓存基准下没有新记录，读数与第一张一致」.
// Oracle: the green sample run the usual way (no verdict) with the cache
// base pointed at an empty directory: exit 0 (its readings are the ones the
// existing tests check) and the directory is still empty.
//
//mingos:tier 2
func TestRunStillWritesNoRecord(t *testing.T) {
	t.Parallel()
	s := newSample(t, "green", nil)
	xdg := t.TempDir()
	r := runEntry(t, runSpec{dir: s.dir, env: map[string]string{"XDG_CACHE_HOME": xdg}})
	verdictMustExit(t, r, 0, "a plain run")
	if snap := snapshotTree(t, xdg); len(snap) != 1 {
		var left []string
		for p := range snap {
			if p != xdg {
				left = append(left, p)
			}
		}
		slices.Sort(left)
		t.Errorf("a plain run left %v below the cache base (directories count)", left)
	}
}

// Intent 怎么做「候选由调用方点名一个提交（主会话照旧先把主干并进意图分支，再点名并入后的那个提交），
// 入口不自己并主干」「不取工作区的文件」; 读数「写明……哪个提交」(test standard 7.1). Real verdicts run
// in a linked worktree, whose .git is a file.
// Oracle: in a linked worktree of the sample, commit c1 (green), then c2
// (Value broken), so HEAD is c2. Naming c1 by its full id judges c1's own
// content: exit 0, and both the verdict object's commit and the summary's
// top-level commit are c1. Naming HEAD judges c2: exit 1, commit c2. The
// summary's fingerprint follows the candidate's content, not the working
// tree: c1 judged with the worktree clean and again with it dirty gives the
// same non-empty fingerprint; c2's differs (those verdicts each get their
// own cache base, so each one runs). In one cache base, naming c1 (records),
// then c2 (exit 1, not reused: c1's record does not stand for it), then c1
// again (reused): the record follows the named commit. Every verdict's
// tree is the named commit's own tree. The worktree's directory is listed
// among the originals the copy must not lead back to.
//
//mingos:tier 2
func TestVerdictJudgesTheNamedCommitFromALinkedWorktree(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	dir := filepath.Join(t.TempDir(), "linked")
	s.git(t, "worktree", "add", "-q", "-b", "linked", dir)
	if fi, err := os.Lstat(filepath.Join(dir, ".git")); err != nil || fi.IsDir() {
		t.Fatalf("precondition: %s/.git should be a file in a linked worktree (%v)", dir, err)
	}
	wt := &sample{dir: dir, module: s.module}
	verdictCommitOrigins(t, wt, s.dir, dir)
	wt.write(t, "v/v.go", "// Package v is the code the verdict samples test.\npackage v\n\n// Value is what the tests check, in the linked worktree.\nfunc Value() int { return 1 }\n")
	wt.git(t, "commit", "-q", "-am", "green, in the linked worktree")
	c1 := wt.git(t, "rev-parse", "HEAD")
	wt.write(t, "v/v.go", "package v\n\nfunc Value() int { return 2 }\n")
	wt.git(t, "commit", "-q", "-am", "break Value, in the linked worktree")
	c2 := wt.git(t, "rev-parse", "HEAD")
	words := verdictWords(t, "zqvfakeone")

	trees := map[string]string{c1: wt.git(t, "rev-parse", c1+"^{tree}"), c2: wt.git(t, "rev-parse", c2+"^{tree}")}
	shared := t.TempDir() // one cache base for the sequence below
	judgeIn := func(xdg, what, name string, wantExit int, wantCommit string) (string, verdictInfo) {
		t.Helper()
		r := verdictRun(t, wt, verdictEnv(xdg, words), name)
		verdictMustExit(t, r, wantExit, what)
		v := verdictOf(t, r)
		if v.Commit != wantCommit {
			t.Errorf("%s: verdict commit %q; want %q", what, v.Commit, wantCommit)
		}
		if v.Tree != trees[wantCommit] {
			t.Errorf("%s: verdict tree %q; want %q, the tree of the named commit", what, v.Tree, trees[wantCommit])
		}
		sum := r.summary(t)
		if sum.Commit != wantCommit {
			t.Errorf("%s: summary commit %q; want %q, the judged commit", what, sum.Commit, wantCommit)
		}
		if sum.Fingerprint == "" {
			t.Errorf("%s: summary has no fingerprint:\n%s", what, r.terminal)
		}
		return sum.Fingerprint, v
	}
	judge := func(what, name string, wantExit int, wantCommit string) string {
		t.Helper()
		fp, _ := judgeIn(t.TempDir(), what, name, wantExit, wantCommit)
		return fp
	}

	// One cache base: the record follows the named commit.
	if _, v := judgeIn(shared, "c1 named, first in one cache base", c1, 0, c1); v.reused() || !v.recorded() {
		t.Errorf("c1 named first: reused %v, recorded %v; want a real run that recorded", v.reused(), v.recorded())
	}
	if _, v := judgeIn(shared, "c2 named next, same cache base", c2, 1, c2); v.reused() {
		t.Errorf("c2 named after c1 in the same cache base: reused true; c1's record must not stand for c2")
	}
	if _, v := judgeIn(shared, "c1 named again, same cache base", c1, 0, c1); !v.reused() {
		t.Errorf("c1 named again: reused false; want its record recognised")
	}

	clean := judge("c1 named by its id, worktree clean", c1, 0, c1)
	judge("HEAD (c2)", "HEAD", 1, c2)
	other := judge("c2 named by its id", c2, 1, c2)
	wt.write(t, "v/v.go", "package v\n\nfunc Value() int { return 3 }\n")
	dirty := judge("c1 named by its id, worktree dirty", c1, 0, c1)
	if dirty != clean {
		t.Errorf("fingerprint of c1 with the worktree dirty %q differs from clean %q; it must follow the commit", dirty, clean)
	}
	if other == clean {
		t.Errorf("c1 and c2 differ in content but share the fingerprint %q", clean)
	}
}

// Intent 怎么做「候选由调用方点名一个提交」; 「命令面……判据是 AI 照 `go`、`git` 的惯例一猜就中」:
// a caller names a commit the ways git takes one.
// Oracle: git itself — `git rev-parse <name>^{commit}` gives the full id of
// each name. In one cache base, the commit named by its full id records;
// named then by a 7-character short id, by a branch and by a tag, the
// verdict's commit is that same full id each time, and each is recognised.
//
//mingos:tier 2
func TestVerdictTakesTheWaysGitNamesACommit(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	full := s.git(t, "rev-parse", "HEAD")
	s.git(t, "branch", "zqvbranch")
	s.git(t, "tag", "zqvtag-v1")
	env := verdictEnv(t.TempDir(), verdictWords(t, "zqvfakeone"))
	first := verdictRun(t, s, env, full)
	verdictMustExit(t, first, 0, "named by its full id")
	if v := verdictOf(t, first); v.Commit != full || !v.recorded() {
		t.Fatalf("named by its full id: commit %q, recorded %v; want %q, recorded", v.Commit, v.recorded(), full)
	}
	for _, name := range []string{full[:7], "zqvbranch", "zqvtag-v1"} {
		if got := s.git(t, "rev-parse", name+"^{commit}"); got != full {
			t.Fatalf("precondition: git rev-parse %s gives %s, not %s", name, got, full)
		}
		r := verdictRun(t, s, env, name)
		verdictMustExit(t, r, 0, "named as "+name)
		v := verdictOf(t, r)
		if v.Commit != full {
			t.Errorf("named as %s: verdict commit %q; want the full id %q", name, v.Commit, full)
		}
		if !v.reused() {
			t.Errorf("named as %s: reused false; the same commit's record must be recognised", name)
		}
	}
}
