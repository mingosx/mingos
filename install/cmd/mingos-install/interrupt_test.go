//go:build unix

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/receipt"
)

// captured is what a real install left: each installed file's bytes and
// mode, and the record.
type captured struct {
	data map[receipt.Role][]byte
	mode map[receipt.Role]os.FileMode
	rc   receipt.Receipt
}

func (w *world) capture() captured {
	w.t.Helper()
	c := captured{data: map[receipt.Role][]byte{}, mode: map[receipt.Role]os.FileMode{}, rc: w.readReceipt()}
	for role, p := range w.installed() {
		c.data[role] = w.read(p)
		info, err := os.Stat(p)
		if err != nil {
			w.t.Fatal(err)
		}
		c.mode[role] = info.Mode().Perm()
	}
	return c
}

// commitOrder is the order the installer renames its files into place
// (intent 怎么做「安装程序 → 登记 → 根 → 安装记录把在途那一份转成已装」).
var commitOrder = []receipt.Role{receipt.RoleInstaller, receipt.RoleManifest, receipt.RoleRoot}

// prefix is one state an install can be stopped in between two commit
// points: which files are renamed into place, which still sit in their
// temporary file (cut short or whole).
type prefix struct {
	name      string
	committed int  // how many of commitOrder are in place
	temps     bool // the files not yet in place sit in their temporary files
	cutShort  bool // the root's temporary file is cut short
}

// prefixes are the states the preset tests put a home in. They are the
// test author's states, written by hand (intent 替身:「预置状态是写测试的人想出来的，读数里写
// 明它不冒充「真杀在提交点之间」」): they do not stand for a real kill between
// two commit points.
var prefixes = []prefix{
	{name: "in-flight record written, no temporary file yet"},
	{name: "every temporary file written, the root's cut short", temps: true, cutShort: true},
	{name: "installer renamed into place", committed: 1, temps: true},
	{name: "installer and manifest renamed into place", committed: 2, temps: true},
	{name: "all three in place, the record still in flight", committed: 3},
}

// put writes the files of a prefix state: those committed from next, the
// rest from prev (nil: absent), and the temporary files of the rest.
func (w *world) put(st prefix, next, prev *captured) {
	w.t.Helper()
	for i, role := range commitOrder {
		p := w.installed()[role]
		_ = os.Remove(p)
		if i < st.committed {
			w.writeBytes(p, next.data[role], next.mode[role])
			continue
		}
		if prev != nil {
			w.writeBytes(p, prev.data[role], prev.mode[role])
		}
		if st.temps {
			data := next.data[role]
			if st.cutShort && role == receipt.RoleRoot {
				data = data[:len(data)/3]
			}
			tmp := layout.TempName(p)
			if tmp == "" {
				w.t.Fatalf("layout.TempName(%q) is empty: no temporary file name to preset", p)
			}
			w.writeBytes(tmp, data, next.mode[role])
		}
	}
}

