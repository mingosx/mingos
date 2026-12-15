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
	"os/exec"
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

// verdictMustRefuse checks a verdict refused with the error code want:
// a registered failure code, an error object carrying want, no record (the
// cache base comparison of verdictRun covers the rest of the cache base).
func verdictMustRefuse(t *testing.T, r *result, xdg, want, what string) {
	t.Helper()
	if r.termType != "error" {
		t.Errorf("%s: terminal line is %q; want an error object with code %q (exit %d)\n%s", what, r.termType, want, r.exitCode, r.terminal)
	} else {
		var e struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(r.terminal, &e)
		if e.Code != want {
			t.Errorf("%s: error code %q; want %q\n%s", what, e.Code, want, r.terminal)
		}
	}
	t.Run(what, func(t *testing.T) { assertRegisteredFailure(t, r) })
	if recs := verdictRecords(t, xdg); len(recs) != 0 {
		t.Errorf("%s: records %v; want none", what, recs)
	}
}

// The main session's ruling (replacing intent 测什么「在工作目录里留一处没提交的改动，判决不受
// 它影响」for the working tree): 「判决要在候选提交的干净检出里跑……报出时带稳定的 code，判决不算
// 通过」; 怎么做「不取工作区的文件」.
// Oracle: a working tree that is not clean (git status --porcelain shows a
// tracked file changed, a change only staged, or an untracked file; ignored
// files do not count) refuses the verdict: error code dirty_worktree, a
// registered failure code, no record, the cache base unchanged. A broken
// commit whose working tree fixes it is refused the same way. An ignored
// file in the working tree — a test that always fails, kept out by the
// committed .gitignore — leaves the tree clean: the verdict runs on the
// commit alone and exits 0. And the other way round: a commit whose test
// reads a fixture the commit lacks, with that fixture (ignored) in the
// working tree, exits 1 and records nothing (review r5 L4).
//
//mingos:tier 2
func TestVerdictRefusesAWorkingTreeThatIsNotClean(t *testing.T) {
	t.Parallel()
	words := verdictWords(t, "zqvfakeone")
	failing := "package v\n\nimport \"testing\"\n\nfunc TestAlwaysFails(t *testing.T) { t.Fatal(\"not committed\") }\n"
	rows := []struct {
		name  string
		dirty func(s *sample)
	}{
		{"tracked file changed", func(s *sample) {
			s.write(t, "v/v.go", "package v\n\nfunc Value() int { return 2 }\n")
		}},
		{"change only staged", func(s *sample) {
			s.write(t, "v/v.go", "package v\n\nfunc Value() int { return 2 }\n")
			s.git(t, "add", "v/v.go")
		}},
		{"one untracked file", func(s *sample) {
			s.write(t, "v/zz_untracked_test.go", failing)
		}},
		{"broken commit, working tree fixes it", func(s *sample) {
			s.write(t, "v/v.go", "package v\n\nfunc Value() int { return 2 }\n")
			s.git(t, "commit", "-q", "-am", "break Value")
			s.write(t, "v/v.go", "package v\n\nfunc Value() int { return 1 }\n")
		}},
	}
	for _, row := range rows {
		s := verdictSample(t, nil)
		row.dirty(s)
		if s.git(t, "status", "--porcelain") == "" {
			t.Fatalf("%s: precondition: git status --porcelain shows nothing", row.name)
		}
		xdg := t.TempDir()
		verdictMustRefuse(t, verdictRun(t, s, verdictEnv(xdg, words), "HEAD"), xdg, "dirty_worktree", row.name)
	}

	// The other direction: the commit fails by itself (its test reads a
	// fixture the commit lacks); the fixture, kept out by .gitignore, lies
	// in the working tree, which still counts as clean. Only the commit
	// counts: exit 1, no record.
	fixtureTest := "package v\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n// TestReadsItsFixture needs fixture.txt next to it.\nfunc TestReadsItsFixture(t *testing.T) {\n\tif _, err := os.ReadFile(\"fixture.txt\"); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n"
	fx := verdictSample(t, map[string]string{".gitignore": "v/fixture.txt\n", "v/zz_fixture_test.go": fixtureTest})
	fx.write(t, "v/fixture.txt", "only in the working tree\n")
	if out := fx.git(t, "status", "--porcelain"); out != "" {
		t.Fatalf("precondition: the ignored fixture should leave git status --porcelain empty; got %q", out)
	}
	fxCache := t.TempDir()
	fr := verdictRun(t, fx, verdictEnv(fxCache, words), "HEAD")
	verdictMustExit(t, fr, 1, "the commit lacks the fixture an ignored file in the working tree supplies")
	fr.summary(t).mustOutcomeIn(t, fx.pkg("v"), "TestReadsItsFixture", "fail")
	if recs := verdictRecords(t, fxCache); len(recs) != 0 {
		t.Errorf("ignored fixture: records %v; want none", recs)
	}

	s := verdictSample(t, map[string]string{".gitignore": "v/zz_ignored_test.go\n"})
	s.write(t, "v/zz_ignored_test.go", failing)
	if out := s.git(t, "status", "--porcelain"); out != "" {
		t.Fatalf("precondition: an ignored file should leave git status --porcelain empty; got %q", out)
	}
	xdg := t.TempDir()
	r := verdictRun(t, s, verdictEnv(xdg, words), "HEAD")
	verdictMustExit(t, r, 0, "ignored failing test left in the working tree")
	if v := verdictOf(t, r); v.reused() {
		t.Errorf("ignored file: reused true; want a real run")
	}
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
	return verdictRunWith(t, "", s, env, extra, args...)
}

