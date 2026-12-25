//go:build unix

package main

// install.sh and uninstall.sh, run by README's lines, their two addresses
// alone replaced by the test's page (script_test.go).

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// README's lines for macOS and Linux (intent 2026-12-26 他要什么), written out.
const (
	installLine   = "curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/install.sh | sh"
	uninstallLine = "curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.sh | sh"
)

// shellEnv is what a person's shell gives the line: the system's own
// command directories, and no ~/.local/bin (a clean Mac has none on PATH).
// An address left as it is would leave this machine: https goes to a proxy
// that is not there.
func (w *world) shellEnv() []string {
	return w.withPath("/usr/bin:/bin:/usr/sbin:/sbin", "https_proxy=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1")
}

// line runs one of README's lines against the page.
func (w *world) line(p *page, line string) result {
	w.t.Helper()
	return w.run("/bin/sh", w.shellEnv(), "-c", p.local(line))
}

// lineWithoutTMPDIR is line where the shell has no TMPDIR, as on Linux.
func (w *world) lineWithoutTMPDIR(p *page, line string) result {
	w.t.Helper()
	env := slices.DeleteFunc(w.shellEnv(), func(kv string) bool { return strings.HasPrefix(kv, "TMPDIR=") })
	return w.run("/bin/sh", env, "-c", p.local(line))
}

// done runs a line that must succeed and leave its temporary directory
// removed and its working directory as it was.
func (w *world) done(p *page, line string) result {
	w.t.Helper()
	r := w.line(p, line)
	if r.code != 0 {
		w.t.Fatalf("%s exited %d; want 0\nstdout: %s\nstderr: %s", line, r.code, r.stdout, r.stderr)
	}
	w.nothingLeft()
	return r
}

// nothingLeft checks TMPDIR and the working directory are empty.
func (w *world) nothingLeft() {
	w.t.Helper()
	for _, dir := range []string{w.tmp, w.cwd} {
		for p := range without(snapshot(dir), dir) {
			w.t.Errorf("%s is left behind", p)
		}
	}
}

// recordedBy010 turns the install in w into one 0.1.0 made: its record as
// 0.1.0's own installer wrote it (testdata/receipt-0.1.0.json, taken from
// the public release installed into a throw-away home, its paths, commit
// and fingerprints replaced by names), filled in for the files here and
// naming source as the release directory. w's home held nothing before.
func (w *world) recordedBy010(source string) {
	w.t.Helper()
	sample, err := os.ReadFile(filepath.Join("testdata", "receipt-0.1.0.json"))
	if err != nil {
		w.t.Fatal(err)
	}
	w.writeFile(w.receiptPath(), strings.NewReplacer("@HOME@", w.home, "@SOURCE@", source, "@COMMIT@", w.rootVersion(),
		"@INSTALLER@", sha(w.read(w.installerPath())), "@MANIFEST@", sha(w.read(w.manifestPath())), "@ROOT@", sha(w.read(w.rootPath()))).Replace(string(sample)), 0o644)
}

// Intent 2026-12-26 测什么「空的临时家目录跑安装脚本 → 根答出版本与提交；没有 `mingos-download`，脚本的临时目录
// 已删」. Oracle: the release's bytes and commit; what is new in the home,
// against the installer's places written out in the harness; TMPDIR, which
// held something while the page served SHA256SUMS, empty afterwards.
//
//mingos:tier 2
func TestTheInstallLineInstallsIntoAnEmptyHomeAndLeavesNothingElse(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	w := newWorld(t)
	p := newPage(t, rel.files, nil)
	var during []os.DirEntry
	p.onSums = func() { during, _ = os.ReadDir(w.tmp) }
	w.done(p, installLine)
	w.hasVersion(rel)
	p.onlyOwn(t)
	if len(during) == 0 {
		t.Errorf("TMPDIR was empty while the release was downloaded: it went somewhere this test does not see")
	}
	own := append(slices.Collect(mapValues(w.installed())), w.receiptPath(), w.lockPath())
	for p := range w.snap() {
		if !slices.ContainsFunc(own, func(o string) bool { return o == p || isAncestor(p, o) }) {
			t.Errorf("the install line left %s in the home", p)
		}
	}
}

