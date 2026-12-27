//go:build unix

package main

// install.sh and uninstall.sh, run by README's lines, their two addresses
// alone replaced by the test's page (script_test.go).

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The lines for macOS and Linux, written out: the release's own scripts
// (intent 2026-12-27 贴一行就真装上 怎么做「那一行指发布附件」), and the ones people have from an older
// README or skill, which still work.
const (
	installLine      = "curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/install.sh | sh"
	uninstallLine    = "curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/uninstall.sh | sh"
	oldInstallLine   = "curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/install.sh | sh"
	oldUninstallLine = "curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.sh | sh"
)

// shellEnv is what a person's shell gives the line: the system's own
// command directories, and no ~/.local/bin (a clean Mac has none on PATH).
// An address left as it is would leave this machine: https goes to a proxy
// that is not there. Its zsh reads its files elsewhere, so that no line is
// added in the home.
func (w *world) shellEnv() []string {
	return w.withPath("/usr/bin:/bin:/usr/sbin:/sbin", "SHELL=/bin/zsh", "ZDOTDIR="+filepath.Join(w.aux, "zsh"), "https_proxy=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1")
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
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			w.t.Errorf("%s holds %v (%v); want nothing left behind", dir, entries, err)
		}
	}
}

// Intent 2026-12-26 测什么「空的临时家目录跑安装脚本 → 根答出版本与提交；没有 `mingos-download`，脚本的临时目录
// 已删」. Oracle: the release's bytes and commit; what is new in the home,
// against the installer's places written out in the harness; TMPDIR, which
// held something while the page served SHA256SUMS, empty afterwards.
func TestTheInstallLineInstallsIntoAnEmptyHomeAndLeavesNothingElse(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	w := newWorld(t)
	p := newPage(t, rel.files, nil)
	var during []os.DirEntry
	p.onSums = func() { during, _ = os.ReadDir(w.tmp) }
	r := w.done(p, installLine)
	w.hasVersion(rel)
	p.onlyOwn(t)
	// Intent 2026-12-27 贴一行就真装上 怎么做「下载前说在下载、约多大」, 测什么「标准输出仍只有 JSON」.
	if said := string(r.stderr); !strings.Contains(strings.ToLower(said), "download") || !strings.Contains(said, "MB") || !json.Valid(r.stdout) {
		t.Errorf("stderr %q, stdout %q; want what is downloaded and how many MB, and JSON alone", said, r.stdout)
	}
	if len(during) == 0 {
		t.Errorf("TMPDIR was empty while the release was downloaded: it went somewhere this test does not see")
	}
	own := []string{w.rootPath(), w.installerPath(), w.manifestPath(), w.lockPath()}
	for p := range snapshot(w.home) {
		if !slices.ContainsFunc(own, func(o string) bool { return o == p || strings.HasPrefix(o, p+"/") }) {
			t.Errorf("the install line left %s in the home", p)
		}
	}
}

// Intent 2026-12-26 干净的开局 怎么做「装甲、贴乙、变乙」. Oracle: release B's bytes and
// commit over A's files.
func TestTheInstallLineUpdatesWhatIsInstalled(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.done(newPage(t, built(t, "A").files, nil), installLine)
	b := built(t, "B")
	w.done(newPage(t, b.files, nil), installLine)
	w.hasVersion(b)
}

