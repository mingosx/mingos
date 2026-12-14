package s

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// gate records this test as started; whichever of the three runs last then
// holds the package open until the outer test releases it, so the other two
// have finished while the package is still running.
func gate(t *testing.T) {
	if err := os.WriteFile(filepath.Join(recordDir, t.Name()), nil, 0o644); err != nil {
		t.Fatalf("record: %v", err)
	}
	entries, err := os.ReadDir(recordDir)
	if err != nil {
		t.Fatalf("read records: %v", err)
	}
	if len(entries) == 3 {
		waitForRelease(t)
	}
}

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

func TestS1(t *testing.T) { gate(t) }

func TestS2(t *testing.T) { gate(t) }

func TestS3(t *testing.T) { gate(t) }
