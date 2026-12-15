//go:build unix

package main

import (
	"bytes"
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
// temporary file (cut short or whole), and where the record stands.
type prefix struct {
	name       string
	recordTemp string // "", "pending" or "final": the record's temporary file holds that form
	noRecord   bool   // the record itself is not written yet (first install: absent; upgrade: still the old one)
	recordDirs bool   // first install: only the directories leading to the record exist yet
	committed  int    // how many of commitOrder are in place
	temps      bool   // the files not yet in place sit in their temporary files
	cutShort   bool   // the root's temporary file is cut short
	gap        bool   // [裁] 2026-12-16 ③: on a first install this window is a known gap —
	// the directories made before the record lands are not on it; only that a
	// rerun installs is asserted, not that an uninstall then gives the home back
}

// prefixes are the states the preset tests put a home in, one per stretch
// between two commit points in the order of 怎么做 (record directory → in-flight
// record → temporary files → installer → manifest → root → record). They are
// the test author's states, written by hand (intent 替身:「预置状态是写测试的人想出来
// 的，读数里写明它不冒充「真杀在提交点之间」」): they do not stand for a real kill
// between two commit points.
var prefixes = []prefix{
	{name: "the in-flight record still in its temporary file", recordTemp: "pending", noRecord: true, recordDirs: true, gap: true},
	{name: "in-flight record written, no temporary file yet", recordDirs: true},
	{name: "every temporary file written, the root's cut short", temps: true, cutShort: true},
	{name: "installer renamed into place", committed: 1, temps: true},
	{name: "installer and manifest renamed into place", committed: 2, temps: true},
	{name: "all three in place, the record still in flight", committed: 3},
	{name: "all three in place, the finished record in its temporary file", committed: 3, recordTemp: "final"},
}

// filled gives the record's lists a value: an empty list is written as [],
// as a writer would, not as null.
func filled(r receipt.Receipt) receipt.Receipt {
	if r.Files == nil {
		r.Files = []receipt.File{}
	}
	if r.Dirs == nil {
		r.Dirs = []string{}
	}
	if r.Pending != nil {
		p := *r.Pending
		if p.Files == nil {
			p.Files = []receipt.File{}
		}
		if p.Dirs == nil {
			p.Dirs = []string{}
		}
		r.Pending = &p
	}
	return r
}

func (w *world) writeRecordTemp(r receipt.Receipt) {
	w.t.Helper()
	tmp := layout.TempName(w.receiptPath())
	if tmp == "" {
		w.t.Fatalf("layout.TempName(%q) is empty: no temporary file name to preset", w.receiptPath())
	}
	data, err := json.Marshal(filled(r))
	if err != nil {
		w.t.Fatal(err)
	}
	w.writeBytes(tmp, data, 0o644)
}

// put writes the files of a prefix state: those committed from next, the
// rest from prev (nil: absent), the temporary files of the rest, and the
// record: inFlight in its place unless st.noRecord (then prevRecord, or
// nothing), and the form st.recordTemp names in its temporary file.
func (w *world) put(st prefix, next, prev *captured, inFlight receipt.Receipt) {
	w.t.Helper()
	switch {
	case !st.noRecord:
		w.writeReceipt(filled(inFlight))
	case prev != nil:
		w.writeReceipt(filled(prev.rc))
	}
	switch st.recordTemp {
	case "pending":
		w.writeRecordTemp(inFlight)
	case "final":
		w.writeRecordTemp(next.rc)
	}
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
func (w *world) inState(rootDir string, wantCommit string) {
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
// installer's temporary name for it is untouched, and — unless s0 is nil —
// an uninstall then returns the home to s0 (so the directories it created
// were kept on the record through the interruption).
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
	if s0 == nil {
		return
	}
	w.noStrayEntries(s0)
	w.run(installerIn(rel.dir), w.env(), "uninstall").outcome(w.t, "uninstalled")
	w.sameButLock(s0, w.snap(), "install interrupted, rerun, uninstalled: the home is not as it was")
}

// Intent 测什么「换到一半被打断……再跑一次就装成」:「预置每一种提交前缀状态——含首装被打断、根已放上而安装记
// 录只有在途那一份——每种下 `mingos` 都能用（放上了的话）、根的 `--help` 里没有坏清单、再跑一次收敛到这一版、
// 不把自己装了一半的当成外来的拒掉、那几个临时文件被清掉」; 怎么做「首装时先建出安装记录所在目录并落下只有在途
// 那一份的记录」「恢复路径也是它」; [裁] 2026-12-16 ③ (the first window is a known gap).
// Oracle: each state is built from what a real install of B left in this
// very home (its bytes, its record turned back into an in-flight one),
// after undoing that install by hand back to the furnished home; the rerun
// is the first install command again, and an uninstall after it gives the
// home back. Preset states, not real kills.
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
			w.sameButLock(s0, w.snap(), "undoing the install by hand along its record")

			slices.Reverse(dirs)
			for _, d := range dirs {
				if st.recordDirs && !isAncestor(d, w.receiptPath()) {
					continue // only the record's directory is made before the record
				}
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			inFlight := receipt.Receipt{
				MinReaderVersion: receipt.FormatVersion, MinWriterVersion: receipt.FormatVersion, Source: src,
				Pending: &receipt.Pending{Commit: got.rc.Commit, Files: got.rc.Files, Dirs: got.rc.Dirs},
			}
			w.put(st, &got, nil, inFlight)
			w.inState(src, b.commit)

			r := w.run(installerIn(src), w.env(), "install", "--from", src)
			if st.gap {
				w.converged(r, b, w.bystander(), nil)
				return
			}
			w.converged(r, b, w.bystander(), s0)
		})
	}
}

