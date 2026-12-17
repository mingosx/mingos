package candidate_test

// The fake git of intent 2026-12-17「Windows 放回必过名单：取副本读完包尾再等 git 退出」,
// 怎么做「替身：一个假 git——测试自己编的小程序，写出一份合法的包，在包尾标记之后再写一大截空白
// （超过 64KB，Mac 与 Linux 的管道也装不下），写不完不退出；它是测试的一部分，只顶这两条用例，
// 别处作裁判的真 git 不换」.
//
// The program is this test binary itself: started with fakeModeVar set, it
// is git and never reaches the tests (the check runs while the package's
// variables are set up, before TestMain and the seal). It stands in only
// for `git archive`; every other git command a copy runs (init, add,
// commit, rev-parse) is handed to the real git, whose path it is given, so
// the copy's repository and the tree check stay the real git's.
//
// What `git archive` writes is the real git's own archive of the commit —
// a valid tar whose content is the commit's — so only what comes after it,
// and how the program ends, is made up:
//   - fakePad: after the archive, padBytes more zero bytes, more than any
//     system's default pipe holds (64KB measured on macOS, docs/go-stack.md;
//     Linux 64KB and Windows about 4KB by their documentation, not measured
//     here); every write blocks until the reader takes it, so a reader that
//     stops at the end-of-archive marker leaves it unable to finish and to
//     exit. Done writing, it logs and exits 0.
//   - fakeHang: the archive, then neither exits nor closes its output.
//   - fakeSlowStart: does nothing for fakeSlow, then writes the archive and
//     exits 0: a git slow to start on a busy machine.
//   - fakeSlowWrite: writes the archive in pieces of slowPiece bytes spread
//     over fakeSlow, then exits 0: a git slow to write on a busy machine.
//   - fakeFailAfter: the archive and the padding, then the failure text on
//     stderr and exit failCode: git failing after its whole output.
//   - fakeFail: the failure text on stderr and exit failCode, nothing on
//     stdout: git failing outright.
//
// It never outlives a test by long: a watchdog ends it after fakeLife,
// whatever it is doing (test standard 5.7: every child has an upper bound).

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

const (
	fakeModeVar = "MINGOS_FAKEGIT_MODE" // the variables start with MINGOS_, not GIT_: the copy's environment keeps them
	fakeRealVar = "MINGOS_FAKEGIT_REAL" // the real git's path
	fakeLogVar  = "MINGOS_FAKEGIT_LOG"  // a file the fake appends what it did to

	fakePad       = "pad"
	fakeHang      = "hang"
	fakeFailAfter = "fail-after"
	fakeFail      = "fail"
	fakeSlowStart = "slow-start"
	fakeSlowWrite = "slow-write"

	padBytes  = 1 << 20 // 1 MiB of zero bytes after the archive: far over 64KB
	failCode  = 77
	failText  = "fatal: sample failure: the object store cannot be read"
	fakeLife  = 2 * time.Minute
	fakeSlow  = 30 * time.Second // how slow a busy machine may make git: the intent's「慢到 30 秒」
	slowPiece = 512
)

var _ = fakeGit()

// fakeGit becomes git when fakeModeVar is set and never returns then.
func fakeGit() bool {
	mode := os.Getenv(fakeModeVar)
	if mode == "" {
		return false
	}
	go func() {
		time.Sleep(fakeLife)
		fmt.Fprintln(os.Stderr, "fake git: still running after", fakeLife)
		os.Exit(98)
	}()
	os.Exit(runFakeGit(mode, os.Getenv(fakeRealVar), os.Getenv(fakeLogVar), os.Args[1:]))
	return true
}

func runFakeGit(mode, real, logPath string, args []string) int {
	if real == "" {
		fmt.Fprintln(os.Stderr, "fake git:", fakeRealVar, "is not set")
		return 97
	}
	if !isArchive(args) {
		cmd := exec.Command(real, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				return exit.ExitCode()
			}
			fmt.Fprintln(os.Stderr, "fake git: running the real git:", err)
			return 96
		}
		return 0
	}
	logf := func(format string, a ...any) {
		f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
		if err == nil {
			fmt.Fprintf(f, format+"\n", a...)
			f.Close()
		}
	}
	if mode == fakeFail {
		fmt.Fprintln(os.Stderr, failText)
		logf("%s: failed with %d", mode, failCode)
		return failCode
	}
	if mode == fakeSlowStart {
		logf("%s: waiting %v before anything", mode, fakeSlow)
		time.Sleep(fakeSlow)
	}
	var archive, stderr bytes.Buffer
	cmd := exec.Command(real, args...)
	cmd.Stdout, cmd.Stderr = &archive, &stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "fake git: the real git archive failed: %v: %s\n", err, stderr.String())
		return 95
	}
	if mode == fakeSlowWrite {
		data := archive.Bytes()
		pause := fakeSlow / time.Duration((len(data)+slowPiece-1)/slowPiece)
		for len(data) > 0 {
			n := min(slowPiece, len(data))
			if _, err := os.Stdout.Write(data[:n]); err != nil {
				logf("%s: writing the archive: %v", mode, err)
				return 94
			}
			data = data[n:]
			time.Sleep(pause)
		}
		logf("%s: wrote the archive (%d bytes) over %v", mode, archive.Len(), fakeSlow)
		return 0
	}
	if _, err := os.Stdout.Write(archive.Bytes()); err != nil {
		logf("%s: writing the archive: %v", mode, err)
		return 94
	}
	if mode == fakeSlowStart {
		logf("%s: wrote the archive (%d bytes) after waiting", mode, archive.Len())
		return 0
	}
	if mode == fakeHang {
		logf("%s: wrote the archive (%d bytes); holding stdout open", mode, archive.Len())
		time.Sleep(fakeLife + time.Minute) // the watchdog ends it first
		return 93
	}
	zeros := make([]byte, 32<<10)
	for n := 0; n < padBytes; n += len(zeros) {
		if _, err := os.Stdout.Write(zeros); err != nil {
			logf("%s: writing the padding after %d bytes: %v", mode, n, err)
			return 92
		}
	}
	logf("%s: wrote the archive (%d bytes) and %d bytes after it", mode, archive.Len(), padBytes)
	if mode == fakeFailAfter {
		fmt.Fprintln(os.Stderr, failText)
		return failCode
	}
	return 0
}

// isArchive is whether git is asked for an archive: the first argument
// that is not an option is the command.
func isArchive(args []string) bool {
	for _, a := range args {
		if len(a) > 0 && a[0] == '-' {
			continue
		}
		return a == "archive"
	}
	return false
}
