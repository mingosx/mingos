package n

import (
	"os"
	"testing"
)

// TestBehindTheSwitch runs only when its switch is on (the variable given); it
// checks the value reached the test process unchanged. wantValue comes
// from a file the outer test generates.
//
//mingos:switch MINGOS_FORBIDDEN_WORDS_FILE
func TestBehindTheSwitch(t *testing.T) {
	if got := os.Getenv("MINGOS_FORBIDDEN_WORDS_FILE"); got != wantValue {
		t.Fatalf("MINGOS_FORBIDDEN_WORDS_FILE in the test process = %q; want %q", got, wantValue)
	}
}

// TestAlwaysRuns has no switch.
func TestAlwaysRuns(t *testing.T) {}
