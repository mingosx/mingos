package v

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestValue is tier 1.
func TestValue(t *testing.T) {
	if Value() != 1 {
		t.Fatalf("Value() = %d; want 1", Value())
	}
}

// TestValueAgain is tier 2.
//
//mingos:tier 2
func TestValueAgain(t *testing.T) {
	if Value() != 1 {
		t.Fatalf("Value() = %d; want 1", Value())
	}
}

// TestDeep is tier 3: a verdict runs every tier.
//
//mingos:tier 3
func TestDeep(t *testing.T) {
	if Value() != 1 {
		t.Fatalf("Value() = %d; want 1", Value())
	}
}

// TestNoGitAbove fails when a .git (a directory, or a file pointing back to
// a repository) exists in the package directory or any directory above it:
// a verdict runs in a copy taken out of the repository, with nothing that
// leads git back to the real one.
func TestNoGitAbove(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		switch {
		case err == nil:
			t.Fatalf("%s exists: the tests run where git can find a repository", filepath.Join(dir, ".git"))
		case !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR):
			t.Fatalf("looking for %s: %v", filepath.Join(dir, ".git"), err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return
		}
		dir = parent
	}
}
