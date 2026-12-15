//go:build unix

package main

import (
	"os"
	"strings"
	"testing"
)

// [裁] (测试员交回③; code review r3 低2): 开发标准「3.4」— a usage error's
// hint is a help command that runs where it is read. The installer is not
// on PATH (怎么做「安装程序…不上 PATH」), so a bare `mingos-install --help` does
// not run anywhere. Oracle: forwarded by the root, `mingos install --bogus`
// hints `mingos install --help`, and that command run as given exits 0;
// started directly, `<release>/mingos-install_<plat> install --bogus` hints
// the installer by its absolute path with `install --help` — a path in the
// hint that is the very program started (the same file) — and that
// command, run with the path the hint gives, exits 0.
//
//mingos:tier 2
func TestAUsageErrorHintsAHelpCommandThatRunsWhereItIsRead(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	src := copyRelease(t, rel)
	w.firstInstall(src)

	t.Run("forwarded by the root", func(t *testing.T) {
		w := w.with(t)
		h := str(t, w.rootRun(w.env(), "install", "--bogus").errorObject(t, "usage"), "hint")
		if !strings.Contains(h, "mingos install --help") {
			t.Errorf("hint %q; want `mingos install --help`, the help reached through the root", h)
		}
		if r := w.rootRun(w.env(), "install", "--help"); r.code != 0 {
			t.Errorf("control: mingos install --help exited %d", r.code)
		}
	})
	t.Run("started directly", func(t *testing.T) {
		w := w.with(t)
		h := str(t, w.run(installerIn(src), w.env(), "install", "--bogus").errorObject(t, "usage"), "hint")
		want, err := os.Stat(installerIn(src))
		if err != nil {
			t.Fatal(err)
		}
		var named string
		for _, p := range absolutePaths(h, w.home) {
			if fi, err := os.Stat(p); err == nil && os.SameFile(fi, want) {
				named = p
			}
		}
		switch {
		case named == "":
			t.Errorf("hint %q names no absolute path of the installer that was started (%s)", h, installerIn(src))
		case !holdsCommand(h, named, "install", "--help"):
			t.Errorf("hint %q; want %s install --help", h, named)
		default:
			if r := w.run(named, w.env(), "install", "--help"); r.code != 0 {
				t.Errorf("%s install --help, as the hint gives it, exited %d", named, r.code)
			}
		}
	})
}
