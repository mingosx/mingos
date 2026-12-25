//go:build linux || (unix && releasetests)

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The error codes the tests fix (each test names the ones it fixes; see
// the header of harness_test.go); --help must list each. The old publish's
// own (wrong_account, main_out_of_sync, not_main_head, verdict_failed) went
// with it (intent ①「`publish` 退役」; the guard and publish-draft took over
// what they guarded): their rows are gone, the new commands' are here.
var fixedCodes = []string{"usage", "unknown_commit", "no_word_list", "no_token", "forbidden_content", "tag_taken",
	"published_mismatch", "publish_incomplete", "publish_indeterminate", "confirmation_required",
	"wrong_actor", "not_main_ref", "not_run_commit", "not_on_main", "no_ci_gate",
	"release_damaged", "draft_unverified", "github_failed",
	"no_green_draft", "draft_mismatch", "sums_mismatch", "workflows_changed"}

// Intent 测什么「两个子命令各过命令接口的六类场景……码表进帮助」; 开发标准「3.5」(--version first, on
// stdout, exit 0, no side effect, before every gate).
// Oracle: --version prints one JSON object naming mingos-release with a
// version, exits 0, with the full environment and with nothing but PATH;
// gh is never called, the remote's refs and the main checkout are as
// before, no release directory appears.
//
//mingos:tier 2
func TestReleaseToolVersionNamesTheToolAndTouchesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	refs, checkout := w.remoteRefs(), w.tree(w.local)
	for name, env := range map[string][]string{
		"with everything": w.env(),
		"with PATH only":  {"PATH=/usr/bin:/bin"},
	} {
		t.Run(name, func(t *testing.T) {
			obj := w.run(env, "--version").ok(t)
			if str(t, obj, "version") == "" {
				t.Errorf("--version names no version: %s", obj["version"])
			}
		})
	}
	if cs := w.calls(); len(cs) != 0 {
		t.Errorf("--version called gh: %v", cs)
	}
	sameMap(t, "the remote's refs", refs, w.remoteRefs())
	sameMap(t, "the main checkout", checkout, w.tree(w.local))
	if exists(w.releaseDir()) {
		t.Errorf("--version made the release directory")
	}
}

// Intent 测什么「两个子命令各过命令接口的六类场景（……帮助的位置……），码表进帮助」; 开发标准「3.5」(-h and --help in
// the command's own arguments, before `--`, ahead of every check and side
// effect).
// Oracle: each spelling exits 0 with one JSON help object holding
// exit_codes, and nothing happens — publish-draft … --yes --help publishes
// nothing, draft … --help makes no draft, guard … --help reads nothing,
// build <head> --help builds nothing (the old publish's rows became the
// new commands': intent ①「`publish` 退役」); the document lists the exit
// codes 0, 1, 2 and at least one failure code in 3–125, and every error
// code fixed here.
//
//mingos:tier 2
func TestReleaseToolHelpComesFirstWhereverTheCommandTakesItAndDescribesTheCodes(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	refs, checkout := w.remoteRefs(), w.tree(w.local)
	head := w.seed.head
	dir := pdWriteDir(w, "release", pdRelease(head))
	sums := sha(pdRelease(head)["SHA256SUMS"])
	for _, args := range [][]string{
		{"--help"}, {"-h"}, {"build", "--help"}, {"build", "-h"},
		{"guard", "--help"}, {"draft", "-h"}, {"publish-draft", "--help"},
		{"build", head, "--help"},
		{"guard", "--stage", "draft", "-h", "--commit", head},
		{"draft", "--commit", head, "--tag", pdTag, "--from", dir, "--help"},
		{"publish-draft", "--commit", head, "--draft-id", "1001", "--sums", sums, "--yes", "--help"},
		{"publish-draft", "--dry-run", "-h", "--commit", head},
	} {
		obj := w.run(w.runnerEnv(head), args...).ok(t)
		if _, ok := obj["exit_codes"]; !ok {
			t.Errorf("%q printed no help document (no exit_codes): %s", args, mustJSON(obj))
		}
	}
	if cs := w.calls(); len(cs) != 0 {
		t.Errorf("asking for help called gh: %v", cs)
	}
	sameMap(t, "the remote's refs", refs, w.remoteRefs())
	sameMap(t, "the main checkout", checkout, w.tree(w.local))
	if exists(w.releaseDir()) {
		t.Errorf("asking for help built a release")
	}

	doc := toolHelp(t)
	var exits []int
	for _, c := range field[[]struct {
		Code int `json:"code"`
	}](t, doc, "exit_codes") {
		exits = append(exits, c.Code)
	}
	for _, c := range []int{0, 1, 2} {
		if !slices.Contains(exits, c) {
			t.Errorf("help's exit_codes %v lack %d", exits, c)
		}
	}
	if !slices.ContainsFunc(exits, func(c int) bool { return c >= 3 && c <= 125 }) {
		t.Errorf("help's exit_codes %v hold no failure code in 3–125", exits)
	}
	var codes []string
	for _, c := range field[[]struct {
		Code string `json:"code"`
	}](t, doc, "error_codes") {
		codes = append(codes, c.Code)
	}
	for _, c := range fixedCodes {
		if !slices.Contains(codes, c) {
			t.Errorf("help's error_codes %q lack %s", codes, c)
		}
	}
}

