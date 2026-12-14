package x

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// overlap marks this test as running in the shared directory, records how
// many tests (from any package) were running at that moment, holds for a
// short while so overlaps can happen, then unmarks.
func overlap(t *testing.T) {
	t.Parallel()
	me := filepath.Join(runningDir, "x-"+t.Name())
	if err := os.WriteFile(me, nil, 0o644); err != nil {
		t.Fatalf("mark running: %v", err)
	}
	defer os.Remove(me)
	time.Sleep(150 * time.Millisecond)
	entries, err := os.ReadDir(runningDir)
	if err != nil {
		t.Fatalf("read running dir: %v", err)
	}
	seen := filepath.Join(seenDir, "x-"+t.Name())
	if err := os.WriteFile(seen, []byte(strconv.Itoa(len(entries))), 0o644); err != nil {
		t.Fatalf("record concurrency: %v", err)
	}
}

func TestP1(t *testing.T) { overlap(t) }

func TestP2(t *testing.T) { overlap(t) }

func TestP3(t *testing.T) { overlap(t) }
