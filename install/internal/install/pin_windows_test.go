package install

import (
	"os"
	"testing"
)

// pin makes the file at path one that can be neither replaced nor removed,
// until unpin: held open as os.Open does, without sharing its removal.
func pin(t *testing.T, path string) (unpin func()) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	unpin = func() { _ = f.Close() } // may be closed already
	t.Cleanup(unpin)
	return unpin
}