// Intent 测什么「两个子命令各过命令接口的六类场景（用法错、运行期错、帮助的位置、`--`……）」; 开发标准「3.6」(`--`
// ends the options; a switch takes no value; a non-list option given
// twice is an error; an option-like token not declared is refused) and
// 「3.2」(usage errors exit 2; a runtime error a registered failure code).
// Oracle: each usage error exits 2 with the code usage, calls no gh write,
// leaves the remote's refs, the main checkout and the release directory
// alone; the retired publish is an unknown command (intent ①); `build --
// --help` reads --help as the commit's name (a runtime error
// unknown_commit, not help); build of a commit that is not there is
// refused with unknown_commit, draft of a directory that is not there with
// release_damaged; `build -- <head>` builds and `publish-draft --k=v …
// --dry-run` reads its options as `--k v` (so the usage rows cannot pass
// on a tool without the new commands). The old publish's rows became the
// new commands'.
//
//mingos:tier 2
func TestReleaseToolRefusesABadCommandLineAndReportsRuntimeErrors(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	refs, checkout := w.remoteRefs(), w.tree(w.local)
	head := w.seed.head
	dir := pdWriteDir(w, "release", pdRelease(head))
	sums := sha(pdRelease(head)["SHA256SUMS"])
	for _, args := range [][]string{
		{}, {"--bogus"}, {"frob"},
		{"build"}, {"build", head, head}, {"build", "--bogus", head}, {"build", head, "--yes"},
		{"publish", head, "--dry-run"}, {"publish", head, "--yes"},
		{"guard"}, {"guard", "--stage", "draft"}, {"guard", "--stage", "draft", "--commit", head, "--stage", "publish"},
		{"guard", "--stage", "draft", "--commit", head, "--bogus"}, {"guard", "--stage", "draft", "--commit", head, head},
		{"draft", "--commit", head, "--tag", pdTag}, {"draft", "--", "--commit", head, "--tag", pdTag, "--from", dir},
		{"publish-draft", "--commit", head, "--draft-id", "1001", "--sums", sums, "--yes=no"},
		{"publish-draft", "--commit", head, "--draft-id", "1001", "--sums", sums, "--dry-run=true"},
		{"publish-draft", "--commit", head, "--draft-id", "1001", "--sums", sums, "--yes", "--yes"},
		{"publish-draft", "--commit", head, "--draft-id", "x", "--sums", sums, "--yes"},
	} {
		w.run(w.runnerEnv(head), args...).errorObject(t, "usage")
	}
	w.noWrites()
	sameMap(t, "the remote's refs", refs, w.remoteRefs())
	sameMap(t, "the main checkout", checkout, w.tree(w.local))
	if exists(w.releaseDir()) {
		t.Errorf("a usage error built a release")
	}

	missing := "0123456789abcdef0123456789abcdef01234567"
	w.run(w.env(), "build", "--", "--help").errorObject(t, "unknown_commit")
	w.run(w.env(), "build", missing).errorObject(t, "unknown_commit")
	w.run(w.runnerEnv(head), "draft", "--commit", head, "--tag", pdTag, "--from", filepath.Join(w.root, "no-such-dir")).errorObject(t, "release_damaged")
	w.noWrites()

	obj := w.run(w.env(), "build", "--", head).ok(t)
	if c := str(t, obj, "commit"); c != head {
		t.Errorf("build -- <head> built %s; want %s", c, head)
	}
	p := pdMakeReady(w, head)
	obj = w.run(w.runnerEnv(head), "publish-draft", "--commit="+head, fmt.Sprintf("--draft-id=%d", p.id), "--sums="+p.sums, "--dry-run").ok(t)
	if str(t, obj, "outcome") != "published" {
		t.Errorf("publish-draft with --k=v options: outcome %s; want published (a dry run)", obj["outcome"])
	}
	w.noWrites()
}

