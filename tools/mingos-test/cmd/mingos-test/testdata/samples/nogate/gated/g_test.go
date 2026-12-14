package gated

import (
	"os"
	"testing"
)

// TestWritesMarker leaves a marker behind if it ever runs.
func TestWritesMarker(t *testing.T) {
	if err := os.WriteFile(marker, []byte("ran\n"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}
}
