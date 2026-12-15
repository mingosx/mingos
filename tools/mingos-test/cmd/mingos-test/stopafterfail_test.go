//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Intent 他要什么「停下或断管时 Go 已报失败的测试现在记没处理完、整趟退 3，该退 1」, at the
// command boundary (review r1 M1: the in-process judge tests in
// internal/run show the rule, nothing showed the command uses it; the two
// reader-leaving tests in boundary_test.go accept any non-zero code).
// Oracle: dev standard 3.2 — one test processed with a bad conclusion and
// nothing else processed is exit 1, not 3. In the failthenstop sample go
// reports TestFailsAtOnce failed while its package is held open by
// TestMain; the reader leaves as soon as it has seen that failure, then
// lets package tick's test finish, so the entry has something to write,
// finds the reader gone and stops — with package f not ended (it is
// released only after the entry has exited). Before the change the entry
// recorded the failure unprocessed and exited 3.
//
//mingos:tier 2
func TestReaderLeavingAfterAReportedFailureExitsOne(t *testing.T) {
	t.Parallel()
	release := filepath.Join(t.TempDir(), "release")
	tick := filepath.Join(t.TempDir(), "tick")
	s := newSample(t, "failthenstop", map[string]string{
		"f/zz_gen_test.go":    genConst("f", "releaseFile", release),
		"tick/zz_gen_test.go": genConst("tick", "tickFile", tick),
	})
	home := t.TempDir()
	before := snapshotTree(t, s.dir)
	cmd, env, out, lines := streamLines(t, runSpec{dir: s.dir}, home)
	defer func() { _ = os.WriteFile(release, nil, 0o644) }()

	saw := false
	wait := time.After(2 * time.Minute)
read:
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				break read
			}
			if strings.Contains(l, `"progress"`) && strings.Contains(l, "TestFailsAtOnce") && strings.Contains(l, `"fail"`) {
				saw = true
				break read
			}
		case <-wait:
			break read
		}
	}
	_ = out.Close()
	_ = os.WriteFile(tick, nil, 0o644)
	go func() {
		for range lines {
		}
	}()
	err := waitBounded(t, cmd)
	_ = os.WriteFile(release, nil, 0o644)
	if !saw {
		t.Fatalf("never saw a progress line reporting TestFailsAtOnce failed before the run ended")
	}
	code, signaled, sig := waitStatus(err, cmd)
	if signaled || code != 1 {
		t.Errorf("reader left after the failure was reported, package still open: exit %d, signaled %v (%v); want 1 — the failure is processed", code, signaled, sig)
	}
	assertLeftNothing(t, env, home, s.dir, before)
}
