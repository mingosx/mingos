package candidate_test

// Taking the candidate's content out (Copy), against the fake git of
// fakegit_test.go. Intent 2026-12-17「Windows 放回必过名单：取副本读完包尾再等 git 退出」.
//
// Each test bounds itself: the context it gives Copy is cancelled (not
// timed out) a while after the limit it passes, so an implementation that
// never ends returns there with an error the assertions reject, instead of
// hanging the package. A cancelled context is not Copy's own time limit
// (开发标准 1.6「判超时锚本调用点自己的中止来源，分清「自己超时」与「外部取消」」).

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-test/internal/candidate"
)

// fakeCopy prepares a repository with one commit (candidateRepo), resolves
// HEAD with the real git, takes the real git's archive of that commit into
// a file of its own (the one the fake will write), and gives the git a copy
// is to be taken with: the fake, in mode, handing every command but
// archive to the real git. It returns the candidate, that git, a
// destination that does not exist yet, and the fake's log.
func fakeCopy(t *testing.T, mode string) (candidate.Candidate, candidate.Git, string, string) {
	t.Helper()
	top, _, g := candidateRepo(t)
	c, err := candidate.Resolve(context.Background(), g, top, "HEAD")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("this test binary, which is the fake git: %v", err)
	}
	side := t.TempDir()
	cmd := exec.Command(g.Path, "archive", "--format=tar", c.Commit)
	cmd.Dir, cmd.Env = top, g.Env
	archive, err := cmd.Output()
	if err != nil {
		t.Fatalf("the real git archive of %s: %v", c.Commit, err)
	}
	archivePath := filepath.Join(side, "archive.tar")
	if err := os.WriteFile(archivePath, archive, 0o644); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(side, "fakegit.log")
	fake := candidate.Git{Path: self, Env: append(slices.Clone(g.Env),
		fakeModeVar+"="+mode, fakeRealVar+"="+g.Path, fakeLogVar+"="+logPath,
		fakeArchiveVar+"="+archivePath, fakeCommitVar+"="+c.Commit)}
	return c, fake, filepath.Join(t.TempDir(), "copy"), logPath
}

// copyWithin runs Copy with limit, under a context cancelled after cancelAt.
func copyWithin(t *testing.T, c candidate.Candidate, g candidate.Git, dst string, limit, cancelAt time.Duration) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := time.AfterFunc(cancelAt, cancel)
	defer stop.Stop()
	return candidate.Copy(ctx, g, c, dst, limit)
}

func readLog(t *testing.T, logPath string) string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("the fake git's log %s: %v; git archive was never asked for", logPath, err)
	}
	return string(data)
}

// roomyLimit is the limit of the copies that must not reach it: three
// times fakeSlow (90s). A copy starts git five times (archive, init, add,
// commit, rev-parse), each through the fake: these copies stay clear of
// the limit while the five together take under 90s — a machine making
// each of them 30s slow would make a right implementation fail them too
// (review r2 低1); the hosted machines take well under a second. roomyCancel
// ends a copy that never ends a little later, inside the tier-2 time limit
// of a test (2m; the entry sums it per package).
const (
	roomyLimit  = 3 * fakeSlow
	roomyCancel = roomyLimit + 10*time.Second
)

// errorCode is the code of a *cli.Error, or "" and false.
func errorCode(err error) (*cli.Error, bool) {
	var e *cli.Error
	return e, errors.As(err, &e)
}

