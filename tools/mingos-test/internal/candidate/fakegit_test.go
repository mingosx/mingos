package candidate_test

// The fake git of intent 2026-12-17「Windows 放回必过名单：取副本读完包尾再等 git 退出」,
// 怎么做「替身：一个假 git——测试自己编的小程序，写出一份合法的包，在包尾标记之后再写一大截空白
// （超过 64KB，Mac 与 Linux 的管道也装不下），写不完不退出；它是测试的一部分，只顶这两条用例，
// 别处作裁判的真 git 不换」.
//
// The program is this test binary itself: started with fakeModeVar set, it
// is git and never reaches the tests (the check runs while the package's
// variables are set up, before TestMain and the seal). It stands in for
// `git archive`; every other git command a copy runs (init, add, commit,
// rev-parse) is handed to the real git, whose path it is given, so the
// copy's repository and the tree check stay the real git's (but for
// fakeHangAtInit, below).
//
// What `git archive` writes is the real git's own archive of the commit —
// a valid tar whose content is the commit's — taken by the test before
// Copy runs and handed over in a file (fakeArchiveVar): the fake reads it
// whole and starts no process of its own for an archive, so when Copy's
// limit kills it, nothing it started lives on — on Windows a process left
// running holds its directory and open files, and the test's temporary
// directory could not be removed (review r2 中1). It checks it is asked for
// the commit the archive is of (fakeCommitVar). Only what comes after the
// archive, and how the program ends, is made up:
//   - fakePad: after the archive, padBytes more zero bytes, more than any
//     system's default pipe holds (64KB measured on macOS, docs/go-stack.md;
//     Linux 64KB and Windows about 4KB by their documentation, not measured
//     here); every write blocks until the reader takes it, so a reader that
//     stops at the end-of-archive marker leaves it unable to finish and to
//     exit. Done writing, it logs and exits 0.
//   - fakeHang: the archive, then neither exits nor closes its output for
//     fakeSlow; then it exits 0, as git does.
//   - fakeSlowStart: does nothing for fakeSlow, then writes the archive and
//     exits 0: a git slow to start on a busy machine.
//   - fakeSlowWrite: writes the archive in pieces of slowPiece bytes spread
//     over fakeSlow, then exits 0: a git slow to write on a busy machine.
//   - fakeFailAfter: the archive and the padding, then the failure text on
//     stderr and exit failCode: git failing after its whole output.
//   - fakeFail: the failure text on stderr and exit failCode, nothing on
//     stdout: git failing outright.
//   - fakeHangAtInit: the archive, then exit 0, as git does; but asked to
//     init the copy's repository — the first git command after the archive —
//     it does nothing for fakeSlow before handing the init to the real git:
//     a copy held up after the archive, at making the copy's repository.
//     It holds on at the first command after the archive so that no real git
//     it handed a command to can be running when Copy's limit kills it
//     (review r3 中1: on Windows that real git would outlive it and hold the
//     test's temporary directory).
//
// Which command git is asked for is read as the first argument that is not
// an option (gitCommand): a Copy that put a global option taking a value
// of its own (-C dir, -c key=value) before the command would not be seen
// asking for an archive or an init, and these tests would fail it (review
// r1 低2, r3 低2).
//
// No git here holds on for ever: each that holds on ends by itself, the way
// git does, fakeSlow later. Only a limit that stops git makes the copy end
// before that; a Copy that lets git run past its limit sees git end well
// and has no failure to report.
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
	fakeModeVar    = "MINGOS_FAKEGIT_MODE"    // the variables start with MINGOS_, not GIT_: the copy's environment keeps them
	fakeRealVar    = "MINGOS_FAKEGIT_REAL"    // the real git's path
	fakeLogVar     = "MINGOS_FAKEGIT_LOG"     // a file the fake appends what it did to
	fakeArchiveVar = "MINGOS_FAKEGIT_ARCHIVE" // a file holding the real git's archive of the commit
	fakeCommitVar  = "MINGOS_FAKEGIT_COMMIT"  // the commit that archive is of

	fakePad        = "pad"
	fakeHang       = "hang"
	fakeFailAfter  = "fail-after"
	fakeFail       = "fail"
	fakeSlowStart  = "slow-start"
	fakeSlowWrite  = "slow-write"
	fakeHangAtInit = "hang-at-init"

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
	os.Exit(runFakeGit(mode, os.Getenv(fakeRealVar), os.Getenv(fakeLogVar), os.Getenv(fakeArchiveVar), os.Getenv(fakeCommitVar), os.Args[1:]))
	return true
}

func runFakeGit(mode, real, logPath, archivePath, commit string, args []string) int {
	if real == "" || archivePath == "" || commit == "" {
		fmt.Fprintln(os.Stderr, "fake git:", fakeRealVar, fakeArchiveVar, "and", fakeCommitVar, "must be set")
		return 97
	}
	logf := func(format string, a ...any) {
		f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
		if err == nil {
			fmt.Fprintf(f, format+"\n", a...)
			f.Close()
		}
	}
	cmdName := gitCommand(args)
	if mode == fakeHangAtInit && cmdName == "init" {
		logf("%s: asked to init; holding on for %v", mode, fakeSlow)
		time.Sleep(fakeSlow)
		logf("%s: initialising after all", mode)
	}
	if cmdName != "archive" {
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
	if len(args) == 0 || args[len(args)-1] != commit {
		fmt.Fprintf(os.Stderr, "fake git: asked for an archive with %q; it holds one of %s only\n", args, commit)
		return 91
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
	data, err := os.ReadFile(archivePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake git: reading the archive:", err)
		return 95
	}
	archive := bytes.NewBuffer(data)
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
	if mode == fakeSlowStart || mode == fakeHangAtInit {
		logf("%s: wrote the archive (%d bytes)", mode, archive.Len())
		return 0
	}
	if mode == fakeHang {
		logf("%s: wrote the archive (%d bytes); holding stdout open for %v", mode, archive.Len(), fakeSlow)
		time.Sleep(fakeSlow)
		logf("%s: ending after all", mode)
		return 0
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

// gitCommand is the command git is asked for: the first argument that is
// not an option.
func gitCommand(args []string) string {
	for _, a := range args {
		if len(a) > 0 && a[0] == '-' {
			continue
		}
		return a
	}
	return ""
}