// Intent 2026-12-26 测什么「装着 0.1.0、带 0.1.0 写的真样子记录再跑 → 变新版」. Oracle: release
// B's bytes and commit over A's files under 0.1.0's record, which names
// ~/mingos-download as its source; the new record names none, and that
// directory is left as it was.
//
//mingos:tier 2
func TestTheInstallLineUpdatesAnInstallThat010Recorded(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	w.done(newPage(t, a.files, nil), installLine)
	source := filepath.Join(w.home, "mingos-download")
	w.writeFile(filepath.Join(source, "FORMAT"), "1\n", 0o644)
	w.recordedBy010(source)
	before := snapshot(source)
	w.done(newPage(t, b.files, nil), installLine)
	w.hasVersion(b)
	if rc := w.readReceipt(); rc.Source != "" {
		t.Errorf("install record source %q; want none", rc.Source)
	}
	w.sameAs(before, snapshot(source), "the install line touched the old download directory")
}

// Intent 2026-12-26 测什么「再跑 → 报已装，文件与记录都没重写」. Oracle: already_installed in
// the output; the whole home unchanged in identity, time and content,
// directory times included. The second run's shell has no TMPDIR, which
// Linux does not set.
//
//mingos:tier 2
func TestTheInstallLineRunAgainWritesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p := newPage(t, built(t, "A").files, nil)
	w.done(p, installLine)
	before := snapshotWith(true, w.home)
	r := w.lineWithoutTMPDIR(p, installLine)
	if r.code != 0 || !strings.Contains(string(r.stdout), `"already_installed"`) {
		t.Errorf("the second run exited %d; want 0 and already_installed\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	w.sameAs(before, snapshotWith(true, w.home), "the second run wrote")
}

// Intent 2026-12-26 测什么「卸载脚本（三系统）…→ 放过的文件含锁都不在，同目录里别人的文件还在；没装过时再卸一次，也
// 不留锁文件」. Oracle: the home before the install, entry for entry, other
// programs' files in the same directories with it; the control: the root
// was there in between. (`mingos uninstall` itself: uninstall_test.go.)
//
//mingos:tier 2
func TestTheUninstallLineTakesEverythingAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.furnish()
	p := newPage(t, built(t, "A").files, nil)
	before := w.snap()
	w.done(p, installLine)
	if !exists(w.rootPath()) {
		t.Errorf("control: the install line installed no root")
	}
	for _, when := range []string{"over an install", "with nothing installed"} {
		w.done(p, uninstallLine)
		if !slices.Contains(p.askedFor(), "uninstall.sh") || !slices.Contains(p.askedFor(), sumsName) {
			t.Errorf("control: uninstall.sh was not fetched, or no release: %q", p.askedFor())
		}
		w.sameAfterUninstall(before, w.snap(), "the uninstall line "+when+" left the home different")
	}
}

// Intent 2026-12-26 测什么「下到一半断开、取不到脚本或文件 → 退非 0，家目录不变，已装的照跑，临时目录已删」, 怎么做
// 「里层下载失败时管道退 0，会假装卸成」. Oracle: release A installed, then a line
// run against a page of release B that fails one file one way: exit not 0,
// the home unchanged to its directory times, A's root still answering. A
// line whose own script does not come ends as the shell's pipe ends, 0 or
// not (插件的 skill 那段「外层管道救不了」), so its exit code is not read.
//
//mingos:tier 2
func TestALineWhoseDownloadFailsChangesNothing(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	w.done(newPage(t, a.files, nil), installLine)
	before := snapshotWith(true, w.home)
	type row struct {
		line, file string
		fault      fault
	}
	rows := []row{
		{uninstallLine, "install.sh", missing}, {uninstallLine, "install.sh", cut}, {uninstallLine, "install.sh", empty},
		{uninstallLine, sumsName, missing}, {uninstallLine, relName(installerProg), cut},
		{installLine, "install.sh", missing}, {installLine, "install.sh", cut},
		{uninstallLine, "uninstall.sh", missing}, {uninstallLine, "uninstall.sh", cut},
	}
	for _, file := range []string{sumsName, fmFormatName, relName(rootProg), relName(installerProg)} {
		rows = append(rows, row{installLine, file, missing}, row{installLine, file, cut})
	}
	for _, r := range rows {
		own := strings.HasSuffix(r.line, "/"+r.file+" | sh")
		t.Run(r.line[strings.LastIndex(r.line, "/")+1:]+", "+r.file+" "+string(r.fault), func(t *testing.T) {
			w := w.with(t)
			p := newPage(t, b.files, map[string]fault{r.file: r.fault})
			res := w.line(p, r.line)
			if res.code == 0 && !own {
				t.Errorf("it exited 0\nstdout: %s\nstderr: %s", res.stdout, res.stderr)
			}
			if !slices.Contains(p.askedFor(), r.file) {
				t.Errorf("control: %s was never asked for (%q)", r.file, p.askedFor())
			}
			w.sameAs(before, snapshotWith(true, w.home), "a failed download changed the home")
			w.nothingLeft()
			if c := w.rootVersion(); c != a.commit {
				t.Errorf("the installed root reports commit %q; want %q", c, a.commit)
			}
		})
	}
}