// Intent 测什么「换到一半被打断……再跑一次就装成」: the same states for an upgrade from A
// to B — files not yet renamed still A's, the record saying A is installed
// and B in flight (or, in the first state, still only A, the in-flight
// record in its temporary file).
// Oracle: the states built from real installs of A and then B in this home;
// while stopped, the root answers with B's commit once it is in place and
// A's before; the rerun of B's installer converges to B and an uninstall
// after it gives the home back.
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

			inFlight := old.rc
			inFlight.Pending = &receipt.Pending{Commit: next.rc.Commit, Files: next.rc.Files}
			w.put(st, &next, &old, inFlight)
			want := a.commit
			if st.committed == 3 {
				want = b.commit
			}
			w.inState(srcB, want)

			r := w.run(installerIn(srcB), w.env(), "install", "--from", srcB)
			w.converged(r, b, w.bystander(), s0)
		})
	}
}

// Intent 测什么「换到一半被打断……」:「读取卡住时杀掉安装程序，`mingos --version` 仍是旧的完整版」; 替身
// 「半路被杀用命名管道卡住读取再杀」; [裁] 2026-12-16 ② (the release is read inside
// the lock). Oracle: release B's SHA256SUMS replaced by a named pipe; once
// the installed installer has opened it — a part of it written into the
// pipe, read or not — the installer is killed. The old root still answers
// with A's commit, the root's help lists no broken manifest, and the same
// command with a whole release converges to B. A real kill, while reading;
// the kill between placing and renaming is in the lock tests below, the
// states between commit points are the preset ones above.
//
//mingos:tier 2
func TestKilledWhileReadingTheReleaseTheOldRootStillWorksAndARerunConverges(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	w.furnish()
	s0 := w.snap()
	w.firstInstall(copyRelease(t, a))
	src := copyRelease(t, b)
	gate := newFifoGate(t, filepath.Join(src, sumsName))
	p := w.start(runOpts{}, w.installerPath(), w.env(), "install", "--from", src)
	gate.waitReader(t, p, time.Minute)
	gate.writePart(t, len(gate.content)/2)
	p.kill(t)

	w.inState(a.dir, a.commit)
	good := copyRelease(t, b)
	r := w.rootRun(w.env(), "install", "--from", good)
	w.converged(r, release{dir: good, commit: b.commit, files: b.files}, w.bystander(), s0)
}

// pauseAtVersion starts the installer on a copy of the gate release and
// returns once it is running the new root's --version on its temporary
// file (怎么做「在临时文件上跑 `--version`」, in the lock, after the temporary
// files are placed and before any rename): the gate is held by the test.
func (w *world) pauseAtVersion(t *testing.T, installer string) (*proc, *fifoGate, release) {
	t.Helper()
	g := built(t, "root-gate")
	gate := newFifoAt(t, probeLog("root-gate"), []byte("go\n"))
	src := copyRelease(t, g)
	p := w.start(runOpts{}, installer, w.env(), "install", "--from", src)
	gate.waitReader(t, p, time.Minute)
	return p, gate, release{dir: src, commit: g.commit, files: g.files}
}

