package slow

import (
	"os"
	"testing"
	"time"
)

// waitForRelease blocks until the outer test creates releaseFile (bounded).
func waitForRelease(t *testing.T) {
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := os.Stat(releaseFile); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("never released")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestWaits keeps the run going until the outer test releases it.
func TestWaits(t *testing.T) { waitForRelease(t) }
