package tick

import (
	"os"
	"testing"
	"time"
)

// TestTicksLater finishes only once the outer test lets it, so the entry
// has something to report after the reader has gone.
func TestTicksLater(t *testing.T) {
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := os.Stat(tickFile); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("never let go")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