// 怎么做「解包读到包尾标记之后，把 git 的标准输出读到文件尾，再等 git 退出」; 测什么「假 git 在包尾标记
// 后再写超过 64KB 的空白、写不完不退出——取副本在时限内成功，副本的内容与包里的一致；没有这次改动时它卡到
// 时限（改回去必红）」.
// Oracle: the fake's archive is the real git's archive of a commit whose
// files the test wrote (candidateRepo); after it come padBytes zero bytes
// that block the fake until they are read. Copy must return nil — before
// its limit, which would make it an error — and the copy must hold exactly
// those files, byte for byte; the fake's log must say it wrote every byte
// and so got to exit by itself (a Copy that killed it after the marker
// and called that success is caught there). Without the change, Copy stops
// reading at the marker and waits for a git that cannot finish: it fails
// at the context's cancellation.
//
//mingos:tier 2
func TestCopyReadsGitArchiveToItsEndBeyondTheEndOfArchiveMarker(t *testing.T) {
	c, fake, dst, logPath := fakeCopy(t, fakePad)
	if err := copyWithin(t, c, fake, dst, roomyLimit, roomyCancel); err != nil {
		t.Fatalf("Copy with %d bytes after the end-of-archive marker: %v; want the copy made", padBytes, err)
	}
	want := map[string]string{"a.go": "package a\n\nconst Limit = 10\n", "go.mod": "module sample.invalid/a\n\ngo 1.27\n"}
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if e.Name() != ".git" {
			got = append(got, e.Name())
		}
	}
	if !slices.Equal(got, []string{"a.go", "go.mod"}) {
		t.Errorf("the copy holds %q besides .git; want exactly the commit's a.go and go.mod", got)
	}
	for name, content := range want {
		data, err := os.ReadFile(filepath.Join(dst, name))
		if err != nil {
			t.Errorf("the copy's %s: %v", name, err)
		} else if string(data) != content {
			t.Errorf("the copy's %s is %q; want the commit's %q", name, data, content)
		}
	}
	if log := readLog(t, logPath); !strings.Contains(log, fakePad+": wrote the archive") || !strings.Contains(log, " and 1048576 bytes after it") {
		t.Errorf("the fake git's log is %q; want it to have written the archive and all 1048576 bytes after it — Copy must read them, not end git", log)
	}
}

// limitInText is how a text can name the limit TestCopyAtItsTimeLimitReportsATimeout
// passes, 1500ms: Go's own rendering (1.5s), or seconds or milliseconds
// written out.
var limitInText = regexp.MustCompile(`1\.5 ?s|1500 ?ms`)

// 他要什么「取副本卡到时限被杀时，报的是超时，不再报成「git archive: exit status 1」」; 怎么做「到取副本
// 时限被杀的那条路，错误对象在机读上分得出是自己的时限到了…，说明里带时限」; 测什么「假 git 写完不退出也
// 不关输出——到时限后错误对象的机读信号是超时那一种、说明里带时限」; [裁] 2026-12-17 17:01「要的是每一趟
// 都绿，不是机器不忙时绿…假 git 起得慢、写得慢、机器忙（慢到 30 秒），这条的结局仍只由被测代码决定」.
// Oracle: in every row the copy cannot be done within the limit given,
// 1500ms, however fast or slow the machine is, and git ends well by itself
// about fakeSlow (30s) later if nothing stops it:
//   - git writes the archive and then holds stdout open without exiting;
//   - git does nothing for fakeSlow (30s) before writing the archive;
//   - git writes the archive in pieces spread over fakeSlow;
//   - git writes the archive and ends, but holds on when asked to init the
//     copy's repository: the limit comes while that repository is being made
//     ([裁] 2026-12-17 17:01「时限盖整个取副本…卡在哪一步到时限都报超时」;
//     review r2 拿不准 Q1).
//
// The error must carry the code copy_timed_out — the timeout's own code,
// chosen over a field of copy_failed because a caller's next step differs
// (开发标准 3.3: a reused code must point the same way to a fix; copy_failed
// points at git) — and its message must name the limit. Where git is when
// the limit comes (not started, half way through the archive, or past it)
// is up to the machine; the outcome is not: the limit ends the copy in each
// case. On a machine so busy that the limit comes before the first row's
// git has written its archive, or before the last row's has been asked to
// init, that row takes another row's path — logged, not failed; on every
// path, when the limit comes, no git the fake started is running. An
// implementation whose limit does not stop git — it ignores the limit,
// keeps it without ending git there, or covers the archive only — sees
// git end well about 30s in and makes the copy (no error): red. The
// context is cancelled only at 4×fakeSlow (120s, eighty times the limit;
// 测试标准 4.2「真定时器的时序竞速，前提相差至少十倍」). Such an implementation gets
// through only if git's own end comes after that: the copy then starts
// git five times (archive, init, add, commit, rev-parse) and ends about
// 30s plus five starts in, so a machine making every start of git more
// than 18s slow lets it through (review r2 低2, r3 低1) — within the
// intent's 30s of slowness, past what the hosted machines take (well under
// a second). Without the change every row ends without copy_timed_out.
// It waits for a real timer (1.5s per row): tier 3 (测试标准 2.3「真等待」); a
// wrong implementation takes up to 4×fakeSlow a row, within the tier-3
// time limit of 10m.
//
//mingos:tier 3
func TestCopyAtItsTimeLimitReportsATimeout(t *testing.T) {
	const limit = 1500 * time.Millisecond
	for _, r := range []struct{ name, mode string }{
		{"git writes the archive and holds on past the limit", fakeHang},
		{"git starts slower than the limit", fakeSlowStart},
		{"git writes slower than the limit", fakeSlowWrite},
		{"git holds on at making the copy's repository", fakeHangAtInit},
	} {
		t.Run(r.name, func(t *testing.T) {
			c, fake, dst, logPath := fakeCopy(t, r.mode)
			err := copyWithin(t, c, fake, dst, limit, 4*fakeSlow)
			e, ok := errorCode(err)
			if !ok || e.Code != "copy_timed_out" {
				t.Fatalf("Copy from a git that cannot be done within %v: %v; want an error with code copy_timed_out", limit, err)
			}
			if !limitInText.MatchString(e.Message) {
				t.Errorf("the timeout's message %q does not name the limit, %v", e.Message, limit)
			}
			log, _ := os.ReadFile(logPath)
			if r.mode == fakeHang && !strings.Contains(string(log), fakeHang+": wrote the archive") {
				t.Logf("the fake git had not written its archive when the limit came (log %q): this run took the slow rows' path", log)
			}
			if r.mode == fakeHangAtInit && !strings.Contains(string(log), fakeHangAtInit+": asked to init") {
				t.Logf("the limit came before the copy got to its init (log %q): this run took an earlier row's path", log)
			}
		})
	}
}