// Intent 他要什么「换文件时先写同目录的临时文件、确认完整、与预期一致…、起得来再一次换上去——换到一半被打断，手里的
// `mingos` 还是旧的那个好的」; 测什么「两个程序都换新、目标文件身份变了（改名替换、不是原地写）」.
// Oracle: held at the new root's --version, the root's temporary file is
// beside its target holding the new bytes, and the target is still the old
// root, answering with A's commit (upgrade) or not there yet (first
// install: nothing is written straight into the target); let through, the
// target is that very temporary file — the same identity — and the
// temporary file is gone. Removing and writing anew, or writing in place,
// gives the target another identity than the temporary file had.
//
//mingos:tier 2
func TestTheRootIsReplacedByRenamingTheTemporaryFileBesideIt(t *testing.T) {
	a := built(t, "A")
	for _, upgrade := range []bool{false, true} {
		name := "first install"
		if upgrade {
			name = "upgrade from A"
		}
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.furnish()
			installer := ""
			var oldID string
			if upgrade {
				w.firstInstall(copyRelease(t, a))
				installer, oldID = w.installerPath(), ident(t, w.rootPath())
			}
			var p *proc
			var gate *fifoGate
			var g release
			if upgrade {
				p, gate, g = w.pauseAtVersion(t, installer)
			} else {
				src := copyRelease(t, built(t, "root-gate"))
				gate = newFifoAt(t, probeLog("root-gate"), []byte("go\n"))
				p = w.start(runOpts{}, installerIn(src), w.env(), "install", "--from", src)
				gate.waitReader(t, p, time.Minute)
				g = built(t, "root-gate")
			}
			tmp := layout.TempName(w.rootPath())
			if tmp == "" || !exists(tmp) {
				t.Fatalf("held at the new root's --version, there is no temporary file %q beside %s", tmp, w.rootPath())
			}
			if !bytes.Equal(w.read(tmp), g.files[relName(rootProg)]) {
				t.Errorf("the temporary file %s does not hold the new root", tmp)
			}
			tmpID := ident(t, tmp)
			if upgrade {
				if id := ident(t, w.rootPath()); id != oldID {
					t.Errorf("before the rename the target is no longer the old root (%s => %s)", oldID, id)
				}
				if c := w.rootVersion(); c != a.commit {
					t.Errorf("before the rename mingos --version reports %q; want the old %q", c, a.commit)
				}
			} else if exists(w.rootPath()) {
				t.Errorf("before the rename %s is already there: the root was written straight into place", w.rootPath())
			}
			gate.release(t)
			p.wait(t, time.Minute).outcome(t, "installed")
			if id := ident(t, w.rootPath()); id != tmpID {
				t.Errorf("the installed root (%s) is not the temporary file renamed into place (%s)", id, tmpID)
			}
			if exists(tmp) {
				t.Errorf("the temporary file %s is still there", tmp)
			}
		})
	}
}

// Intent 测什么「两个会话同时装，不会装成新旧混搭」:「持锁者被杀后下一个立即拿到锁」; 怎么做「锁…随持有者死亡由系统
// 释放（开发标准「4.2」）」; 测什么「换到一半被打断…」(a real kill between placing and renaming).
// Oracle: the holder, held inside the lock at the new root's --version,
// killed; the old root still answers with A's commit; the next install (of
// C) succeeds — had the lock outlived its holder, it would have reported
// busy or outlasted this test's one-minute bound — and C is installed
// whole, the holder's temporary files and in-flight record gone. «At once»
// is not timed here beyond that bound.
//
//mingos:tier 2
func TestWhenTheLockHolderIsKilledTheNextInstallGetsTheLock(t *testing.T) {
	a, c := built(t, "A"), built(t, "C")
	w := newWorld(t)
	w.furnish()
	s0 := w.snap()
	w.firstInstall(copyRelease(t, a))
	holder, _, _ := w.pauseAtVersion(t, w.installerPath())
	holder.kill(t)
	if v := w.rootVersion(); v != a.commit {
		t.Errorf("after the holder was killed mingos --version reports %q; want the old %q", v, a.commit)
	}
	w.run(w.installerPath(), w.env(), "install", "--from", copyRelease(t, c)).outcome(t, "installed")
	w.hasVersion(c)
	w.noTempFiles()
	w.noStrayEntries(s0)
}

