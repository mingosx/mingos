//go:build unix

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// writefailRun starts the entry with args and the given file as its stdout,
// in an empty directory with a fake home, and returns how it ended.
func writefailRun(t *testing.T, stdout *os.File, args ...string) (code int, signaled bool, stderr []byte) {
	t.Helper()
	home := t.TempDir()
	cmd, _ := startEntry(t, runSpec{dir: t.TempDir(), args: args}, home)
	var errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &errBuf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start entry: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(time.Minute):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		t.Fatalf("%v did not finish within a minute", args)
	}
	c, sig, _ := waitStatus(err, cmd)
	return c, sig, errBuf.Bytes()
}

// Intent 测什么「`--help`、`--version` 往 stdout 写失败……按实际结果退」:「stdout……写不进时，这
// 两个选项不退 0」, with [裁] 2026-12-15 12:36 (a broken pipe — the reader
// gone — stays a silent exit 0 as dev standard 3.1 wants for a read-only
// command; a stdout that cannot be written is a failure); 他要什么「测试入口自己
// 的 `--help`、`--version` 往 stdout 写失败时仍退 0，改成按实际结果退」.
// Oracle: dev standard 3.2「失败绝不退 0」and 3.1. A stdout opened read-only
// makes every write fail with EBADF (Go 1.27.4 on macOS and Linux; a stdout
// closed before start is no use: Go puts the null device there and the
// write succeeds, measured 2026-12-15); on Linux /dev/full fails it with
// ENOSPC. Both are ordinary failures: a registered failure code, not 0 and
// not a death by signal. Controls in the same test: a writable file and a
// pipe whose reader is already gone give exit 0.
//
//mingos:tier 2
func TestHelpAndVersionExitByWhetherStdoutTookTheirOutput(t *testing.T) {
	t.Parallel()
	type sink struct {
		name string
		open func(t *testing.T) *os.File
	}
	readOnly := sink{"read-only stdout", func(t *testing.T) *os.File {
		p := filepath.Join(t.TempDir(), "out")
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}}
	failing := []sink{readOnly}
	if fi, err := os.Stat("/dev/full"); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		failing = append(failing, sink{"/dev/full", func(t *testing.T) *os.File {
			f, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			return f
		}})
	}
	controls := []sink{
		{"writable file", func(t *testing.T) *os.File {
			f, err := os.Create(filepath.Join(t.TempDir(), "out"))
			if err != nil {
				t.Fatal(err)
			}
			return f
		}},
		{"pipe whose reader is gone", func(t *testing.T) *os.File {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Close()
			return w
		}},
	}
	for _, args := range [][]string{{"--help"}, {"--version"}} {
		for _, s := range failing {
			f := s.open(t)
			code, signaled, stderr := writefailRun(t, f, args...)
			_ = f.Close()
			if signaled || code == 0 {
				t.Errorf("%v with a %s: exit %d (signaled %v); want a registered failure code — the output never got out\nstderr: %s", args, s.name, code, signaled, stderr)
				continue
			}
			r := &result{exitCode: code}
			assertRegisteredFailure(t, r)
		}
		for _, s := range controls {
			f := s.open(t)
			code, signaled, stderr := writefailRun(t, f, args...)
			_ = f.Close()
			if signaled || code != 0 {
				t.Errorf("control %v with a %s: exit %d (signaled %v); want 0\nstderr: %s", args, s.name, code, signaled, stderr)
			}
		}
	}
}

// Review r1 of the code, 中-1: the same rule for the run's own result.
// Oracle: dev standard 3.1「结果完整交割之后才退出」and 3.2「失败绝不退 0」— when
// stdout takes no write at all (a read-only descriptor: EBADF on every
// line), the caller got no result, so the run does not exit 0, whatever its
// tests did; a broken pipe stays the stop-at-a-safe-point case of 3.1 and is
// witnessed elsewhere. Control: the same green sample with a writable stdout
// exits 0. Scope (test review r5 L1): this fails the very first line; a
// summary that alone fails to be written, after the earlier lines got out,
// is not produced here — that half is for code review.
//
//mingos:tier 2
func TestRunWhoseStdoutTakesNoWriteDoesNotExitZero(t *testing.T) {
	t.Parallel()
	s := newSample(t, "green", nil)
	run := func(f *os.File) (int, bool, []byte) {
		home := t.TempDir()
		cmd, env := startEntry(t, runSpec{dir: s.dir}, home)
		before := snapshotTree(t, s.dir)
		var errBuf bytes.Buffer
		cmd.Stdout, cmd.Stderr = f, &errBuf
		if err := cmd.Start(); err != nil {
			t.Fatalf("start entry: %v", err)
		}
		err := waitBounded(t, cmd)
		c, sig, _ := waitStatus(err, cmd)
		// The failing write is the path most likely to skip clean-up
		// (test standard 3.2; test review r5 L5).
		assertLeftNothing(t, env, home, s.dir, before)
		return c, sig, errBuf.Bytes()
	}
	p := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ro, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	code, signaled, stderr := run(ro)
	_ = ro.Close()
	if signaled || code == 0 {
		t.Errorf("run with a read-only stdout: exit %d (signaled %v); want a registered failure code — the summary never got out\nstderr: %s", code, signaled, stderr)
	} else {
		assertRegisteredFailure(t, &result{exitCode: code})
	}
	w, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	code, signaled, stderr = run(w)
	_ = w.Close()
	if signaled || code != 0 {
		t.Errorf("control: run with a writable stdout: exit %d (signaled %v); want 0\nstderr: %s", code, signaled, stderr)
	}
}
