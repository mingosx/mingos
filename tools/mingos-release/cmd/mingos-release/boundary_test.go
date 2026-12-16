//go:build unix

package main

import (
	"os"
	"slices"
	"testing"
)

// The error codes this harness fixes (see the header of harness_test.go);
// --help must list each.
var fixedCodes = []string{"usage", "unknown_commit", "no_word_list", "no_token", "main_out_of_sync", "not_main_head",
	"verdict_failed", "forbidden_content", "tag_taken", "published_mismatch", "publish_incomplete", "confirmation_required"}

// Intent 测什么「两个子命令各过命令接口的六类场景……码表进帮助」; 开发标准「3.5」(--version first, on
// stdout, exit 0, no side effect, before every gate).
// Oracle: --version prints one JSON object naming mingos-release with a
// version, exits 0, with the full environment and with nothing but PATH;
// gh is never called, the remote's refs and the main checkout are as
// before, no release directory appears.
//
//mingos:tier 2
func TestReleaseToolVersionNamesTheToolAndTouchesNothing(t *testing.T) {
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
// exit_codes, and nothing happens — publish <head> --yes --help publishes
// nothing, build <head> --help builds nothing; the document lists the exit
// codes 0, 1, 2 and at least one failure code in 3–125, and every error
// code fixed here.
//
//mingos:tier 2
func TestReleaseToolHelpComesFirstWhereverTheCommandTakesItAndDescribesTheCodes(t *testing.T) {
	w := newWorld(t, "plain")
	refs, checkout := w.remoteRefs(), w.tree(w.local)
	for _, args := range [][]string{
		{"--help"}, {"-h"}, {"build", "--help"}, {"build", "-h"}, {"publish", "--help"}, {"publish", "-h"},
		{"build", w.seed.head, "--help"}, {"publish", w.seed.head, "--yes", "--help"}, {"publish", "--dry-run", "-h", w.seed.head},
	} {
		obj := w.run(w.env(), args...).ok(t)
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
// alone; `build -- --help` reads --help as the commit's name (a runtime
// error unknown_commit, not help); build and publish of a commit that is
// not there are refused with unknown_commit; `build -- <head>` builds.
//
//mingos:tier 2
func TestReleaseToolRefusesABadCommandLineAndReportsRuntimeErrors(t *testing.T) {
	w := newWorld(t, "plain")
	refs, checkout := w.remoteRefs(), w.tree(w.local)
	head := w.seed.head
	for _, args := range [][]string{
		{}, {"--bogus"}, {"frob"},
		{"build"}, {"build", head, head}, {"build", "--bogus", head}, {"build", head, "--yes"},
		{"publish"}, {"publish", head, "--yes=no"}, {"publish", head, "--yes", "--yes"}, {"publish", head, "--dry-run=true"},
		{"publish", "--", head, "--yes"}, {"publish", head, "--bogus", "--yes"},
	} {
		w.run(w.env(), args...).errorObject(t, "usage")
	}
	if ws := writes(w.calls()); len(ws) != 0 {
		t.Errorf("usage errors made gh write calls: %v", ws)
	}
	sameMap(t, "the remote's refs", refs, w.remoteRefs())
	sameMap(t, "the main checkout", checkout, w.tree(w.local))
	if exists(w.releaseDir()) {
		t.Errorf("a usage error built a release")
	}

	missing := "0123456789abcdef0123456789abcdef01234567"
	w.run(w.env(), "build", "--", "--help").errorObject(t, "unknown_commit")
	w.run(w.env(), "build", missing).errorObject(t, "unknown_commit")
	w.run(w.env(), "publish", missing, "--yes").errorObject(t, "unknown_commit")
	if ws := writes(w.calls()); len(ws) != 0 {
		t.Errorf("runtime errors made gh write calls: %v", ws)
	}

	obj := w.run(w.env(), "build", "--", head).ok(t)
	if c := str(t, obj, "commit"); c != head {
		t.Errorf("build -- <head> built %s; want %s", c, head)
	}
}

// Intent 测什么「两个子命令各过命令接口的六类场景（……断管、无人在场）」; 开发标准「3.1」(a reader gone away:
// a read-only call exits 0, a writing call finishes and exits by its real
// result) and 「3.7」(nothing waits on stdin when nobody is there).
// Oracle: stdout a pipe whose read end is closed — --help, --version and
// publish --dry-run exit 0; build exits 0 with the nine files in place.
// stdin a pipe kept open and never written — build ends and builds,
// publish with neither flag ends refused with confirmation_required,
// neither waiting on the input.
//
//mingos:tier 2
func TestReleaseToolBrokenPipeAndAnUnattendedStdinDoNotChangeTheResult(t *testing.T) {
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
	for _, args := range [][]string{{"--help"}, {"--version"}, {"publish", w.seed.head, "--dry-run"}, {"build", w.seed.head}} {
		if r := w.runWith(runOpts{stdout: closed(t)}, w.env(), args...); r.code != 0 {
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
	u.runWith(runOpts{stdin: in}, u.env(), "publish", u.seed.head).errorObject(t, "confirmation_required")
}

// Intent 怎么做「发版工具住 `tools/mingos-release`，在模块文件里登记成工具、`go tool mingos-release` 起」.
// Oracle: in the main checkout (a copy of this module), `go tool
// mingos-release --version` exits 0 and prints the tool's identity.
//
//mingos:tier 2
func TestGoToolStartsTheReleaseTool(t *testing.T) {
	w := newWorld(t, "plain")
	r := w.runWith(runOpts{bin: goBin()}, w.env(), "tool", "mingos-release", "--version")
	r.ok(t)
}
