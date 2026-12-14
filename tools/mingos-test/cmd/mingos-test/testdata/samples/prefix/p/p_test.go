package p

import (
	"os"
	"testing"
)

// TestGamma is tier 1 and runs by default.
func TestGamma(t *testing.T) {}

// TestGammaSlow is tier 3 in the same package, and its name starts with
// TestGamma: a default run must not run it. It leaves a marker if it runs.
//
//mingos:tier 3
func TestGammaSlow(t *testing.T) {
	if err := os.WriteFile(marker, []byte("ran\n"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	t.Fatal("tier 3: must not run by default")
}
