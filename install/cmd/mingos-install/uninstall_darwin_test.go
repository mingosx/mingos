package main

import (
	"syscall"
	"testing"
)

// Intent 怎么做「登记撤掉之后 `mingos uninstall` 就转交不到了，卸到一半被打断时输出提示续跑用发布目录里那个安装
// 程序的 `uninstall`」; [裁] 2026-12-16 00:51 ⑤ moved only the killed case (no output)
// out of the tests: a failure that does write an error object is this case.
// Code review r1 中1. Oracle: the installed root made immutable (the
// user-immutable flag of macOS, which refuses removal to every user — not a
// permission bit; darwin only); `mingos uninstall` takes the manifest away
// first (清单格式第 3 条), then cannot remove the root and fails; its hint is
// the release directory's installer with uninstall — the command that still
// reaches it — and the root's own `uninstall` no longer does.
//
//mingos:tier 2
func TestAnUninstallThatFailsAfterTheManifestIsGoneHintsTheReleaseInstaller(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src := copyRelease(t, rel)
	w.firstInstall(src)
	if err := syscall.Chflags(w.rootPath(), 0x2 /* UF_IMMUTABLE */); err != nil {
		t.Fatalf("chflags uchg %s: %v", w.rootPath(), err)
	}
	t.Cleanup(func() { _ = syscall.Chflags(w.rootPath(), 0) })

	r := w.rootRun(w.env(), "uninstall")
	obj := r.one(t)
	if str(t, obj, "type") != "error" {
		t.Fatalf("uninstall with an immutable root: %s; want an error object", r.stdout)
	}
	r.exitsRegisteredFailure(t)
	if exists(w.manifestPath()) {
		t.Fatalf("the manifest is still there: this case needs it taken away first")
	}
	if h := str(t, obj, "hint"); !holdsCommand(h, installerIn(src), "uninstall") {
		t.Errorf("hint %q; want the release directory's installer %s with uninstall", h, installerIn(src))
	}
	if again := w.rootRun(w.env(), "uninstall"); again.code == 0 {
		t.Errorf("control: `mingos uninstall` still reaches the installer once the manifest is gone (exit 0)")
	}
}
