package install

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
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

// Intent 2026-12-26 干净的开局 他要什么「换到一半出事的，靠再贴一次安装那一行接上」. The first install
// has no installed file to pin, so its root's directory, there before as it
// mostly is, takes no new file. Oracle: as in halfway_test.go; and the record
// holds the install in flight when it fails, so this is half way.
func TestAFirstInstallThatFailsHalfWayIsRescuedByTheNextLine(t *testing.T) {
	for line, paste := range lines {
		t.Run(line, func(t *testing.T) {
			dir := t.TempDir()
			c := homeIn(t, dir)
			bin := filepath.Dir(c.Places.Root)
			if err := os.MkdirAll(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			before := tree(t, dir)
			unpin := pin(t, bin)
			if outcome, err := words["install"](c, releaseOf("B")); err == nil {
				t.Errorf("got %q and no error", outcome)
			}
			if record, _, err := readRecord(c.Places.Receipt); err != nil || record.Pending == nil {
				t.Errorf("failed with the record %+v, %v; want the install in flight", record, err)
			}
			unpin()
			paste(t, c)
			if _, err := Uninstall(c); err != nil {
				t.Fatal(err)
			}
			sameTree(t, before, tree(t, dir))
		})
	}
}