// Intent 测什么「两个会话同时装，不会装成新旧混搭」:「两个同时跑…最终四样出自同一版」; 怎么做「抢不到有界等待」;
// [裁] 2026-12-16 ② (the release is read inside the lock).
// Oracle: the first install (of B) held inside the lock by a named pipe in
// place of B's SHA256SUMS — no clock of the installer runs while it reads;
// a second install (of C) is seen waiting: holding the lock file open, or,
// failing that, still running five seconds on; only then is the first let
// through. Both end installed, the second after the first, so every file is
// C's. One that tries the lock once and gives up ends busy at once and is
// caught here. What the second needs: a lock wait longer than the time it
// is watched for (up to five seconds when its open lock file is not seen)
// plus the rest of the first install once that is let through.
//
//mingos:tier 2
func TestASecondInstallWaitsForTheLockAndThenInstallsAlone(t *testing.T) {
	a, b, c := built(t, "A"), built(t, "B"), built(t, "C")
	w := newWorld(t)
	w.firstInstall(copyRelease(t, a))
	src := copyRelease(t, b)
	gate := newFifoGate(t, filepath.Join(src, sumsName))
	first := w.start(runOpts{}, w.installerPath(), w.env(), "install", "--from", src)
	gate.waitReader(t, first, time.Minute)
	second := w.start(runOpts{}, w.installerPath(), w.env(), "install", "--from", copyRelease(t, c))
	started := time.Now()
	for !hasOpen(t, second.cmd.Process.Pid, w.lockPath()) && time.Since(started) < 5*time.Second {
		if second.exited() {
			r := second.wait(t, time.Second)
			t.Fatalf("the second install ended (exit %d) while the first held the lock, instead of waiting\n%s", r.code, r.stdout)
		}
		time.Sleep(20 * time.Millisecond) // polling for an event, bounded
	}
	if second.exited() {
		r := second.wait(t, time.Second)
		t.Fatalf("the second install ended (exit %d) while the first held the lock, instead of waiting\n%s", r.code, r.stdout)
	}
	gate.release(t)
	first.wait(t, time.Minute).outcome(t, "installed")
	second.wait(t, time.Minute).outcome(t, "installed")
	w.hasVersion(c)
	w.noTempFiles()
}

// Intent 测什么「两个会话同时装…」:「另一个有界等待后报正忙」; [裁] 2026-12-16 ② (the release
// is read inside the lock, so a holder stuck reading it holds the lock with
// no clock running).
// Oracle: with A installed, the first install (of B) is held inside the
// lock by a named pipe in place of B's SHA256SUMS; a second install (of C)
// ends by itself — inside this test's four minutes — with busy and writes
// nothing; let through, the first ends installed and every file is B's.
// Tier 3: the second waits out its own clock.
//
//mingos:tier 3
func TestASecondInstallReportsBusyPastItsBoundAndTheFirstFinishesAlone(t *testing.T) {
	a, b, c := built(t, "A"), built(t, "B"), built(t, "C")
	w := newWorld(t)
	w.firstInstall(copyRelease(t, a))
	src := copyRelease(t, b)
	gate := newFifoGate(t, filepath.Join(src, sumsName))
	first := w.start(runOpts{}, w.installerPath(), w.env(), "install", "--from", src)
	gate.waitReader(t, first, time.Minute)

	srcC := copyRelease(t, c)
	before := w.snapStrict()
	second := w.runWith(runOpts{timeout: 4 * time.Minute}, w.installerPath(), w.env(), "install", "--from", srcC)
	second.errorObject(t, "busy")
	w.sameButLock(before, w.snapStrict(), "the install that found the lock taken wrote")

	gate.release(t)
	first.wait(t, 2*time.Minute).outcome(t, "installed")
	w.hasVersion(release{dir: src, commit: b.commit, files: b.files})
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
