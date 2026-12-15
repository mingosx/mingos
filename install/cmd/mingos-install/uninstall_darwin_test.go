package main

import (
	"strings"
	"syscall"
	"testing"
)

// nextCommand finds, in a hint, program followed by word as one command:
// some occurrence of program (quoted or not) whose next token is word, and
// after word no option. It returns whether there is one.
func nextCommand(hint, program, word string) bool {
	for at := 0; ; {
		i := strings.Index(hint[at:], program)
		if i < 0 {
			return false
		}
		rest := strings.TrimLeft(hint[at+i+len(program):], `'"`)
		if after, ok := strings.CutPrefix(strings.TrimLeft(rest, " "), word); ok && rest != strings.TrimLeft(rest, " ") {
			whole := after == "" || !strings.ContainsAny(after[:1], "abcdefghijklmnopqrstuvwxyz0123456789-_")
			if whole && !strings.HasPrefix(strings.TrimLeft(strings.TrimLeft(after, `'"`), " "), "-") {
				return true
			}
		}
		at += i + len(program)
	}
}

// Intent 怎么做「登记撤掉之后 `mingos uninstall` 就转交不到了，卸到一半被打断时输出提示续跑用发布目录里那个安装
// 程序的 `uninstall`」; [裁] 2026-12-16 00:51 ⑤ moved only the killed case (no output)
// out of the tests: a failure that does write an error object is this case.
// Code review r1 中1; reviews r7, r8. Oracle: one installed file made
// immutable (the user-immutable flag of macOS refuses removal and renaming
// of the file itself whatever the directory's permissions — darwin only);
// `mingos uninstall`, typed as he would, takes the manifest away first
// (清单格式第 3 条), then cannot remove that file and fails with io_failed,
// details.path naming it; the hint holds, as one command, the release
// directory's installer followed by uninstall and no option — the command
// that still reaches it — and `mingos uninstall` itself no longer does.
// With the flag cleared, that command, as taken from the hint, finishes
// the uninstall. Two places after the manifest: the root, and the record.
//
//mingos:tier 2
func TestAnUninstallThatFailsAfterTheManifestIsGoneHintsTheReleaseInstaller(t *testing.T) {
	rel := built(t, "A")
	for _, which := range []string{"root", "record"} {
		t.Run(which, func(t *testing.T) {
			w := newWorld(t)
			w.furnish()
			src := copyRelease(t, rel)
			w.firstInstall(src)
			stuck := w.rootPath()
			if which == "record" {
				stuck = w.receiptPath()
			}
			if err := syscall.Chflags(stuck, 0x2 /* UF_IMMUTABLE */); err != nil {
				t.Fatalf("chflags uchg %s: %v", stuck, err)
			}
			t.Cleanup(func() { _ = syscall.Chflags(stuck, 0) })

			obj := w.rootRun(w.env(), "uninstall").errorObject(t, "io_failed")
			if exists(w.manifestPath()) {
				t.Fatalf("the manifest is still there: this case needs it taken away first")
			}
			d := field[struct {
				Path string `json:"path"`
			}](t, obj, "details")
			if d.Path != stuck {
				t.Errorf("details.path %q; want %s, the file that could not be removed", d.Path, stuck)
			}
			h := str(t, obj, "hint")
			if !nextCommand(h, installerIn(src), "uninstall") {
				t.Errorf("hint %q; want, as one command, the release directory's installer %s followed by uninstall", h, installerIn(src))
			}
			if exists(w.rootPath()) { // the record row has removed the root by now
				if again := w.rootRun(w.env(), "uninstall"); again.code == 0 {
					t.Errorf("control: `mingos uninstall` still reaches the installer once the manifest is gone (exit 0)")
				}
			}
			if err := syscall.Chflags(stuck, 0); err != nil {
				t.Fatal(err)
			}
			w.run(installerIn(src), w.env(), "uninstall").outcome(t, "uninstalled")
			for _, p := range []string{w.rootPath(), w.installerPath(), w.manifestPath(), w.receiptPath()} {
				if exists(p) {
					t.Errorf("%s is still there after following the hint", p)
				}
			}
		})
	}
}
