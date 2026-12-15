//go:build unix

package main

import (
	"os"
	"slices"
	"testing"
)

// The error codes this harness fixes (see the header of harness_test.go);
// --help must list each.
var fixedCodes = []string{"usage", "no_source", "release_damaged", "release_unexpected", "release_wont_start", "target_not_ours", "word_claimed", "busy"}

// Intent 测什么「它守命令接口的那套规矩」:「码表进帮助，`--version` 零副作用」; 怎么做「编出
// `mingos-install`，`--version` 报的程序名就是它」; 开发标准「3.5」(help and --version first,
// on stdout, exit 0; a version that answers before any gate).
// Oracle: release A's installer run in a fresh home: one JSON object
// naming mingos-install and A's commit, the home unchanged to the last
// entry (no lock either); and the same with no HOME at all.
//
//mingos:tier 2
func TestVersionNamesTheInstallerAndItsCommitAndTouchesNothing(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src := copyRelease(t, rel)
	before := w.snapStrict()
	for name, env := range map[string][]string{
		"with a home": w.env(),
		"without one": {"PATH=/usr/bin:/bin", "TMPDIR=" + w.tmp},
	} {
		t.Run(name, func(t *testing.T) {
			r := w.run(installerIn(src), env, "--version")
			if r.code != 0 {
				t.Fatalf("--version exited %d\n%s%s", r.code, r.stdout, r.stderr)
			}
			identity(t, r.one(t), rel.commit)
		})
	}
	w.sameAs(before, w.snapStrict(), "--version wrote")
}

// Intent 测什么「它守命令接口的那套规矩」:「两个词各过第三章的六类场景（…帮助的位置…），码表进帮助」;
// 开发标准「3.5」: -h and --help in the command's own arguments, before `--`
// and not in an option's value position, ahead of every check and side
// effect; the program reports the formats it owns.
// Oracle: each spelling exits 0 with one JSON help object and writes
// nothing — `install --from <dir> --help` installs nothing; the document
// lists both words, the exit codes 0, 1, 2 and at least one failure code,
// every error code fixed here, and the record format at its version.
//
//mingos:tier 2
func TestHelpComesFirstWhereverTheCommandTakesItAndDescribesTheCodes(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	src := copyRelease(t, rel)
	before := w.snapStrict()
	for _, args := range [][]string{
		{"--help"}, {"-h"}, {"install", "--help"}, {"install", "-h"}, {"uninstall", "--help"},
		{"install", "--from", src, "--help"}, {"install", "--dry-run", "-h"},
	} {
		r := w.run(installerIn(src), w.env(), args...)
		if r.code != 0 {
			t.Errorf("%q exited %d; want 0 with help\n%s%s", args, r.code, r.stdout, r.stderr)
			continue
		}
		if _, ok := r.one(t)["exit_codes"]; !ok {
			t.Errorf("%q printed no help document (no exit_codes): %s", args, r.stdout)
		}
	}
	w.sameAs(before, w.snapStrict(), "asking for help wrote")

	doc := installerHelp(t)
	var words []string
	for _, x := range field[[]struct {
		Name string `json:"name"`
	}](t, doc, "words") {
		words = append(words, x.Name)
	}
	if slices.Sort(words); !slices.Equal(words, []string{"install", "uninstall"}) {
		t.Errorf("help lists the words %q; want install and uninstall", words)
	}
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
	if len(helped.codes) == 0 {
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
	var receiptFormat bool
	for _, f := range field[[]struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
	}](t, doc, "formats") {
		receiptFormat = receiptFormat || (f.Name == "receipt" && f.Version == 1)
	}
	if !receiptFormat {
		t.Errorf("help's formats %s do not report the install record (receipt, version 1)", doc["formats"])
	}
}