// verdictRunWith is verdictRunRawEnv with another entry program than the
// harness's when bin is not empty.
func verdictRunWith(t *testing.T, bin string, s *sample, env map[string]string, extra []string, args ...string) *result {
	t.Helper()
	home := t.TempDir()
	cmd, full := startEntry(t, runSpec{dir: s.dir, args: append([]string{"verdict"}, args...), env: env}, home)
	if bin != "" {
		cmd.Path, cmd.Args[0] = bin, bin
	}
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
// 入口不自己并主干」「不取工作区的文件」, with the main session's ruling 「判决要在候选提交的干净检出里
// 跑……报出时带稳定的 code，判决不算通过」; 读数「写明……哪个提交」(test standard 7.1). Real
// verdicts run in a linked worktree, whose .git is a file.
// Oracle: in a linked worktree of the sample, commit c1 (green), then c2
// (Value broken). With c2 checked out, naming c1 is refused: error code
// not_at_candidate, a registered failure code, no record. In one cache
// base, each verdict after checking out the commit it names (detached, the
// tree clean): c1 by its full id records, exit 0; c2 by its full id exits 1
// and is not reused (c1's record does not stand for it); HEAD at c2 exits
// 1; c1 again is reused. Every verdict's commit — the verdict object's and
// the summary's top-level one — is the named commit, its tree that commit's
// tree; the summary's fingerprint is non-empty and differs between c1 and
// c2. The worktree's directory is listed among the originals the copy must
// not lead back to.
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

	refused := t.TempDir()
	verdictMustRefuse(t, verdictRun(t, wt, verdictEnv(refused, words), c1), refused, "not_at_candidate", "c1 named while c2 is checked out")

	trees := map[string]string{c1: wt.git(t, "rev-parse", c1+"^{tree}"), c2: wt.git(t, "rev-parse", c2+"^{tree}")}
	shared := t.TempDir() // one cache base for the sequence below
	judge := func(what, at, name string, wantExit int, wantCommit string) (string, verdictInfo) {
		t.Helper()
		wt.git(t, "checkout", "-q", "--detach", at)
		if out := wt.git(t, "status", "--porcelain"); out != "" {
			t.Fatalf("%s: precondition: the checkout of %s is not clean: %q", what, at, out)
		}
		r := verdictRun(t, wt, verdictEnv(shared, words), name)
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

	fp1, v := judge("c1 named, first in one cache base", c1, c1, 0, c1)
	if v.reused() || !v.recorded() {
		t.Errorf("c1 named first: reused %v, recorded %v; want a real run that recorded", v.reused(), v.recorded())
	}
	fp2, v := judge("c2 named next, same cache base", c2, c2, 1, c2)
	if v.reused() {
		t.Errorf("c2 named after c1 in the same cache base: reused true; c1's record must not stand for c2")
	}
	judge("HEAD at c2", c2, "HEAD", 1, c2)
	if _, v := judge("c1 named again, same cache base", c1, c1, 0, c1); !v.reused() {
		t.Errorf("c1 named again: reused false; want its record recognised")
	}
	if fp1 == fp2 {
		t.Errorf("c1 and c2 differ in content but share the fingerprint %q", fp1)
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

// Added after code review r1 (高-1). Intent 怎么做「通过记录的键……」; test standard 5.2「键盖住
// 测试真读的全部输入——内容……、命令、环境与工具链」and 5.3「超了该档的时限——处理完，结论不好」.
// Oracle: the time limit decides outcomes, so a verdict judged under a
// wider one cannot stand for a verdict under the default limits. In one
// cache base, `verdict --timeout 1h <c>` on a green commit either refuses
// the option (exit 2: the verdict does not take it) or judges (exit 0);
// either way the plain `verdict <c>` after it must not reuse that record.
//
//mingos:tier 2
func TestVerdictUnderAWiderTimeLimitDoesNotStandForTheDefault(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	commit := s.git(t, "rev-parse", "HEAD")
	env := verdictEnv(t.TempDir(), verdictWords(t, "zqvfakeone"))
	wide := verdictRun(t, s, env, "--timeout", "1h", commit)
	if wide.signaled || (wide.exitCode != 0 && wide.exitCode != 2) {
		t.Fatalf("verdict --timeout 1h: exit %d (signaled %v); want 2 (option refused) or 0 (judged)\n%s", wide.exitCode, wide.signaled, wide.terminal)
	}
	plain := verdictRun(t, s, env, commit)
	verdictMustExit(t, plain, 0, "plain verdict after the --timeout one")
	if v := verdictOf(t, plain); v.reused() {
		t.Errorf("the default verdict reused the record a verdict under --timeout 1h wrote; the time limit decides outcomes and must take part in the key (or the option must be refused)\n%s", plain.terminal)
	}
}

// Added after code review r1 (低-2). Dev standard 1.2「观测值与推算值分开标来源」and test
// standard 7.1/7.2 (the readings say what ran; totals compare across runs):
// a reused verdict reports what the run behind its record observed, not
// values made up on the spot.
// Oracle: the first verdict runs and records; its summary's seed and its
// platform_excluded list (non-empty: the sample holds a test built only on
// Windows) are what was observed. The verdict reusing that record reports
// the same seed and the same number of platform-excluded tests.
// Parallelism is not pinned.
//
//mingos:tier 2
func TestVerdictReusedReportsTheSeedAndExclusionsOfTheRunBehindItsRecord(t *testing.T) {
	t.Parallel()
	winOnly := "//go:build windows\n\npackage v\n\nimport \"testing\"\n\n// TestOnlyOnWindows is built only on Windows.\nfunc TestOnlyOnWindows(t *testing.T) {}\n"
	s := verdictSample(t, map[string]string{"v/zz_windows_test.go": winOnly})
	env := verdictEnv(t.TempDir(), verdictWords(t, "zqvfakeone"))
	read := func(r *result) (string, int) {
		t.Helper()
		var x struct {
			Seed             json.RawMessage   `json:"seed"`
			PlatformExcluded []json.RawMessage `json:"platform_excluded"`
		}
		if err := json.Unmarshal(r.terminal, &x); err != nil {
			t.Fatalf("summary does not decode: %v\n%s", err, r.terminal)
		}
		return strings.TrimSpace(string(x.Seed)), len(x.PlatformExcluded)
	}
	first := verdictRun(t, s, env, "HEAD")
	verdictMustExit(t, first, 0, "first verdict")
	if v := verdictOf(t, first); v.reused() || !v.recorded() {
		t.Fatalf("first verdict: reused %v, recorded %v; want a real run that recorded", v.reused(), v.recorded())
	}
	seed, excluded := read(first)
	if excluded == 0 {
		t.Fatalf("precondition: the first verdict lists no platform-excluded test; the sample's Windows-only test should be there\n%s", first.terminal)
	}
	again := verdictRun(t, s, env, "HEAD")
	verdictMustExit(t, again, 0, "reusing verdict")
	if v := verdictOf(t, again); !v.reused() {
		t.Fatalf("second verdict: reused false; want the record recognised")
	}
	gotSeed, gotExcluded := read(again)
	if gotSeed != seed {
		t.Errorf("reused verdict reports seed %s; the run behind its record ran with %s — a seed nothing ran with cannot replay anything", gotSeed, seed)
	}
	if gotExcluded != excluded {
		t.Errorf("reused verdict lists %d platform-excluded tests; the run behind its record listed %d", gotExcluded, excluded)
	}
}

// Added after code review r1 (低-3, mutation M5 left green). Intent 怎么做「通过记录
// 的键：候选提交的树对象号（整个模块的内容……）」; test standard 5.2 (the key covers
// what the tests read, and is not wider).
// Oracle: one repository, two modules a/ and b/, each all green. The
// verdict given in a/ records; the same commit judged in b/ judges another
// module, so it is not recognised; the same commit judged from a/p/, a
// directory inside module a, is the same module and is recognised — the key
// follows the module the verdict runs, not where the command was typed.
//
//mingos:tier 2
func TestVerdictKeyFollowsTheModuleNotTheDirectoryItIsGivenIn(t *testing.T) {
	t.Parallel()
	root := projectRoot(t)
	gomod := func(m string) string {
		return fmt.Sprintf("module %s\n\ngo 1.27\n\nrequire %s v0.0.0\n\nreplace %s => %q\n", m, moduleImportPath, moduleImportPath, root)
	}
	s := newSample(t, "verdict/twomod", map[string]string{
		"a/go.mod": gomod("sample.invalid/verdict/twomod/a"),
		"b/go.mod": gomod("sample.invalid/verdict/twomod/b"),
	})
	commit := s.git(t, "rev-parse", "HEAD")
	env := verdictEnv(t.TempDir(), verdictWords(t, "zqvfakeone"))
	in := func(rel string) *sample { return &sample{dir: filepath.Join(s.dir, rel), module: s.module} }

	a := verdictRun(t, in("a"), env, commit)
	verdictMustExit(t, a, 0, "verdict in a/")
	if v := verdictOf(t, a); v.reused() || !v.recorded() {
		t.Fatalf("verdict in a/: reused %v, recorded %v; want a real run that recorded", v.reused(), v.recorded())
	}
	b := verdictRun(t, in("b"), env, commit)
	verdictMustExit(t, b, 0, "verdict in b/")
	if v := verdictOf(t, b); v.reused() {
		t.Errorf("verdict in b/ reused the record of module a; another module's tests are not the same content judged")
	}
	sub := verdictRun(t, in(filepath.Join("a", "p")), env, commit)
	verdictMustExit(t, sub, 0, "verdict in a/p/")
	if v := verdictOf(t, sub); !v.reused() {
		t.Errorf("verdict in a/p/, inside module a: reused false; the same module and commit must be recognised wherever in the module it is given")
	}
}

// Added after code review r1 (mutation M9 left green). Intent 怎么做「入口用 `git
// archive` 一类只读的取法把这个提交的内容放进一个临时目录，在那里跑全量」; 他要什么「对一个已提交
// 的版本下判决」: the copy must be the commit's content, all of it.
// Oracle: each row's commit holds a test that fails on the commit's true
// content and that git archive would hide or change: a failing test file
// marked export-ignore (left out of an archive), and a test file marked
// export-subst whose placeholder fails the test as committed and is
// rewritten by an archive. Judged on the true content each fails, so the
// verdict must not exit 0 and must record nothing; a verdict judged green
// was judged on a copy that is not the commit.
//
//mingos:tier 2
func TestVerdictDoesNotJudgeACopyThatGitArchiveChanged(t *testing.T) {
	t.Parallel()
	words := verdictWords(t, "zqvfakeone")
	ignored := "package v\n\nimport \"testing\"\n\n// TestLeftOutOfAnArchive fails on the commit's content.\nfunc TestLeftOutOfAnArchive(t *testing.T) { t.Fatal(\"part of the commit\") }\n"
	subst := "package v\n\nimport (\n\t\"strings\"\n\t\"testing\"\n)\n\n// placeholder is rewritten by git archive under export-subst.\nconst placeholder = \"$Format:%H$\"\n\n// TestPlaceholderAsCommitted fails while the placeholder is as committed.\nfunc TestPlaceholderAsCommitted(t *testing.T) {\n\tif strings.Contains(placeholder, \"Format:\") {\n\t\tt.Fatal(\"the placeholder is as committed\")\n\t}\n}\n"
	rows := []struct {
		name string
		gen  map[string]string
	}{
		{"failing test file marked export-ignore", map[string]string{
			".gitattributes": "v/zz_ignored_test.go export-ignore\n", "v/zz_ignored_test.go": ignored}},
		{"test file marked export-subst", map[string]string{
			".gitattributes": "v/zz_subst_test.go export-subst\n", "v/zz_subst_test.go": subst}},
	}
	for _, row := range rows {
		s := verdictSample(t, row.gen)
		xdg := t.TempDir()
		r := verdictRun(t, s, verdictEnv(xdg, words), "HEAD")
		if r.signaled || r.exitCode == 0 {
			t.Errorf("%s: exit %d (signaled %v); the commit's own content fails, want a verdict that is not a pass\n%s", row.name, r.exitCode, r.signaled, r.terminal)
		}
		if recs := verdictRecords(t, xdg); len(recs) != 0 {
			t.Errorf("%s: records %v; want none", row.name, recs)
		}
	}
}

// Added after code review r1. Intent 他要什么「过了就落一张通过记录」; dev standard
// 3.2「失败绝不退 0」, 1.4 (a probe that fails is loud, not "no record").
// Oracle: XDG_CACHE_HOME names a regular file, so the records directory
// cannot even be looked into: the look-up fails before any test runs (this
// is what it covers — a record that cannot be written after a green run,
// and reading it back, are left to code review, as the tester ruled). The
// commit is all green; such a verdict is not exit 0, recorded is not true,
// and the file is left as it was (the cache-base comparison of verdictRun).
//
//mingos:tier 2
func TestVerdictWhoseRecordsCannotBeLookedUpIsNotAPass(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	xdg := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(xdg, []byte("zqv not a directory\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := verdictRun(t, s, verdictEnv(xdg, verdictWords(t, "zqvfakeone")), "HEAD")
	if r.signaled || r.exitCode == 0 {
		t.Errorf("verdict with no place for its record: exit %d (signaled %v); want not 0\n%s", r.exitCode, r.signaled, r.terminal)
	}
	var top map[string]json.RawMessage
	_ = json.Unmarshal(r.terminal, &top)
	if _, has := top["verdict"]; r.termType == "summary" && has {
		if v := verdictOf(t, r); v.recorded() {
			t.Errorf("recorded true, though no record could be written")
		}
	}
}

// Added after code review r1 (中-1, the verdict half). Dev standard 3.1「结果完整
// 交割之后才退出」and 3.2「失败绝不退 0」; intent 测什么「`--help`、`--version` 往 stdout 写失败
// ……不退 0」 with [裁] 2026-12-15 12:36 (one rule for every output that cannot be
// written; a broken pipe stays the exception).
// Oracle: the verdict is reused (a first verdict recorded), so all it has to
// do is write its readings; with stdout opened read-only every write fails
// with EBADF — the first line already — and the verdict must end with a
// registered failure code (3–125, in the code table), not 0. What this
// covers is "no write gets through"; a summary that alone fails to be
// written after the first line went out is left to code review. Each run
// is checked like every other: the fake home, the sample tree and TMPDIR
// are left as they were. Control: the same reuse to a writable file
// exits 0.
//
//mingos:tier 2
func TestReusedVerdictThatCannotWriteAnyOutputDoesNotExitZero(t *testing.T) {
	t.Parallel()
	s := verdictSample(t, nil)
	env := verdictEnv(t.TempDir(), verdictWords(t, "zqvfakeone"))
	verdictMustExit(t, verdictRun(t, s, env, "HEAD"), 0, "the verdict that records")
	runTo := func(f *os.File) int {
		t.Helper()
		home := t.TempDir()
		cmd, full := startEntry(t, runSpec{dir: s.dir, args: []string{"verdict", "HEAD"}, env: env}, home)
		before := snapshotTree(t, s.dir)
		cmd.Stdout = f
		var stderr strings.Builder
		cmd.Stderr = &stderr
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
			t.Fatalf("verdict did not finish within 4 minutes")
		}
		code, signaled, sig := waitStatus(err, cmd)
		if signaled {
			t.Fatalf("verdict was killed by %v", sig)
		}
		assertLeftNothing(t, full, home, s.dir, before)
		return code
	}
	p := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ro, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	code := runTo(ro)
	assertRegisteredFailure(t, &result{exitCode: code, terminal: json.RawMessage(`"stdout was read-only"`)})

	w, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if c := runTo(w); c != 0 {
		t.Errorf("control: the reused verdict to a writable file exited %d; want 0", c)
	}
}

// verdictCopySource copies what building the entry needs from this module —
// go.mod, shared/ and tools/, without any .git (file or directory) and
// without testdata — into a new directory and returns it.
func verdictCopySource(t *testing.T) string {
	t.Helper()
	src := projectRoot(t)
	dst := filepath.Join(t.TempDir(), "src")
	copyFile := func(from, to string) {
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	copyFile(filepath.Join(src, "go.mod"), filepath.Join(dst, "go.mod"))
	for _, top := range []string{"shared", "tools"} {
		err := filepath.WalkDir(filepath.Join(src, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Name() == ".git" || (d.IsDir() && d.Name() == "testdata") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() {
				rel, _ := filepath.Rel(src, p)
				copyFile(p, filepath.Join(dst, rel))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("copying %s: %v", top, err)
		}
	}
	return dst
}

// verdictBuildEntry builds the entry from src to out, with the same
// settings every time.
func verdictBuildEntry(t *testing.T, src, out string) []byte {
	t.Helper()
	cmd := exec.Command(goBin(), "build", "-trimpath", "-buildvcs=false", "-ldflags=-s", "-o", out, "./tools/mingos-test/cmd/mingos-test")
	cmd.Dir = src
	cmd.Env = []string{"PATH=" + childPath(), "GOCACHE=" + shared.cache, "GOTOOLCHAIN=local", "GOPROXY=off", "TMPDIR=" + t.TempDir()}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the entry from %s: %v\n%s", src, err, out)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// verdictBuildInfo is what go version -m reports about a program.
func verdictBuildInfo(t *testing.T, bin string) string {
	t.Helper()
	cmd := exec.Command(goBin(), "version", "-m", bin)
	cmd.Env = []string{"PATH=" + childPath(), "GOCACHE=" + shared.cache, "GOTOOLCHAIN=local", "HOME=" + t.TempDir()}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go version -m %s: %v", bin, err)
	}
	return string(out)
}

// The main session's ruling [裁] 14:15: the entry's identity takes part in the
// key, read from its content (code review r1 高-2: an entry built from other
// code judged a commit and the usual entry reused its record; review r5 M1:
// a key holding the entry's path or its build information cannot tell two
// such entries apart). Test standard 5.2「键盖住……命令、环境与工具链」.
// Oracle: two copies of this module's source (go.mod, shared/, tools/; no
// .git), B differing from A in one string the program uses at run time
// (help's summary); both built with the same settings (-trimpath
// -buildvcs=false, the same ldflags) to the same path. The test first
// checks the two programs differ in bytes and go version -m reports the
// same build information for both. A at that path judges a green commit and
// records; B rebuilt over the same path judges the same commit in the same
// cache base: not reused. A rebuilt over it again (the same bytes as
// before): its record is recognised.
//
//mingos:tier 2
func TestVerdictKeyCoversTheEntryProgramItself(t *testing.T) {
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
	infoA := verdictBuildInfo(t, bin)

	s := verdictSample(t, nil)
	env := verdictEnv(t.TempDir(), verdictWords(t, "zqvfakeone"))
	first := verdictRunWith(t, bin, s, env, nil, "HEAD")
	verdictMustExit(t, first, 0, "entry A")
	if v := verdictOf(t, first); v.reused() || !v.recorded() {
		t.Fatalf("entry A: reused %v, recorded %v; want a real run that recorded", v.reused(), v.recorded())
	}

	bytesB := verdictBuildEntry(t, srcB, bin)
	if string(bytesA) == string(bytesB) {
		t.Fatalf("precondition: entries A and B have the same bytes")
	}
	if infoB := verdictBuildInfo(t, bin); infoB != infoA {
		t.Fatalf("precondition: go version -m differs between A and B, so they differ in more than their bytes:\nA:\n%s\nB:\n%s", infoA, infoB)
	}
	other := verdictRunWith(t, bin, s, env, nil, "HEAD")
	verdictMustExit(t, other, 0, "entry B at the same path")
	if v := verdictOf(t, other); v.reused() {
		t.Errorf("entry B, at A's path with A's build settings, reused the record entry A wrote; the program that judges must take part in the key by its content")
	}

	if again := verdictBuildEntry(t, srcA, bin); string(again) != string(bytesA) {
		t.Fatalf("precondition: rebuilding A did not give the same bytes")
	}
	back := verdictRunWith(t, bin, s, env, nil, "HEAD")
	verdictMustExit(t, back, 0, "entry A again")
	if v := verdictOf(t, back); !v.reused() {
		t.Errorf("entry A again: reused false; want its own record recognised")
	}
}