// failCodeInText finds failCode as a number of its own in a text (not as
// two digits of a commit id).
var failCodeInText = regexp.MustCompile(`\b77\b`)

// 怎么做「git 自己非零退出的那条路不变」与「弃了的：…不等 git 退出（丢掉 git 自己的失败）」; 测什么
// 「对照：假 git 自己非零退出并写了错误原文的，照旧报 git 失败、带出退出码与原文，不被说成超时」.
// Oracle: the fake exits 77 with failText on stderr. The error must carry
// copy_failed — not copy_timed_out — with the exit code and failText in
// its message. Two rows:
//   - git failing outright, nothing on stdout: what Copy did before the
//     change too (this row guards it; it is green without the change).
//   - git failing after the archive and padBytes more: Copy reads to the
//     end and still reports git's failure — an implementation that ends git
//     once it has the archive, or takes the copy as made without waiting
//     for git's exit, loses it. Without the change this row ends at the
//     cancellation as copy_failed without git's code or text.
//
// The limit is far off (roomyLimit): no row may end at it, however slow
// the machine makes git (fakeSlow).
//
//mingos:tier 2
func TestCopyReportsGitsOwnFailureWithItsCodeAndTextNotAsATimeout(t *testing.T) {
	for _, r := range []struct{ name, mode string }{
		{"git fails with nothing written", fakeFail},
		{"git fails after the archive and the padding after it", fakeFailAfter},
	} {
		t.Run(r.name, func(t *testing.T) {
			c, fake, dst, logPath := fakeCopy(t, r.mode)
			err := copyWithin(t, c, fake, dst, roomyLimit, roomyCancel)
			e, ok := errorCode(err)
			if !ok || e.Code != candidate.CodeCopyFailed {
				t.Fatalf("Copy from a git that exits %d: %v; want an error with code %s", failCode, err, candidate.CodeCopyFailed)
			}
			if !failCodeInText.MatchString(e.Message) || !strings.Contains(e.Message, failText) {
				t.Errorf("the message %q does not carry git's exit code %d and its text %q", e.Message, failCode, failText)
			}
			if r.mode == fakeFailAfter {
				if log := readLog(t, logPath); !strings.Contains(log, " and 1048576 bytes after it") {
					t.Errorf("the fake git's log is %q; want all 1048576 bytes after the archive written before git failed", log)
				}
			}
		})
	}
}
