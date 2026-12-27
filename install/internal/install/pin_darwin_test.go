package install

import (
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
