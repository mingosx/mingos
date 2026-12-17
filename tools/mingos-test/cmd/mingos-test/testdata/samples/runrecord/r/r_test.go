package r

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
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

// TestDeep is tier 3: a plain run leaves it out, --full runs it.
//
//mingos:tier 3
func TestDeep(t *testing.T) {
	if Value() != 1 {
		t.Fatalf("Value() = %d; want 1", Value())
	}
}

// TestLeavesAMark appends one line to the file markPath names (a constant
// in a file the outer test generates, outside the sample), so the outer
// test can tell whether any test of this package ran.
func TestLeavesAMark(t *testing.T) {
	f, err := os.OpenFile(markPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := fmt.Fprintln(f, "ran"); err != nil {
		t.Fatal(err)
	}
}

// TestNoStrayFixture fails when zz_fixture.txt lies next to it: a file the
// commit does not hold, which the outer test may leave in the working tree
// (ignored by .gitignore) for a test to read.
func TestNoStrayFixture(t *testing.T) {
	_, err := os.Stat("zz_fixture.txt")
	switch {
	case err == nil:
		t.Fatal("zz_fixture.txt lies in the working tree; the commit does not hold it")
	case !errors.Is(err, fs.ErrNotExist):
		t.Fatal(err)
	}
}
