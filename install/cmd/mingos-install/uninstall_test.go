//go:build unix

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mingosx/mingos/install/internal/receipt"
)

// Intent 测什么「卸掉只删它自己装的东西」:「卸后假家目录与装前逐项相同（数据目录下的 `mingos` 不在、
// `~/.local/bin` 只剩原有的）；假的 `agy`、假的 shell 配置、别的文件与链接字节和身份都不变…；原本就有的目
// 录留着」; [裁] 2026-12-16 00:51 ②: the side lock alone may stay. 怎么做「卸载不需要来源」
// 「不要 `--yes`」.
// Oracle: the snapshot of the whole home before the install — every entry's
// kind, permissions, identity, and for files time and content — against the
// one after `mingos uninstall` (through the installed root, as he will type
// it, unattended, without --yes). The release sits in the fixed release
// directory as on the real machine. Three homes: one with nothing below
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
			copyDir(t, rel.dir, w.fixedRelease())
			s0 := w.snap()
			w.firstInstall(w.fixedRelease())
			outside := snapshotWith(true, w.tmp, w.cwd)
			w.rootRun(w.env(), "uninstall").outcome(t, "uninstalled")
			w.sameAs(outside, snapshotWith(true, w.tmp, w.cwd), "the uninstall wrote into its TMPDIR or working directory")
			w.sameButLock(s0, w.snap(), "after uninstall the home differs from before the install")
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

// Intent 测什么「卸掉只删它自己装的东西」:「什么都没了再卸 → 本已达成」. Oracle: on a home the
// installer never touched, and again right after an uninstall, the outcome
// is already_uninstalled, exit 0, and nothing but the lock is written.
//
//mingos:tier 2
func TestUninstallWithNothingInstalledIsAlreadyDone(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src := copyRelease(t, rel)
	before := w.snapStrict()
	w.run(installerIn(src), w.env(), "uninstall").outcome(t, "already_uninstalled")
	w.sameButLock(before, w.snapStrict(), "uninstalling nothing wrote")

	w.firstInstall(src)
	w.run(installerIn(src), w.env(), "uninstall").outcome(t, "uninstalled")
	before = w.snapStrict()
	w.run(installerIn(src), w.env(), "uninstall").outcome(t, "already_uninstalled")
	w.sameButLock(before, w.snapStrict(), "uninstalling twice wrote the second time")
}

// Intent 测什么「卸掉只删它自己装的东西」:「来源已不在时输出写明复原要先重编」; 怎么做「能从发布目录重装复原，
// 不算破坏性操作…安装记录里的来源已不在时，输出写明复原要先重编」. Oracle: source_present false
// once the recorded release directory is deleted; the control in the same
// test, with it still there, says true.
//
//mingos:tier 2
func TestUninstallSaysWhetherTheRecordedSourceIsStillThere(t *testing.T) {
	rel := built(t, "A")
	for _, present := range []bool{true, false} {
		w := newWorld(t)
		src := copyRelease(t, rel)
		w.firstInstall(src)
		if !present {
			if err := os.RemoveAll(src); err != nil {
				t.Fatal(err)
			}
		}
		obj := w.rootRun(w.env(), "uninstall").outcome(t, "uninstalled")
		if got := flag(t, obj, "source_present"); got != present {
			t.Errorf("source still there: %v; uninstall says source_present %v", present, got)
		}
	}
}
