//go:build unix

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mingosx/mingos/install/internal/receipt"
)

// Intent 测什么「卸掉只删它自己装的东西」:「卸后假家目录与装前逐项相同（数据目录下的 `mingos` 不在、
// `~/.local/bin` 只剩原有的）；假的 `agy`、假的 shell 配置、别的文件与链接字节和身份都不变…；原本就有的目
// 录留着」; 怎么做「卸载不需要来源」「不要 `--yes`」; intent 2026-12-26「mingos 放过的东西卸完一样不剩
// （含锁文件），别人的文件不碰」.
// Oracle: the snapshot of the whole home before the install — every entry's
// kind, permissions, identity, and for files time and content — against the
// one after `mingos uninstall` (through the installed root, as he will type
// it, unattended, without --yes); the lock is gone too. Three homes: one with nothing below
// .local, where every directory is the installer's own to remove; one of
// the real machine's shape (agy in .local/bin, another program in
// .local/share, no mingos directory); and that one with another
// component's manifest already in the components directory.
//
//mingos:tier 2
func TestUninstallRemovesOnlyWhatItInstalled(t *testing.T) {
	rel := built(t, "A")
	for _, shape := range []string{"bare home", "the real machine's shape", "another component there first"} {
		t.Run(shape, func(t *testing.T) {
			w := newWorld(t)
			if shape != "bare home" {
				w.furnish()
			}
			if shape == "another component there first" {
				w.otherComponent()
			}
			s0 := w.snap()
			w.firstInstall(copyRelease(t, rel))
			outside := snapshotWith(true, w.tmp, w.cwd)
			w.rootRun(w.env(), "uninstall").outcome(t, "uninstalled")
			w.sameAs(outside, snapshotWith(true, w.tmp, w.cwd), "the uninstall wrote into its TMPDIR or working directory")
			w.sameAfterUninstall(s0, w.snap(), "after uninstall the home differs from before the install")
		})
	}
}

// Intent 测什么「卸掉只删它自己装的东西」:「被改过的装下的文件留下并报出」; 怎么做「被改过的装下的文件留下并
// 报出」; [裁] 2026-12-16 00:51: it exits 0 — the changed file is no longer the one
// it installed. Oracle: the root changed by one appended byte after the
// install; the release's installer uninstalls (the changed root may not
// run); the root is still there byte for byte as changed and its path is
// listed under kept; the installer, the manifest and the record are gone.
//
//mingos:tier 2
func TestUninstallLeavesAndReportsAnInstalledFileThatWasChanged(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src := copyRelease(t, rel)
	w.firstInstall(src)
	changed := append(w.read(w.rootPath()), '\n')
	w.writeBytes(w.rootPath(), changed, 0o755)

	obj := w.run(installerIn(src), w.env(), "uninstall").outcome(t, "uninstalled")
	kept := field[[]struct {
		Path string `json:"path"`
	}](t, obj, "kept")
	if len(kept) != 1 || kept[0].Path != w.rootPath() {
		t.Errorf("kept %+v; want exactly the changed root %s", kept, w.rootPath())
	}
	if got, err := os.ReadFile(w.rootPath()); err != nil || !bytes.Equal(got, changed) {
		t.Errorf("the changed root was not left as it was: %v", err)
	}
	for _, p := range []string{w.installerPath(), w.manifestPath(), w.receiptPath()} {
		if exists(p) {
			t.Errorf("%s is still there after uninstall", p)
		}
	}
}

// Intent 测什么「卸掉只删它自己装的东西」; 怎么做「它建出的目录只在空时删，原本就有的不碰」.
// Oracle: on the real machine's shape the installer creates
// .local/share/mingos and everything below it; another component's
// manifest put into its components directory, and a stranger's file into
// its programs directory, after the install. Uninstall leaves both files
// and the directories holding them, and removes what it installed. Wrong
// ways this catches: removing a recorded directory with all it holds;
// removing it without looking whether it is empty; taking the components
// directory for its own whole.
//
//mingos:tier 2
func TestUninstallKeepsADirectoryItCreatedWhenSomethingElseIsInIt(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src := copyRelease(t, rel)
	w.firstInstall(src)
	if rc := w.readReceipt(); !slices.Contains(rc.Dirs, w.components()) || !slices.Contains(rc.Dirs, filepath.Dir(w.installerPath())) {
		t.Fatalf("the install record does not list %s and %s among the directories it created: %q", w.components(), filepath.Dir(w.installerPath()), rc.Dirs)
	}
	other := filepath.Join(w.components(), "later.json")
	stranger := filepath.Join(filepath.Dir(w.installerPath()), "someone-else")
	w.writeFile(other, `{"min_reader_version": 1, "min_writer_version": 1, "program": "/bin/echo", "words": [{"name": "later", "description": "installed later"}]}`, 0o644)
	w.writeFile(stranger, "not the installer's\n", 0o755)
	w.run(installerIn(src), w.env(), "uninstall").outcome(t, "uninstalled")
	for _, p := range []string{other, stranger} {
		if !exists(p) {
			t.Errorf("%s, not the installer's, was removed with its directory", p)
		}
	}
	for _, p := range []string{w.rootPath(), w.installerPath(), w.manifestPath(), w.receiptPath()} {
		if exists(p) {
			t.Errorf("%s is still there after uninstall", p)
		}
	}
}