// Intent 2026-12-27 搬进一个文件夹 测什么「已是最新的再贴一次」:「一个字节不写」. Oracle: already_installed in
// the output; the whole home unchanged in identity, time and content,
// directory times included. The second run's shell has no TMPDIR, which
// Linux does not set.
func TestTheInstallLineRunAgainWritesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p := newPage(t, built(t, "A").files, nil)
	w.done(p, installLine)
	before := snapshot(w.home)
	r := w.lineWithoutTMPDIR(p, installLine)
	if r.code != 0 || !strings.Contains(string(r.stdout), `"already_installed"`) {
		t.Errorf("the second run exited %d; want 0 and already_installed\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	w.same(before, snapshot(w.home), "the second run wrote")
}

// Intent 2026-12-26 测什么「卸载脚本（三系统）…→ 放过的文件含锁都不在，同目录里别人的文件还在；没装过时再卸一次，也
// 不留锁文件」. Oracle: the home before the install, entry for entry, other
// programs' files in the same directories with it; the control: the root
// was there in between. (`mingos uninstall` itself: install_test.go.) The
// release's uninstall script fetches no second one (intent 2026-12-27 贴一行就真装上 测什么
// 「派生出的卸载附件真的卸掉、不取原来那处」); then both once by the old lines.
func TestTheUninstallLineTakesEverythingAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.furnish()
	p := newPage(t, built(t, "A").files, nil)
	before := snapshot(w.home)
	w.done(p, installLine)
	if !exists(w.rootPath()) {
		t.Errorf("control: the install line installed no root")
	}
	for range 2 { // over an install, and with nothing installed
		p := newPage(t, built(t, "A").files, nil)
		w.done(p, uninstallLine)
		if asked := p.askedFor(); !slices.Contains(asked, "uninstall.sh") || !slices.Contains(asked, sumsName) || slices.Contains(asked, "install.sh") {
			t.Errorf("asked for %q; want uninstall.sh and a release, and no other script", asked)
		}
		w.asBefore(before)
	}
	w.done(p, oldInstallLine)
	w.hasVersion(built(t, "A"))
	w.done(p, oldUninstallLine)
	w.asBefore(before)
}

// Intent 2026-12-26 测什么「下到一半断开、取不到脚本或文件 → 退非 0，家目录不变，已装的照跑，临时目录已删」, 怎么做
// 「里层下载失败时管道退 0，会假装卸成」. Oracle: release A installed, then a line
// run against a page of release B that fails one file one way: exit not 0,
// the home unchanged to its directory times, A's root still answering. A
// line whose own script does not come ends as the shell's pipe ends, 0 or
// not (插件的 skill 那段「外层管道救不了」), so its exit code is not read.
func TestALineWhoseDownloadFailsChangesNothing(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	w.done(newPage(t, a.files, nil), installLine)
	before := snapshot(w.home)
	type row struct {
		line, file string
		fault      fault
	}
	rows := []row{
		{oldUninstallLine, "install.sh", missing}, {oldUninstallLine, "install.sh", cut}, {oldUninstallLine, "install.sh", empty},
		{uninstallLine, sumsName, missing}, {uninstallLine, relName(installerProg), cut},
		{installLine, relName(installerProg), noexec},
		{installLine, "install.sh", missing}, {installLine, "install.sh", cut},
	}
	for _, file := range []string{sumsName, formatName, relName(rootProg), relName(installerProg)} {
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
			// Intent 2026-12-27 贴一行就真装上 怎么做「下载断了说再贴一次刚才那行（卸载附件里也是这一句，不写死「装」）」「退
			// 126）时说换个 `TMPDIR` 再贴」.
			said := string(res.stderr)
			if !own && r.line != oldUninstallLine && (!strings.Contains(said, "again") || regexp.MustCompile(`\binstall\b`).MatchString(said)) {
				t.Errorf("stderr %q; want it to say to paste the same line again, whichever it was", said)
			}
			if r.fault == noexec && (!strings.Contains(said, "TMPDIR") || len(res.stdout) > 0) {
				t.Errorf("stdout %q, stderr %q; want TMPDIR named on stderr", res.stdout, said)
			}
			if !slices.Contains(p.askedFor(), r.file) {
				t.Errorf("control: %s was never asked for (%q)", r.file, p.askedFor())
			}
			w.same(before, snapshot(w.home), "a failed download changed the home")
			w.nothingLeft()
			if c := w.commit(); c != a.commit {
				t.Errorf("the installed root reports commit %q; want %q", c, a.commit)
			}
		})
	}
}

// Intent 2026-12-27 搬进一个文件夹 测什么「命令的位置上别人的文件」:「卸把自己的卸净、报错、不退 0」; intent 2026-12-26 怎么做
// 「不论成败删临时目录、带回退出码」. Oracle: an install whose root was replaced by a
// script; the uninstall line exits not 0, as the installer it started does,
// the script is still there and the installer is not.
func TestTheUninstallLineFailsWhenTheInstallerDoes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p := newPage(t, built(t, "A").files, nil)
	w.done(p, installLine)
	script := []byte("#!/bin/sh\n")
	w.writeFile(w.rootPath(), script, 0o755)
	if r := w.line(p, uninstallLine); r.code == 0 || strings.Contains(string(r.stderr), "again") { // no download broke: the same line would fail the same way
		t.Errorf("it exited %d with another program in the root's place, or says to paste the line again\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	if got, err := os.ReadFile(w.rootPath()); err != nil || !bytes.Equal(got, script) {
		t.Errorf("the script in the root's place holds %q (%v); want it untouched", got, err)
	}
	if exists(w.installerPath()) {
		t.Errorf("%s is left, though it is the installer's", w.installerPath())
	}
	w.nothingLeft()
}

