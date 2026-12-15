package main

import (
	"strings"
	"syscall"
	"testing"
)

// Intent 怎么做「登记撤掉之后 `mingos uninstall` 就转交不到了，卸到一半被打断时输出提示续跑用发布目录里那个安装
// 程序的 `uninstall`」; [裁] 2026-12-16 00:51 ⑤ moved only the killed case (no output)
// out of the tests: a failure that does write an error object is this case.
// Code review r1 中1. Oracle: one installed file made immutable (the
// user-immutable flag of macOS, which refuses removal and renaming of the
// file itself whatever the directory's permissions — darwin only); `mingos
// uninstall` takes the manifest away first (清单格式第 3 条), then cannot
// remove that file and fails with io_failed; its hint names the release
// directory's installer followed by uninstall — the command that still
// reaches it — and the root's own `uninstall` no longer does. With the flag
// cleared, that very command, run as the hint gives it, finishes the
// uninstall. Two places after the manifest: the root, and the record.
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

			r := w.run(installerIn(src), w.env(), "uninstall")
			obj := r.errorObject(t, "io_failed")
			if exists(w.manifestPath()) {
				t.Fatalf("the manifest is still there: this case needs it taken away first")
			}
			h := str(t, obj, "hint")
			i := strings.Index(h, installerIn(src))
			if i < 0 || !strings.HasPrefix(strings.TrimLeft(h[i+len(installerIn(src)):], "'\" "), "uninstall") {
				t.Errorf("hint %q; want the release directory's installer %s followed by uninstall", h, installerIn(src))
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