// Intent 测什么「卸掉只删它自己装的东西」:「卸到一半被杀，用发布目录里的安装程序再卸收敛」; 怎么做「卸载：在
// 锁里按安装记录，顺序是登记 → 根 → 安装程序 → 安装记录 → 它建出的空目录」. Preset states, the
// test author's, not real kills (替身「加预置每一种提交前缀状态」): one, two, three files
// already removed in that order, the record still there. Oracle: the
// release's installer — the manifest gone, `mingos uninstall` no longer
// reaches it — brings the home back to before the install.
//
//mingos:tier 2
func TestEveryPresetUninstallPrefixConvergesWithTheReleaseInstaller(t *testing.T) {
	rel := built(t, "A")
	order := []receipt.Role{receipt.RoleManifest, receipt.RoleRoot, receipt.RoleInstaller}
	for n := 1; n <= len(order); n++ {
		t.Run(string(order[n-1])+" and those before it removed", func(t *testing.T) {
			w := newWorld(t)
			w.furnish()
			src := copyRelease(t, rel)
			s0 := w.snap()
			w.firstInstall(src)
			for _, role := range order[:n] {
				if err := os.Remove(w.installed()[role]); err != nil {
					t.Fatal(err)
				}
			}
			w.run(installerIn(src), w.env(), "uninstall").outcome(t, "uninstalled")
			w.sameButLock(s0, w.snap(), "an interrupted uninstall, run again, left the home different")
		})
	}
	// [裁] 2026-12-16 ③: killed between removing the record and removing the
	// directories it created is a known gap — the empty directories stay; a
	// rerun only says it is done.
	t.Run("all removed, the record too, the directories it created left", func(t *testing.T) {
		w := newWorld(t)
		w.furnish()
		src := copyRelease(t, rel)
		w.firstInstall(src)
		for _, p := range append(slices.Collect(mapValues(w.installed())), w.receiptPath()) {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
		w.run(installerIn(src), w.env(), "uninstall").outcome(t, "already_uninstalled")
	})
}

// Intent 测什么「卸掉只删它自己装的东西」:「什么都没了再卸 → 本已达成」; intent 2026-12-26 测什么「没装过
// 时再卸一次，也不留锁文件」. Oracle: on a home the installer never touched, and
// again right after an uninstall, the outcome is already_uninstalled, exit
// 0, and the home is as it was, no lock in it.
//
//mingos:tier 2
func TestUninstallWithNothingInstalledIsAlreadyDoneAndLeavesNoLock(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src := copyRelease(t, rel)
	before := w.snap()
	w.run(installerIn(src), w.env(), "uninstall").outcome(t, "already_uninstalled")
	w.sameAfterUninstall(before, w.snap(), "uninstalling nothing left something")

	w.firstInstall(src)
	w.run(installerIn(src), w.env(), "uninstall").outcome(t, "uninstalled")
	w.run(installerIn(src), w.env(), "uninstall").outcome(t, "already_uninstalled")
	w.sameAfterUninstall(before, w.snap(), "uninstalling twice left something")
}

// Intent 2026-12-26 怎么做「卸载删掉目录会让正在等的安装失败」「等锁的一方重试时重新建目录」, 测什么「卸载放锁时有安装在
// 等 → 那个安装照样装成」.
// Oracle: an uninstall held inside the lock by a named pipe in place of the
// record it reads; an install seen waiting on the lock; the uninstall let
// through takes everything away, lock included, and the install still ends
// installed, whole.
//
//mingos:tier 2
func TestAnInstallWaitingOutAnUninstallStillInstalls(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	src, next := copyRelease(t, a), copyRelease(t, b)
	w.firstInstall(src)
	gate := newFifoGate(t, w.receiptPath())
	un := w.start(runOpts{}, installerIn(src), w.env(), "uninstall")
	gate.waitReader(t, un, time.Minute)
	in := w.start(runOpts{}, installerIn(next), w.env(), "install", "--from", next)
	for deadline := time.Now().Add(30 * time.Second); !hasOpen(t, in.cmd.Process.Pid, w.lockPath()); {
		if in.exited() || time.Now().After(deadline) {
			t.Fatalf("the install was not seen waiting for the lock the uninstall holds (ended: %v)", in.exited())
		}
		time.Sleep(20 * time.Millisecond) // polling for an event, bounded
	}
	gate.release(t)
	un.wait(t, time.Minute).outcome(t, "uninstalled")
	in.wait(t, time.Minute).outcome(t, "installed")
	w.hasVersion(b)
}