// Intent 2026-12-26 测什么「没有记录、根还在 → 报失败」, 怎么做「不论成败删临时目录、带回退出码」.
// Oracle: an install whose record is gone; the uninstall line exits not 0,
// as the installer it started does, and the root is still there.
//
//mingos:tier 2
func TestTheUninstallLineFailsWhenTheInstallerDoes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p := newPage(t, built(t, "A").files, nil)
	w.done(p, installLine)
	if err := os.Remove(w.receiptPath()); err != nil {
		t.Fatal(err)
	}
	if r := w.line(p, uninstallLine); r.code == 0 {
		t.Errorf("it exited 0 with the root still there\nstdout: %s\nstderr: %s", r.stdout, r.stderr)
	}
	if !exists(w.rootPath()) {
		t.Errorf("the root is gone, though no record says it is the installer's")
	}
	w.nothingLeft()
}

// Intent 2026-12-26 测什么「任一程序换一个字节 → 拒装，除空锁文件外家目录不变」. Oracle: exit not 0;
// the empty home as before but the lock, which is empty.
//
//mingos:tier 2
func TestTheInstallLineRefusesAReleaseWithAChangedByte(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	for _, program := range []string{rootProg, installerProg} {
		t.Run(program, func(t *testing.T) {
			w := newWorld(t)
			before := snapshotWith(true, w.home)
			p := newPage(t, withFile(rel.files, relName(program), flipLast(rel.files[relName(program)])), nil)
			if r := w.line(p, installLine); r.code == 0 {
				t.Errorf("a changed %s went through\nstdout: %s", program, r.stdout)
			}
			if !slices.Contains(p.askedFor(), relName(program)) {
				t.Errorf("control: %s was never asked for (%q)", relName(program), p.askedFor())
			}
			w.sameButLock(before, snapshotWith(true, w.home), "a refused release changed the home")
			if data, err := os.ReadFile(w.lockPath()); err == nil && len(data) != 0 {
				t.Errorf("the lock file holds %q; want it empty", data)
			}
			w.nothingLeft()
		})
	}
}

// Intent 2026-12-26 怎么做「整段包在函数里、末行才调用，下到一半的脚本什么都不跑」. Oracle: each
// script cut after every line but its last: the page is asked for nothing,
// home and TMPDIR stay empty. The control: whole, it asks for the release.
//
//mingos:tier 2
func TestAScriptCutShortRunsNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p := newPage(t, built(t, "A").files, nil)
	for _, name := range []string{"install.sh", "uninstall.sh"} {
		data, err := os.ReadFile(filepath.Join(projectRoot(t), name))
		if err != nil {
			t.Errorf("the repository root holds no %s: %v", name, err)
			continue
		}
		lines := strings.SplitAfter(strings.TrimRight(p.local(string(data)), "\n"), "\n")
		sh := func(script string) {
			w.runWith(runOpts{stdin: strings.NewReader(script)}, "/bin/sh", w.shellEnv())
		}
		before := w.snapStrict()
		for n := 1; n < len(lines); n++ {
			sh(strings.Join(lines[:n], ""))
			if asked := p.askedFor(); len(asked) != 0 {
				t.Fatalf("%s cut after line %d of %d asked for %q", name, n, len(lines), asked)
			}
		}
		w.sameAs(before, w.snapStrict(), name+" cut short wrote")
		sh(strings.Join(lines, ""))
		if !slices.Contains(p.askedFor(), sumsName) {
			t.Errorf("control: %s whole asked for no release (%q)", name, p.askedFor())
		}
		p.mu.Lock()
		p.asked = nil
		p.mu.Unlock()
	}
}