// inState checks what must hold while an install is stopped: the root
// answers when it is in place, and the root's help — the release's root
// reading this home's components directory — lists no broken manifest
// (the temporary manifest does not end in .json).
func (w *world) inState(st prefix, rootDir string, wantCommit string) {
	w.t.Helper()
	if exists(w.rootPath()) {
		if c := w.rootVersion(); c != wantCommit {
			w.t.Errorf("in this state mingos --version reports %q; want %q", c, wantCommit)
		}
	}
	r := w.run(filepath.Join(rootDir, relName(rootProg)), w.env(), "--help")
	if r.code != 0 {
		w.t.Fatalf("mingos --help in this state exited %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	if broken := field[[]json.RawMessage](w.t, r.one(w.t), "broken"); len(broken) != 0 {
		w.t.Errorf("in this state mingos --help lists broken manifests: %s", broken)
	}
}

// converged checks a rerun's result: it succeeded, every file is release
// rel's, no temporary file is left, another program's file under the
// installer's temporary name for it is untouched, and an uninstall then
// returns the home to s0 (so the directories it created were kept on the
// record through the interruption).
func (w *world) converged(r result, rel release, bystander string, s0 map[string]string) {
	w.t.Helper()
	if r.code != 0 {
		w.t.Fatalf("the rerun exited %d; want 0 — it must not take its own half install for a stranger's\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	if o := str(w.t, r.one(w.t), "outcome"); o != "installed" && o != "already_installed" {
		w.t.Errorf("the rerun's outcome %q; want installed", o)
	}
	w.hasVersion(rel)
	w.noTempFiles()
	if bystander != "" && !exists(bystander) {
		w.t.Errorf("%s, another program's file, was removed", bystander)
	}
	w.run(installerIn(rel.dir), w.env(), "uninstall").outcome(w.t, "uninstalled")
	w.sameAs(w.withoutLock(s0), w.withoutLock(w.snap()), "install interrupted, rerun, uninstalled: the home is not as it was")
}

func (w *world) bystander() string {
	if tmp := layout.TempName(filepath.Join(w.bin(), "agy")); tmp != "" {
		return tmp
	}
	return ""
}

// Intent 测什么「换到一半被打断……再跑一次就装成」:「预置每一种提交前缀状态——含首装被打断、根已放上而安装记
// 录只有在途那一份——每种下 `mingos` 都能用（放上了的话）、根的 `--help` 里没有坏清单、再跑一次收敛到这一版、
// 不把自己装了一半的当成外来的拒掉、那几个临时文件被清掉」; 怎么做「首装时先建出安装记录所在目录并落下只有在途
// 那一份的记录」「恢复路径也是它」.
// Oracle: each state is built from what a real install of B left in this
// very home (its bytes, its record turned back into an in-flight one),
// after undoing that install by hand back to the furnished home; the rerun
// is the first install command again. Preset states, not real kills.
//
//mingos:tier 2
func TestEveryPresetFirstInstallPrefixConvergesOnRerun(t *testing.T) {
	b := built(t, "B")
	for _, st := range prefixes {
		t.Run(st.name, func(t *testing.T) {
			w := newWorld(t)
			w.furnish()
			s0 := w.snap()
			src := copyRelease(t, b)
			w.firstInstall(src)
			got := w.capture()

			for _, p := range append(slices.Collect(mapValues(w.installed())), w.receiptPath()) {
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
			}
			dirs := slices.Clone(got.rc.Dirs)
			sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
			for _, d := range dirs {
				if d == w.home || isAncestor(d, w.lockPath()) {
					continue // the lock's directories stay: uninstall leaves the lock too
				}
				if err := os.Remove(d); err != nil {
					t.Fatalf("undoing the install: the directory %s it recorded as created: %v", d, err)
				}
			}
			w.sameAs(w.withoutLock(s0), w.withoutLock(w.snap()), "undoing the install by hand along its record")

			slices.Reverse(dirs)
			for _, d := range dirs {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			w.writeReceipt(receipt.Receipt{
				MinReaderVersion: receipt.FormatVersion, MinWriterVersion: receipt.FormatVersion, Source: src,
				Pending: &receipt.Pending{Commit: got.rc.Commit, Files: got.rc.Files, Dirs: got.rc.Dirs},
			})
			w.put(st, &got, nil)
			w.inState(st, src, b.commit)

			r := w.run(installerIn(src), w.env(), "install", "--from", src)
			w.converged(r, b, w.bystander(), s0)
		})
	}
}

// Intent 测什么「换到一半被打断……再跑一次就装成」: the same states for an upgrade from A
// to B — files not yet renamed still A's, the record saying A is installed
// and B in flight.
// Oracle: the states built from real installs of A and then B in this home;
// while stopped, the root answers with B's commit once it is in place and
// A's before; the rerun of B's installer converges to B.
//
//mingos:tier 2
func TestEveryPresetUpgradePrefixConvergesOnRerun(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	for _, st := range prefixes {
		t.Run(st.name, func(t *testing.T) {
			w := newWorld(t)
			w.furnish()
			s0 := w.snap()
			srcA, srcB := copyRelease(t, a), copyRelease(t, b)
			w.firstInstall(srcA)
			old := w.capture()
			w.run(installerIn(srcB), w.env(), "install", "--from", srcB).outcome(t, "installed")
			next := w.capture()

			rc := old.rc
			rc.Pending = &receipt.Pending{Commit: next.rc.Commit, Files: next.rc.Files}
			w.writeReceipt(rc)
			w.put(st, &next, &old)
			want := a.commit
			if st.committed == 3 {
				want = b.commit
			}
			w.inState(st, srcB, want)

			r := w.run(installerIn(srcB), w.env(), "install", "--from", srcB)
			w.converged(r, b, w.bystander(), s0)
		})
	}
}

// Intent 测什么「换到一半被打断……」:「读取卡住时杀掉安装程序，`mingos --version` 仍是旧的完整版」; 替身
// 「半路被杀用命名管道卡住读取再杀」.
// Oracle: release B's root replaced by a named pipe; once the installed
// installer has opened it and taken the first 4 KiB, it is killed. The old
// root still answers with A's commit, the root's help lists no broken
// manifest, and the same command with a whole release converges to B.
// This is a real kill, while reading; the states between commit points are
// the preset ones above.
//
//mingos:tier 2
func TestKilledWhileReadingTheReleaseTheOldRootStillWorksAndARerunConverges(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	w.furnish()
	s0 := w.snap()
	w.firstInstall(copyRelease(t, a))
	src := copyRelease(t, b)
	gate := newFifoGate(t, filepath.Join(src, relName(rootProg)))
	p := w.start(runOpts{}, w.installerPath(), w.env(), "install", "--from", src)
	gate.waitReader(t, p, time.Minute)
	gate.writePart(t, 4096)
	p.kill()

	w.inState(prefix{}, a.dir, a.commit)
	good := copyRelease(t, b)
	r := w.rootRun(w.env(), "install", "--from", good)
	w.converged(r, release{dir: good, commit: b.commit, files: b.files}, w.bystander(), s0)
}

// holdLock starts the installed installer on a copy of B whose SHA256SUMS
// is a named pipe and returns once it has opened it: it then holds the
// lock. That rests on the intent's order — 怎么做「安装：在锁里，先把要占的全部路径与目标指纹…
// 写进在途那一份」: the target fingerprints come from SHA256SUMS, read while the
// lock is held.
func (w *world) holdLock(t *testing.T, b release) (*proc, *fifoGate) {
	t.Helper()
	src := copyRelease(t, b)
	gate := newFifoGate(t, filepath.Join(src, sumsName))
	p := w.start(runOpts{}, w.installerPath(), w.env(), "install", "--from", src)
	gate.waitReader(t, p, time.Minute)
	return p, gate
}

// Intent 测什么「两个会话同时装，不会装成新旧混搭」:「两个同时跑，一个装成，另一个有界等待后报正忙；最终四样出自
// 同一版」; 怎么做「抢不到有界等待、到点报正忙」.
// Oracle: with A installed, the first install (of B) is held inside the
// lock by a named pipe — a controlled gate, not a race; a second install
// (of C) started then ends by itself — inside this test's four minutes —
// with busy and writes nothing; let through, the first ends installed and
// every file is B's. Tier 3: the second waits out its own clock.
//
//mingos:tier 3
func TestASecondInstallWaitsBoundedThenReportsBusyAndTheFirstFinishesAlone(t *testing.T) {
	a, b, c := built(t, "A"), built(t, "B"), built(t, "C")
	w := newWorld(t)
	w.firstInstall(copyRelease(t, a))
	first, gate := w.holdLock(t, b)

	before := w.snap()
	second := w.runWith(runOpts{timeout: 4 * time.Minute}, w.installerPath(), w.env(), "install", "--from", copyRelease(t, c))
	second.errorObject(t, "busy")
	w.sameAs(w.withoutLock(before), w.withoutLock(w.snap()), "the install that found the lock taken wrote")

	gate.release(t)
	first.wait(t, 2*time.Minute).outcome(t, "installed")
	w.hasVersion(b)
	w.noTempFiles()
}

// Intent 测什么「两个会话同时装…」:「持锁者被杀后下一个立即拿到锁」; 怎么做「锁…随持有者死亡由系统释放（开发标准
// 「4.2」）」.
// Oracle: the holder, inside the lock, killed; the next install (of C)
// succeeds — had the lock outlived its holder, it would have waited and
// reported busy, or outlasted this test's one-minute bound — and C is
// installed whole, the holder's leftovers gone.
//
//mingos:tier 2
func TestWhenTheLockHolderIsKilledTheNextInstallGetsTheLockAtOnce(t *testing.T) {
	a, b, c := built(t, "A"), built(t, "B"), built(t, "C")
	w := newWorld(t)
	w.firstInstall(copyRelease(t, a))
	holder, _ := w.holdLock(t, b)
	holder.kill()
	src := copyRelease(t, c)
	w.run(w.installerPath(), w.env(), "install", "--from", src).outcome(t, "installed")
	w.hasVersion(c)
	w.noTempFiles()
}

// isAncestor reports whether dir is a directory above p.
func isAncestor(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && !filepath.IsAbs(rel) && rel != ".." && !hasDotDot(rel)
}

func hasDotDot(rel string) bool {
	return rel == ".." || len(rel) > 2 && rel[:3] == ".."+string(filepath.Separator)
}