// Intent 测什么「两个子命令各过命令接口的六类场景（……断管、无人在场）」; 开发标准「3.1」(a reader gone away:
// a read-only call exits 0, a writing call finishes and exits by its real
// result) and 「3.7」(nothing waits on stdin when nobody is there).
// Oracle: stdout a pipe whose read end is closed — --help, --version and
// the read-only guard and publish-draft --dry-run exit 0; build exits 0
// with the release's files in place. stdin a pipe kept open and never
// written — build ends and builds, publish-draft with neither flag ends
// refused with confirmation_required, neither waiting on the input. (The
// old publish's rows became publish-draft's: intent ①.)
//
//mingos:tier 2
func TestReleaseToolBrokenPipeAndAnUnattendedStdinDoNotChangeTheResult(t *testing.T) {
	t.Parallel()
	closed := func(t *testing.T) *os.File {
		r, wr, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Close()
		t.Cleanup(func() { _ = wr.Close() })
		return wr
	}
	w := newWorld(t, "plain")
	w.ciRun(w.seed.head)
	p := pdMakeReady(w, w.seed.head)
	for _, args := range [][]string{{"--help"}, {"--version"}, {"guard", "--stage", "draft", "--commit", w.seed.head}, p.args("--dry-run"), {"build", w.seed.head}} {
		if r := w.runWith(runOpts{stdout: closed(t)}, w.runnerEnv(w.seed.head), args...); r.code != 0 {
			t.Errorf("%q with its reader gone exited %d; want 0\nstderr: %s", args, r.code, r.stderr)
		}
	}
	if n := names(dirFiles(t, w.releaseDir())); !slices.Equal(n, wantNames) {
		t.Errorf("build with its reader gone left %q; want %q", n, wantNames)
	}

	in, keep, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = keep.Close() })
	u := newWorld(t, "plain")
	u.runWith(runOpts{stdin: in}, u.env(), "build", u.seed.head).ok(t)
	q := pdMakeReady(u, u.seed.head)
	u.runWith(runOpts{stdin: in}, u.runnerEnv(u.seed.head), q.args()...).errorObject(t, "confirmation_required")
}

// Intent 怎么做「发版工具住 `tools/mingos-release`，在模块文件里登记成工具、`go tool mingos-release` 起」.
// Oracle: in the main checkout (a copy of this module), `go tool
// mingos-release --version` exits 0 and prints the tool's identity.
//
//mingos:tier 2
func TestGoToolStartsTheReleaseTool(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	r := w.runWith(runOpts{bin: goBin()}, w.env(), "tool", "mingos-release", "--version")
	r.ok(t)
}