// Intent 2026-12-26 干净的开局 测什么「新版先全部查完」:「换一个字节 → 拒绝，家目录一个字节不变，连锁文件都没有」.
// Oracle: exit not 0; the empty home as before.
func TestTheInstallLineRefusesAReleaseWithAChangedByte(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	for _, program := range []string{rootProg, installerProg} {
		t.Run(program, func(t *testing.T) {
			w := newWorld(t)
			before := snapshot(w.home)
			p := newPage(t, withFile(rel.files, relName(program), flipLast(rel.files[relName(program)])), nil)
			if r := w.line(p, installLine); r.code == 0 {
				t.Errorf("a changed %s went through\nstdout: %s", program, r.stdout)
			}
			if !slices.Contains(p.askedFor(), relName(program)) {
				t.Errorf("control: %s was never asked for (%q)", relName(program), p.askedFor())
			}
			w.same(before, snapshot(w.home), "a refused release changed the home")
			w.nothingLeft()
		})
	}
}

// Intent 2026-12-27 贴一行就真装上 测什么「没换成就停」: 「安装脚本那一行变了样 → 编发布当场红」. An uninstall
// script that is the install script unchanged would install. Oracle: the
// checkout's scripts pass; with every line that has a part in handing the
// installer its word gone from either install script, build.sh fails.
func TestNoReleaseIsBuiltWhenTheUninstallScriptCannotBeMade(t *testing.T) {
	for _, changed := range []string{"", "install.sh", "install.ps1"} {
		from := t.TempDir()
		for _, name := range []string{"install.sh", "install.ps1", "uninstall.sh", "uninstall.ps1"} {
			data, err := os.ReadFile(filepath.Join("../../..", name))
			if name == changed {
				data = regexp.MustCompile(`(?m)^.*(--from|main "\$@"|MingosWord).*\n`).ReplaceAll(data, nil)
			}
			if err := errors.Join(err, os.WriteFile(filepath.Join(from, name), data, 0o644)); err != nil {
				t.Fatal(err)
			}
		}
		if err := makeScripts(from, filepath.Join(from, "made")); (err == nil) != (changed == "") {
			t.Errorf("with %q changed: %v", changed, err)
		}
	}
}

// Intent 2026-12-26 怎么做「整段包在函数里、末行才调用，下到一半的脚本什么都不跑」. Oracle: each
// script cut after every line but its last: the page is asked for nothing,
// home and TMPDIR stay empty. The control: whole, it asks for the release.
func TestAScriptCutShortRunsNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p := newPage(t, built(t, "A").files, nil)
	made := scripts(t)
	for _, name := range []string{filepath.Join(made, "install.sh"), filepath.Join(made, "uninstall.sh"), "../../../uninstall.sh"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Error(err)
			continue
		}
		lines := strings.SplitAfter(strings.TrimRight(p.local(string(data)), "\n"), "\n")
		sh := func(script string) {
			w.feed(strings.NewReader(script), "/bin/sh", w.shellEnv())
		}
		before := w.strict()
		for n := 1; n < len(lines); n++ {
			sh(strings.Join(lines[:n], ""))
			if asked := p.askedFor(); len(asked) != 0 {
				t.Fatalf("%s cut after line %d of %d asked for %q", name, n, len(lines), asked)
			}
		}
		w.same(before, w.strict(), name+" cut short wrote")
		sh(strings.Join(lines, ""))
		if !slices.Contains(p.askedFor(), sumsName) {
			t.Errorf("control: %s whole asked for no release (%q)", name, p.askedFor())
		}
		p.mu.Lock()
		p.asked = nil
		p.mu.Unlock()
	}
}
