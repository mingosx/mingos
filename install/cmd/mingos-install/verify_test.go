//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// badRelease is a copy of a good release changed by edit; sums says
// whether SHA256SUMS is written again afterwards (so the change passes the
// integrity check and only the next check can catch it).
func badRelease(t *testing.T, base release, sums bool, edit func(dir string)) string {
	t.Helper()
	dir := copyRelease(t, base)
	edit(dir)
	if sums {
		if err := writeSums(dir); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func replaceFile(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := os.WriteFile(p, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

// refusedAndUntouched installs A, then runs the installed installer (A's
// code, as an upgrade would) on src and checks: the error code, the home
// unchanged but for the lock, no temporary file, and the root still A.
func refusedAndUntouched(t *testing.T, a release, src, code string, limit time.Duration) {
	t.Helper()
	w := newWorld(t)
	w.furnish()
	w.firstInstall(copyRelease(t, a))
	before := w.snap()
	r := w.runWith(runOpts{timeout: limit}, w.installerPath(), w.env(), "install", "--from", src)
	r.errorObject(t, code)
	w.sameAs(w.withoutLock(before), w.withoutLock(w.snap()), "a refused release changed the home")
	w.noTempFiles()
	if c := w.rootVersion(); c != a.commit {
		t.Errorf("after the refusal mingos --version reports %q; want the old %q", c, a.commit)
	}
}

// Intent 测什么「确认完整」:「`SHA256SUMS` 那一行不符、缺行、文件被截短 → 拒绝、目标一字节不动、不留临时文
// 件，各报一个 code」([裁] 2026-12-16 00:51 ④: one code for the group, release_damaged);
// 替身「坏的发布物用改一个字节、截短…造」.
// Oracle: each bad release made from release B's real files by one change;
// the home byte for byte and entry for entry as before (lock aside), the
// old root still answering. Each row breaks one file of the two.
//
//mingos:tier 2
func TestAReleaseSHA256SUMSDoesNotVouchForIsRefusedAndNothingIsWritten(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	rows := []struct {
		name string
		edit func(dir string)
	}{
		{"one byte of the root changed", func(dir string) {
			p := filepath.Join(dir, relName(rootProg))
			data := []byte(string(b.files[relName(rootProg)]))
			data[len(data)/2] ^= 0xff
			replaceFile(t, p, data)
		}},
		{"the installer's line missing from SHA256SUMS", func(dir string) {
			p := filepath.Join(dir, sumsName)
			var kept []string
			for _, line := range strings.SplitAfter(string(b.files[sumsName]), "\n") {
				if line != "" && !strings.HasSuffix(strings.TrimSpace(line), "  "+relName(installerProg)) {
					kept = append(kept, line)
				}
			}
			if err := os.WriteFile(p, []byte(strings.Join(kept, "")), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"the root cut short", func(dir string) {
			data := b.files[relName(rootProg)]
			replaceFile(t, filepath.Join(dir, relName(rootProg)), data[:len(data)/2])
		}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			refusedAndUntouched(t, a, badRelease(t, b, false, r.edit), "release_damaged", time.Minute)
		})
	}
}

// Intent 测什么「与预期一致（从提交干净的代码编的那一版）」:「主包不对、平台不对、没有提交号、`modified` 为
// 真、两个程序提交号不同、发布目录里没有本平台的程序 → 各自拒绝、什么都不写」; 怎么做「与预期一致（不运行就读
// 程序自带的构建信息…）」.
// Oracle: each row breaks one of the conditions only — the program is
// built by the real toolchain, SHA256SUMS rewritten so integrity holds:
// another main package of the same clean commit (the installer under the
// root's name); the same source for another platform; built without
// version control; built from a tree with an uncommitted change; the root
// of B with the installer of A; this platform's root removed with its line.
// Code release_unexpected ([裁] ④); nothing written but the lock.
//
//mingos:tier 2
func TestAReleaseNotBuiltAsExpectedIsRefusedAndNothingIsWritten(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	fromA := func(name string, vcs bool, dirty bool, env ...string) []byte {
		return single(t, name, func(dir string) (string, error) {
			tr := a.tree // the same commit as release A's installer
			if dirty {
				var err error
				if tr, err = tr.clone("single-tree-" + name); err != nil {
					return "", err
				}
				if err := os.WriteFile(filepath.Join(tr.src, "uncommitted.txt"), []byte("a change\n"), 0o644); err != nil {
					return "", err
				}
			}
			out := filepath.Join(dir, "mingos")
			return out, tr.build(rootPkg, out, vcs, env...)
		})
	}
	goos, goarch := otherPlatform()
	rows := []struct {
		name string
		edit func(dir string)
	}{
		{"another main package under the root's name", func(dir string) {
			replaceFile(t, filepath.Join(dir, relName(rootProg)), a.files[relName(installerProg)])
		}},
		{"built for another platform", func(dir string) {
			replaceFile(t, filepath.Join(dir, relName(rootProg)), fromA("other-platform", true, false, "GOOS="+goos, "GOARCH="+goarch))
		}},
		{"no commit recorded", func(dir string) {
			replaceFile(t, filepath.Join(dir, relName(rootProg)), fromA("novcs", false, false))
		}},
		{"built from a modified tree", func(dir string) {
			replaceFile(t, filepath.Join(dir, relName(rootProg)), fromA("dirty", true, true))
		}},
		{"the two programs from different commits", func(dir string) {
			replaceFile(t, filepath.Join(dir, relName(installerProg)), b.files[relName(installerProg)])
		}},
		{"no root for this platform", func(dir string) {
			if err := os.Remove(filepath.Join(dir, relName(rootProg))); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			refusedAndUntouched(t, a, badRelease(t, a, true, r.edit), "release_unexpected", time.Minute)
		})
	}
}

// Intent 测什么「起得来」:「临时文件跑 `--version` 退非 0…、报错程序名或提交号 → 拒绝、原来的 `mingos`
// 照常能用」; 怎么做「起得来（在临时文件上跑 `--version`，有时限，退 0、恰一份 JSON、程序名与提交号对得
// 上）」.
// Oracle: releases built clean from one commit each, both programs from it,
// in which one program's --version is replaced before main runs: the root
// exits 7, the root names another program, the root names another commit,
// the installer exits 7. Their build information is right, so only running
// them tells. Code release_wont_start ([裁] ④); the old root answers with
// its own commit afterwards, and no temporary file is left.
//
//mingos:tier 2
func TestAReleaseWhoseProgramsDoNotStartRightIsRefusedAndTheOldRootStillWorks(t *testing.T) {
	a := built(t, "A")
	for _, v := range []string{"root-exit", "root-wrong-name", "root-wrong-commit", "installer-exit"} {
		t.Run(v, func(t *testing.T) {
			refusedAndUntouched(t, a, copyRelease(t, built(t, v)), "release_wont_start", time.Minute)
		})
	}
}

// Intent 测什么「起得来」:「…挂住超过时限 → 拒绝、原来的 `mingos` 照常能用」; 怎么做「有时限」.
// Oracle: a clean release whose root's --version never returns and writes
// its pid first; the installer gives up by itself — inside this test's
// bound of four minutes — with release_wont_start, the old root answers,
// and the hung program it started is gone (a limit that leaves it running
// has not ended the wait). Tier 3: it waits for the installer's own clock.
//
//mingos:tier 3
func TestAReleaseWhoseRootHangsOnVersionIsRefusedWithinTheLimit(t *testing.T) {
	a, hang := built(t, "A"), built(t, "root-hang")
	pids := probeLog("root-hang")
	_ = os.Remove(pids)
	t.Cleanup(func() { killPids(pidsIn(t, pids)) })
	refusedAndUntouched(t, a, copyRelease(t, hang), "release_wont_start", 4*time.Minute)
	started := pidsIn(t, pids)
	if len(started) == 0 {
		t.Fatalf("the hanging root was never started (%s is empty)", pids)
	}
	for _, pid := range started {
		// The installer has ended; a killed child of it is reaped by the
		// system shortly after: poll for that event, bounded.
		deadline := time.Now().Add(10 * time.Second)
		for alive(pid) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if alive(pid) {
			t.Errorf("the hanging --version (pid %d) is still running after the installer gave up", pid)
		}
	}
}
