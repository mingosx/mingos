package main

import (
	"strings"
	"syscall"
	"testing"
)

// Intent 2026-12-26 怎么做「卸载的失败一律指向卸载那一行（登记先撤，之后「再跑同一条命令」是死路）」. Code
// review r1 中1; reviews r7, r8. Oracle: one installed file made immutable
// (the user-immutable flag of macOS refuses removal and renaming of the
// file itself whatever the directory's permissions — darwin only); `mingos
// uninstall` takes the manifest away first (清单格式第 3 条), then cannot
// remove that file and fails with io_failed, details.path naming it; the
// hint holds README's uninstall line. With the flag cleared, what that line
// starts — a release's own installer, with uninstall — finishes. Two places
// after the manifest: the root, and the record.
//
//mingos:tier 2
func TestAnUninstallThatFailsAfterTheManifestIsGoneHintsTheUninstallLine(t *testing.T) {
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
			if !strings.Contains(h, uninstallLine) {
				t.Errorf("hint %q; want it to hold README's uninstall line %q", h, uninstallLine)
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