// Intent 测什么「它守命令接口的那套规矩」:「两个词各过第三章的六类场景（用法错、运行期错、帮助的位置、`--`…）」;
// 开发标准「3.6」(`--` ends the options; `--k=v` is `--k v`; a switch takes no value;
// a non-list option given twice is an error; an option-like token not
// declared is refused) and 「3.5」 (help in an option's value position is that
// value).
// Oracle: usage errors exit 2 with the code usage and write nothing; a
// runtime error of each word exits a registered failure code with an error
// object; `--from=<dir>` and a trailing `--` install like the spaced form.
//
//mingos:tier 2
func TestEachWordRefusesABadCommandLineAndReportsRuntimeErrors(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src := copyRelease(t, rel)
	before := w.snapStrict()
	for _, args := range [][]string{
		{}, {"--bogus"}, {"frob"},
		{"install", "--bogus", "--from", src}, {"uninstall", "--bogus"},
		{"install", "--from", src, "--from", src},
		{"install", "--dry-run=yes", "--from", src},
		{"install", "--", "--from", src},
		{"uninstall", "--", "--help"},
	} {
		w.run(installerIn(src), w.env(), args...).errorObject(t, "usage")
	}
	w.sameAs(before, w.snapStrict(), "a usage error wrote")

	// Help's spelling as the value of --from is a directory of that name,
	// which is not there: a runtime error, not help, and nothing installed.
	r := w.run(installerIn(src), w.env(), "install", "--from", "--help")
	if obj := r.one(t); str(t, obj, "type") != "error" || r.code == 2 {
		t.Errorf("install --from --help: exit %d, %s; want a runtime error object", r.code, r.stdout)
	}
	r.exitsRegisteredFailure(t)
	if exists(w.rootPath()) {
		t.Errorf("install --from --help installed something")
	}
	// uninstall's runtime error: a record that cannot be read.
	w.writeFile(w.receiptPath(), "not json", 0o644)
	u := w.run(installerIn(src), w.env(), "uninstall")
	if obj := u.one(t); str(t, obj, "type") != "error" {
		t.Errorf("uninstall with an unreadable record: %s; want an error object", u.stdout)
	}
	u.exitsRegisteredFailure(t)
	if err := os.RemoveAll(w.dataDir()); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"install", "--from=" + src}, {"install", "--from", src, "--"}} {
		t.Run(args[len(args)-1], func(t *testing.T) {
			w := newWorld(t)
			w.run(installerIn(src), w.env(), args...).outcome(t, "installed")
			w.hasVersion(rel)
		})
	}
}

// Intent 测什么「它守命令接口的那套规矩」:「…断管、无人在场」; 开发标准「3.1」(a reader gone away: a
// read-only call exits 0 at once, a writing call finishes and exits by its
// real result) and 「3.7」(nothing waits on stdin when nobody is there; uninstall
// asks for no --yes, 怎么做「不要 `--yes`」).
// Oracle: stdout a pipe whose read end is closed — --help and --version
// exit 0, install exits 0 with A in place, uninstall exits 0 with the root
// gone; stdin a pipe kept open and never written — install and uninstall
// end within the harness bound, exit 0, having done their work.
//
//mingos:tier 2
func TestBrokenPipeAndAnUnattendedStdinDoNotChangeTheResult(t *testing.T) {
	rel := built(t, "A")
	src := copyRelease(t, rel)
	closed := func(t *testing.T) *os.File {
		r, wr, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Close()
		t.Cleanup(func() { _ = wr.Close() })
		return wr
	}
	w := newWorld(t)
	for _, args := range [][]string{{"--help"}, {"--version"}, {"install", "--from", src}} {
		if r := w.runWith(runOpts{stdout: closed(t)}, installerIn(src), w.env(), args...); r.code != 0 {
			t.Errorf("%q with its reader gone exited %d; want 0\nstderr: %s", args, r.code, r.stderr)
		}
	}
	w.hasVersion(rel)
	if r := w.runWith(runOpts{stdout: closed(t)}, installerIn(src), w.env(), "uninstall"); r.code != 0 || exists(w.rootPath()) {
		t.Errorf("uninstall with its reader gone exited %d (root still there: %v); want 0 and the root gone\nstderr: %s", r.code, exists(w.rootPath()), r.stderr)
	}

	in, keep, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = keep.Close() })
	u := newWorld(t)
	u.runWith(runOpts{stdin: in}, installerIn(src), u.env(), "install", "--from", src).outcome(t, "installed")
	u.runWith(runOpts{stdin: in}, installerIn(src), u.env(), "uninstall").outcome(t, "uninstalled")
	if exists(u.rootPath()) {
		t.Errorf("unattended uninstall left the root")
	}
}
