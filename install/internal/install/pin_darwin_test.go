package install

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
)

// pin makes the file at path one that can be neither replaced nor removed,
// until unpin: macOS's user-immutable flag.
func pin(t *testing.T, path string) (unpin func()) {
	t.Helper()
	unpin = func() { _ = syscall.Chflags(path, 0) } // may be gone already
	t.Cleanup(unpin)                                // first: under the flag the test's directory cannot be removed
	if err := syscall.Chflags(path, 0x2 /* UF_IMMUTABLE */); err != nil {
		t.Fatal(err)
	}
	return unpin
}

// Intent 2026-12-27 搬进一个文件夹 测什么「再贴一次那一行救得回」:「装与卸真的半路失败 → 报错、不退 0，松开后再贴、再卸都
// 成」. The first install has no installed file to pin, so its root's
// directory, there before as it mostly is, takes no new file. Oracle: as in
// halfway_test.go; and there is a file of the install when it fails, so this
// is half way.
func TestAFirstInstallThatFailsHalfWayIsRescuedByTheNextLine(t *testing.T) {
	for line, paste := range lines {
		t.Run(line, func(t *testing.T) {
			dir := t.TempDir()
			c := homeIn(t, dir)
			before := tree(t, dir)
			unpin := pin(t, filepath.Dir(c.Places.Root.Path))
			outcome, err := words["install"](c, releaseOf("B"))
			var e *cli.Error
			if !errors.As(err, &e) || e.Code != "io_failed" {
				t.Errorf("got %q, %v; want io_failed", outcome, err)
			}
			unpin()
			files := 0
			for _, e := range apartFromTheLock(c, dir, tree(t, dir)) {
				if e.info.Mode().IsRegular() {
					files++
				}
			}
			if files == 0 {
				t.Error("control: it failed before it wrote anything, not half way")
			}
			paste(t, c)
			if _, err := Uninstall(c); err != nil {
				t.Fatal(err)
			}
			sameTree(t, before, tree(t, dir))
		})
	}
}
