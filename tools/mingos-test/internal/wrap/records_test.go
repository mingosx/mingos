package wrap_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mingosx/mingos/tools/mingos-test/internal/wrap"
)

// Acceptance after the chain was handed back (main session, 2026-12-15):
// the verdict on 6ec0a96, on a machine with load 113 to 220, failed
// TestReaderLeavingAfterAReportedFailureExitsOne with exit 5 instead of 1;
// named alone it passed five times out of five. Cause, read from the code:
// when the run stops, the -exec wrappers still alive get the stop signal,
// collect their test program and remove their start record as they end,
// while the entry, go having exited, lists the record directory and reads
// each file. A record removed between the listing and the read made
// ReadRecords return the read error; the run then reported run_failed and
// exited cannot_run (5), dropping the failure go had already reported.
// The busier the machine, the wider that window.
//
// Oracle: the records' own contract (wrap.go: a start record lives while
// its wrapper's test program group is alive, and the wrapper removes it
// once it has collected the group) — a start record gone by the time it is
// read belongs to a wrapper that collected its group, so it is no failure
// and no running group; the records still there are read as usual. The
// vanishing is made without luck: the listed entry is a link to nothing,
// which the listing shows and opening it does not find (ENOENT, the same
// error a record removed after the listing gives).
func TestRecordGoneBeforeItIsReadIsACollectedWrapperNotAFailure(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("start-101.json", `{"group":4101}`)
	write("timeout-102.json", `{"import_path":"sample.invalid/x/hang","limit":3000000000}`)
	if err := os.Symlink(filepath.Join(dir, "removed-by-its-wrapper"), filepath.Join(dir, "start-103.json")); err != nil {
		t.Fatal(err)
	}
	recs, err := wrap.ReadRecords(dir)
	if err != nil {
		t.Fatalf("ReadRecords with one start record gone before it was read: %v; want the records still there, no error", err)
	}
	if !slices.Equal(recs.Running, []int{4101}) {
		t.Errorf("running groups %v; want [4101] (the record still there; the gone one's group was collected)", recs.Running)
	}
	if got := recs.TimedOut["sample.invalid/x/hang"]; got != 3*time.Second {
		t.Errorf("timed out %v; want sample.invalid/x/hang at 3s", recs.TimedOut)
	}
}
