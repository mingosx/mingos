//go:build windows

package main

// install.ps1 and uninstall.ps1, run by README's lines in Windows
// PowerShell 5.1 (powershell.exe, what every Windows has), their two
// addresses alone replaced by the test's page (script_test.go); and the
// installed installer asked to remove itself. Only the hosted Windows
// machine runs these, so what is wrong has to be read off its log: a test
// goes by steps — one start of a script and the checks on what it did.
// What is wrong is said in short lines (bad), and the test ends with that
// step (end); later ones build on it. Wherever it ends, it says last which
// row and which script it was and what that script printed, the end of it
// (tellIfFailed).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/install/internal/lock"
)

// The lines for Windows, written out, and the old ones (script_unix_test.go).
const (
	installLine      = "irm https://github.com/mingosx/mingos/releases/latest/download/install.ps1 | iex"
	uninstallLine    = "irm https://github.com/mingosx/mingos/releases/latest/download/uninstall.ps1 | iex"
	oldInstallLine   = "irm https://raw.githubusercontent.com/mingosx/mingos/main/install.ps1 | iex"
	oldUninstallLine = "irm https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.ps1 | iex"
)

// winWorld is one test's own user: %USERPROFILE%, %LOCALAPPDATA% and
// %TEMP% below the test's temporary directory.
type winWorld struct {
	t                *testing.T
	home, local, tmp string
	cwd              string
	script, out      string // the script started last, and what it printed
	stdout           string // its standard output alone
	said             int    // how much is wrong
	told             bool   // a subtest failed and has said so
}

// with is w for a subtest.
func (w *winWorld) with(t *testing.T) *winWorld {
	sub := &winWorld{t: t, home: w.home, local: w.local, tmp: w.tmp, cwd: w.cwd}
	sub.tellIfFailed(func() { w.told = true })
	return sub
}

// tellIfFailed has a failed test say, however it ended, its name, the last
// script it started and what that printed.
func (w *winWorld) tellIfFailed(then func()) {
	w.t.Cleanup(func() {
		if w.t.Failed() && !w.told {
			w.t.Logf("%s, %d wrong; last started: %s; it printed:\n%s", w.t.Name(), w.said, w.script, tail(w.out))
			then()
		}
	})
}

// bad says one thing wrong, in one line of at most 200 bytes, eight lines
// at most.
func (w *winWorld) bad(format string, args ...any) {
	w.t.Helper()
	if w.said++; w.said > 8 {
		w.t.Fail()
		return
	}
	line := strings.Join(strings.Fields(fmt.Sprintf(format, args...)), " ")
	w.t.Errorf("%s", line[:min(len(line), 200)])
}

// end ends a step: with anything wrong in it, the test.
func (w *winWorld) end() {
	if w.t.Failed() {
		w.t.FailNow()
	}
}

// tail is the end of what a program printed, at most 1700 bytes once t.Log
// has put its indent, nine bytes with the newline, before every line.
func tail(out string) string {
	at, room := len(out), 1700
	for at > 0 && room > 0 {
		at--
		if room--; out[at] == '\n' {
			room -= 8
		}
	}
	return out[at:]
}

func newWinWorld(t *testing.T) *winWorld {
	t.Helper()
	base := t.TempDir()
	w := &winWorld{t: t, home: filepath.Join(base, "home"), local: filepath.Join(base, "local"), tmp: filepath.Join(base, "tmp"), cwd: filepath.Join(base, "cwd")}
	// Programs is every program's: an uninstall leaves it, empty too.
	for _, d := range []string{w.home, filepath.Join(w.local, "Programs"), w.tmp, w.cwd} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w.tellIfFailed(func() {})
	return w
}

// scriptOf is the script one of README's lines runs.
func scriptOf(line string) string {
	return strings.TrimSuffix(line[strings.LastIndex(line, "/")+1:], " | iex")
}

// The installer's places, written out.
func (w *winWorld) root() string { return filepath.Join(w.local, "Programs", "mingos", "mingos.exe") }
func (w *winWorld) installer() string {
	return filepath.Join(w.own(), "bin", "mingos-install.exe")
}
func (w *winWorld) manifest() string { return filepath.Join(w.own(), "bin", "install.json") }
func (w *winWorld) lock() string     { return filepath.Join(w.own(), "bin", "install.lock") }
func (w *winWorld) own() string      { return filepath.Join(w.home, ".mingos") }

// elsewhere is where HOME points, which Git Bash sets and nothing of mingos
// may follow.
func (w *winWorld) elsewhere() string { return filepath.Join(filepath.Dir(w.home), "elsewhere") }

// env is the environment Windows gives a new process of this user — asked
// of Windows, not of this process, which the sealing module strips — with
// the user's own directories replaced by this world's.
func (w *winWorld) env() []string {
	w.t.Helper()
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		w.t.Fatal(err)
	}
	var token syscall.Token
	if err := syscall.OpenProcessToken(self, syscall.TOKEN_QUERY|syscall.TOKEN_DUPLICATE, &token); err != nil {
		w.t.Fatalf("opening this process's token: %v", err)
	}
	defer token.Close()
	// A command with a token and no Env of its own starts with that user's
	// default environment (CreateEnvironmentBlock); Environ says which. When
	// that fails it says this process's instead, silently: the variable
	// looked for below is only in the default one.
	all := (&exec.Cmd{SysProcAttr: &syscall.SysProcAttr{Token: token}}).Environ()
	drive := filepath.VolumeName(w.home)
	own := []string{"USERPROFILE=" + w.home, "HOME=" + w.elsewhere(), "HOMEDRIVE=" + drive, "HOMEPATH=" + strings.TrimPrefix(w.home, drive), // PowerShell 5.1's $HOME is the last two
		"LOCALAPPDATA=" + w.local, "APPDATA=" + filepath.Join(w.home, "roaming"), "TEMP=" + w.tmp, "TMP=" + w.tmp}
	named := func(env []string, name string) bool {
		return slices.ContainsFunc(env, func(kv string) bool {
			k, _, _ := strings.Cut(kv, "=")
			return strings.EqualFold(k, name)
		})
	}
	if !named(all, "PROCESSOR_ARCHITECTURE") || !named(all, "SystemDrive") || strings.Contains(strings.ToLower(strings.Join(all, "\n")), "%systemdrive%") {
		w.t.Fatalf("Windows did not give this user's default environment (no PROCESSOR_ARCHITECTURE, no SystemDrive, or %%SystemDrive%% left unexpanded); got\n%s", tail(strings.Join(all, "\n")))
	}
	return append(slices.DeleteFunc(all, func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return named(own, k)
	}), own...)
}

// run starts a program and waits for it; whatever way that ends, what it
// printed is in out.
func (w *winWorld) run(out *string, bin string, args ...string) (code int) {
	w.t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Env = w.cwd, w.env()
	var o, e bytes.Buffer
	defer func() { w.stdout, *out = o.String(), o.String()+e.String() }()
	cmd.Stdout, cmd.Stderr = &o, &e
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		w.t.Fatalf("start %s: %v", filepath.Base(bin), err)
	}
	late := time.AfterFunc(2*time.Minute, func() { _ = cmd.Process.Kill() })
	err := cmd.Wait()
	if !late.Stop() {
		w.t.Fatalf("%s did not end within two minutes", filepath.Base(bin))
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		w.t.Fatalf("%s: %v", filepath.Base(bin), err)
	}
	return cmd.ProcessState.ExitCode()
}

// powershell runs command, script by name, in Windows PowerShell 5.1,
// under the execution policy a desktop has by default, which runs no script
// file.
func (w *winWorld) powershell(script, command string) (code int) {
	w.t.Helper()
	w.script, w.out = script, ""
	return w.run(&w.out, filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Restricted", "-Command", command)
}

// done runs one of README's lines, which must succeed, leave the window
// open and leave nothing in the profile, the working directory and the
// temporary directory, which held something while SHA256SUMS was served.
func (w *winWorld) done(p *page, line, when string) {
	w.t.Helper()
	var during []os.DirEntry
	p.onSums = func() { during, _ = os.ReadDir(w.tmp) }
	code := w.powershell(scriptOf(line)+", "+when, p.local(line)+"; 'WINDOW STILL OPEN'")
	if code != 0 || !strings.Contains(w.out, "WINDOW STILL OPEN") {
		w.bad("it exited %d; want 0 and the window still open", code)
	}
	if strings.Contains(strings.ToLower(w.stdout), "download") || !strings.Contains(strings.ToLower(w.out), "download") {
		w.bad("it does not say on stderr alone that it downloads")
	}
	if len(during) == 0 {
		w.bad("%%TEMP%% was empty while the release was downloaded: it went somewhere this test does not see")
	}
	w.nothingLeft()
}

// nothingLeft checks the temporary and the working directory and the
// profile hold nothing but what Windows itself puts there and mingos's own
// directory, which tree looks into; and that nothing is where HOME points.
func (w *winWorld) nothingLeft() {
	w.t.Helper()
	known := []string{"roaming", "AppData", "half.txt", ".mingos"} // half.txt: this file's own
	for _, dir := range []string{w.tmp, w.cwd, w.home} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !slices.Contains(known, e.Name()) && !strings.HasPrefix(e.Name(), "__PSScriptPolicyTest_") {
				w.bad("%s is left in the test's %s", e.Name(), filepath.Base(dir))
			}
		}
	}
	if _, err := os.Lstat(w.elsewhere()); err == nil {
		w.bad("%s was made: HOME was followed", w.elsewhere())
	}
}

// tree is mingos's directory, if it is there, and every entry below it and
// below %LOCALAPPDATA% but Windows' and PowerShell's own (Microsoft, Temp): a
// file with its time and fingerprint.
func (w *winWorld) tree() map[string]string {
	s := map[string]string{}
	w.look(s, w.local)
	if _, err := os.Lstat(w.own()); err == nil {
		w.look(s, w.own())
	}
	return s
}

func (w *winWorld) look(s map[string]string, dir string) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(filepath.Dir(w.home), p)
		switch {
		case err != nil:
			s[rel] = err.Error()
		case p == filepath.Join(w.local, "Microsoft") || p == filepath.Join(w.local, "Temp"):
			return fs.SkipDir
		case d.IsDir():
			s[rel] = "directory"
		default:
			info, _ := d.Info()
			data, err := os.ReadFile(p)
			s[rel] = fmt.Sprint(info.ModTime().Format("15:04:05.000000"), " ", len(data), " ", sha(data)[:12], " ", err)
		}
		return nil
	})
}

func (w *winWorld) same(before map[string]string) {
	w.t.Helper()
	after := w.tree()
	for k, v := range before {
		if after[k] != v {
			w.bad("%s was %q, is %q", k, v, after[k])
		}
	}
	for k, v := range after {
		if _, was := before[k]; !was {
			w.bad("%s appeared (%s)", k, v)
		}
	}
}

// answers checks the installed root's --version names rel's commit.
func (w *winWorld) answers(rel release) {
	w.t.Helper()
	if _, err := os.Stat(w.root()); err != nil {
		w.bad("no root is installed")
		return
	}
	var out string
	code := w.run(&out, w.root(), "--version")
	var id struct{ Version, Commit string }
	if err := json.Unmarshal([]byte(out), &id); err != nil || code != 0 || id.Version == "" || id.Commit != rel.commit {
		w.bad("mingos --version exited %d; want a version and commit %s; it printed %s", code, rel.commit, out)
	}
}

// others puts other programs' files beside where mingos goes, one of them
// in its own directory and one in the command's.
func (w *winWorld) others() {
	w.t.Helper()
	for _, p := range []string{filepath.Join(w.local, "Programs", "agy", "agy.exe"), filepath.Join(w.local, "otherapp", "data.txt"), filepath.Join(w.own(), "settings.json"), filepath.Join(filepath.Dir(w.root()), "notes.txt")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			w.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("another program's\n"), 0o644); err != nil {
			w.t.Fatal(err)
		}
	}
}

// Intent 2026-12-26「每一行在 macOS、Linux、Windows 上照着跑都成；装完、卸完，家目录里没有
// `mingos-download` 这类残留，mingos 放过的东西卸完一样不剩（含锁文件），别人的文件不碰；同一版再跑一次，一个字节不动」,
// 测什么 the first four rows. One test, in the order a person meets them,
// since each start of PowerShell costs seconds there. Oracle: by hand —
// the root's --version, already_installed with the tree unchanged, release
// B's commit, and at the end the tree as before the first line, twice.
func TestTheWindowsLinesInstallUpdateAndTakeEverythingAway(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWinWorld(t)
	w.others()
	empty := w.tree()
	pa, pb := newPage(t, a.files, nil), newPage(t, b.files, nil)

	w.done(pa, installLine, "on an empty home")
	w.answers(a)
	pa.onlyOwn(t)
	w.end()
	before := w.tree()
	w.done(pa, installLine, "again")
	if !strings.Contains(w.out, `"already_installed"`) {
		w.bad("the second run does not say already_installed")
	}
	w.same(before)
	w.end()
	// Intent 2026-12-27 搬进一个文件夹 [补]「不给 `--from` 是用法错，退 2」, through the root.
	w.script = "mingos.exe install"
	if code := w.run(&w.out, w.root(), "install"); code != 2 || !strings.Contains(w.out, `"usage"`) {
		w.bad("exited %d; want 2 and usage", code)
	}
	w.end()
	w.done(pb, installLine, "over an older release")
	w.answers(b)
	w.end()
	for _, when := range []string{"over an install, others' files beside it", "over an install", "with nothing installed"} {
		uninstall := uninstallLine
		if when == "over an install" { // nobody else's file in the two directories: they go too
			if err := errors.Join(os.RemoveAll(w.own()), os.RemoveAll(filepath.Dir(w.root()))); err != nil {
				t.Fatal(err)
			}
			empty = w.tree()
			uninstall = oldUninstallLine
			w.done(pb, oldInstallLine, "on an empty home, the old line")
			w.answers(b)
			w.end()
		}
		pu := newPage(t, b.files, nil)
		w.done(pu, uninstall, when)
		if asked := pu.askedFor(); !slices.Contains(asked, "uninstall.ps1") || slices.Contains(asked, "install.ps1") != (uninstall == oldUninstallLine) {
			w.bad("asked for %q; want uninstall.ps1, and no other script unless by the old line", asked)
		}
		w.same(empty)
		w.end()
	}
}

// Intent 2026-12-27 贴一行就真装上 他要什么「装完新开窗口就能敲」; 测什么「Windows 用注册表里的 Path 起新进程」. The one test
// that looks at the real Path of the user, and so the one that is not
// parallel: the others add to it and take away from it as well, each its own
// directory. Oracle: a process started with the environment Windows gives a
// new one, which it makes of the registry (env), finds mingos by name, by its
// commit; after the uninstall it does not.
func TestANewWindowFindsTheInstalledCommandOnWindows(t *testing.T) {
	a := built(t, "A")
	w := newWinWorld(t)
	for _, step := range []struct {
		args []string
		runs bool
	}{{[]string{"install", "--from", a.dir}, true}, {[]string{"uninstall"}, false}} {
		if code := w.run(&w.out, filepath.Join(a.dir, relName(installerProg)), step.args...); code != 0 {
			w.bad("%s exited %d; want 0", step.args[0], code)
		}
		if code := w.run(&w.out, filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/c", "mingos", "--version"); (code == 0 && strings.Contains(w.out, a.commit)) != step.runs {
			w.bad("after the %s, mingos in a new window exited %d; want it found: %v", step.args[0], code, step.runs)
		}
	}
}

// Intent 2026-12-26 测什么「下到一半断开、取不到脚本或文件 → 退非 0，家目录不变，已装的照跑，临时目录已删」「任一程序换一
// 个字节 → 拒装，除空锁文件外家目录不变」; 怎么做「不改调用方窗口的设置，失败用 `throw` 不用 `exit`（会关掉人家的
// 窗口）」. Oracle: release A installed, then a line against a page of B
// that fails: the line, wrapped in try as its caller, throws; the window
// goes on, its settings as they were; the tree and A's root as before.
// Last, the uninstall line where the installer itself fails (another
// program in the root's place, intent 2026-12-27 搬进一个文件夹 测什么「命令的位置上别人的文件」:
// 「卸把自己的卸净、报错、不退 0」) throws too: that program stays, the
// installer does not.
// Whether 5.1 notices a file cut short is not known here: if it does not,
// the installer refuses it. The lock is there from A's install.
func TestAWindowsLineThatFailsThrowsAndChangesNothing(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWinWorld(t)
	w.done(newPage(t, a.files, nil), installLine, "on an empty home")
	w.answers(a)
	w.end()
	before := w.tree()
	root, installer := relName(rootProg), relName(installerProg)
	for _, r := range []struct {
		line, file string
		fault      fault
		files      map[string][]byte
	}{
		{installLine, "install.ps1", missing, b.files},
		{installLine, "install.ps1", cut, b.files},
		{installLine, sumsName, missing, b.files},
		{installLine, formatName, missing, b.files},
		{installLine, root, cut, b.files},
		{installLine, installer, cut, b.files},
		{installLine, root, "has a byte changed", withFile(b.files, root, flipLast(b.files[root]))},
		{installLine, installer, "has a byte changed", withFile(b.files, installer, flipLast(b.files[installer]))},
		{oldUninstallLine, "install.ps1", missing, b.files},
		{oldUninstallLine, "install.ps1", cut, b.files},
		{oldUninstallLine, "install.ps1", empty, b.files},
		{uninstallLine, installer, missing, b.files},
	} {
		if !t.Run(scriptOf(r.line)+", "+r.file+" "+string(r.fault), func(t *testing.T) {
			w := w.with(t)
			p := newPage(t, r.files, map[string]fault{r.file: r.fault})
			w.throws(p, r.line)
			if r.fault == missing && !strings.HasSuffix(r.file, ".ps1") && !strings.Contains(w.out, "again") {
				w.bad("it does not say to paste the same line again")
			}
			if !slices.Contains(p.askedFor(), r.file) {
				w.bad("control: %s was never asked for (%q)", r.file, p.askedFor())
			}
			w.same(before)
			w.nothingLeft()
			w.answers(a)
			w.end()
		}) {
			return
		}
	}
	other := []byte("another program's\n")
	if err := os.WriteFile(w.root(), other, 0o755); err != nil {
		t.Fatal(err)
	}
	w.throws(newPage(t, a.files, nil), uninstallLine)
	w.nothingLeft()
	if got, err := os.ReadFile(w.root()); err != nil || !bytes.Equal(got, other) || strings.Contains(w.out, "again") { // no download broke
		w.bad("the program in the root's place holds %q (%v); want it untouched, and nobody told to paste the line again", got, err)
	}
	if _, err := os.Stat(w.installer()); err == nil {
		w.bad("%s is left, though it is the installer's", w.installer())
	}
	w.end()
}

// throws runs one of README's lines wrapped in try, as its caller: it must
// throw, and the window go on with its settings as they were.
func (w *winWorld) throws(p *page, line string) {
	w.t.Helper()
	const settings = `"$ErrorActionPreference $ProgressPreference $([Net.ServicePointManager]::SecurityProtocol) $PWD"`
	w.powershell(scriptOf(line)+", to fail", `$was = `+settings+`; try { `+p.local(line)+`; 'WENT THROUGH' } catch { "THREW $_" }; `+
		`if ($was -eq `+settings+`) { 'WINDOW AS BEFORE' } else { "WINDOW CHANGED from $was" }`)
	for _, want := range []string{"THREW ", "WINDOW AS BEFORE"} {
		if !strings.Contains(w.out, want) {
			w.bad("it did not print %q (THREW: the line threw; WINDOW AS BEFORE: the window goes on, its settings as they were)", want)
		}
	}
	if strings.Contains(w.out, "WENT THROUGH") {
		w.bad("the line went through; want it to throw")
	}
}

// Intent 2026-12-26 干净的开局 怎么做「Windows 换程序是两次改名」, 不许弄坏的「正在跑的旧程序不被原地改写」. Oracle:
// `mingos install --from` through the installed root, so that both programs
// it replaces are running: exit 0, release B's commit; and an uninstall takes
// the old files moved aside with the rest.
func TestTheInstalledProgramsAreReplacedWhileTheyRunOnWindows(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWinWorld(t)
	empty := w.tree()
	must := func(program string, args ...string) {
		t.Helper()
		w.script = filepath.Base(program) + " " + strings.Join(args, " ")
		if code := w.run(&w.out, program, args...); code != 0 {
			w.bad("exited %d; want 0", code)
			w.end()
		}
	}
	must(filepath.Join(a.dir, relName(installerProg)), "install", "--from", a.dir)
	must(w.root(), "install", "--from", b.dir)
	w.answers(b)
	must(filepath.Join(b.dir, relName(installerProg)), "uninstall")
	w.same(empty)
	w.end()
}

// Intent 2026-12-27 搬进一个文件夹 [补]「Windows 上有 `mingos <词>` 一直开着时，更新一次、两次、再多次都要成；挪开的旧文件还被占
// 着、清不掉，不算失败，等它关了，下一次更新或卸载清掉。卸载时还开着、删不掉的，照实报错，说清先关掉哪一个，关掉再卸就
// 净」. Each row is what is done, one after another, with the installed
// programs really running: the command as `mingos wait`, a word another
// component claims and that ends with its input; the installer stopped before
// its first instruction, since it has no word that lasts. Oracle: every
// update answers with the new release's commit and leaves the three files, the
// lock and, beside them, no more files than old programs still run; a refused
// uninstall leaves exactly the files of the running programs, all named in
// details.files with what the system said, and says so with not_removed and
// README's uninstall line; the
// last uninstall leaves the tree as it was, files of others with names like
// the installer's own in it.
func TestProgramsLeftRunningStopNoUpdateOnWindows(t *testing.T) {
	t.Parallel()
	built(t, "A") // before the rows, which all want it
	built(t, "B")
	for name, row := range map[string]string{
		"the first command, through three updates": "open command, update, update through the command, update, close all, update, uninstall",
		"a command of each release":                "open command, update, open command, update, open command, update, close second, update, close all, uninstall",
		"the first installer, through three":       "open installer, update, update, update, close all, update, uninstall",
		"the installed command":                    "open command, uninstall refused, close all, uninstall",
		"closed, then the same release again":      "open command, update, close all, the same again, uninstall",
		"an install after a refused uninstall":     "open command, update, uninstall refused, update, close all, uninstall",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWinWorld(t)
			w.waits()
			empty := w.tree()
			next, installed := built(t, "A"), built(t, "B")
			var running []func()
			run := func(program string, args ...string) (code int) {
				w.script = filepath.Base(program) + " " + strings.Join(args, " ")
				return w.run(&w.out, program, args...)
			}
			setup := func(rel release) string { return filepath.Join(rel.dir, relName(installerProg)) }
			for i, do := range append([]string{"update"}, strings.Split(row, ", ")...) {
				before := w.tree()
				switch do {
				case "open command":
					running = append(running, w.open(w.root(), "wait"))
				case "open installer":
					running = append(running, w.open(w.installer()))
				case "close second":
					running[1]()
					running = slices.Delete(running, 1, 2)
				case "close all":
					for _, end := range running {
						end()
					}
					running = nil
				case "update", "update through the command":
					program := setup(next)
					if do != "update" {
						program = w.root()
					}
					if code := run(program, "install", "--from", next.dir); code != 0 {
						w.bad("exited %d; want 0", code)
					}
					w.answers(next)
					next, installed = installed, next
					if do == "update" { // the other way both programs it replaces run too
						w.adds(empty, len(running), w.root(), w.installer(), w.manifest(), w.lock())
					}
				case "the same again":
					if code := run(setup(installed), "install", "--from", installed.dir); code != 0 || !strings.Contains(w.out, `"already_installed"`) {
						w.bad("exited %d; want 0 and already_installed", code)
					}
					w.same(before)
				case "uninstall refused":
					code := run(setup(installed), "uninstall")
					var e struct {
						Code, Hint string
						Details    struct {
							Files []struct{ Path, Error string }
						}
					}
					if err := json.Unmarshal([]byte(w.out), &e); err != nil || code != 3 || e.Code != "not_removed" || !strings.Contains(e.Hint, uninstallLine) {
						w.bad("exited %d with code %q and hint %q; want 3, not_removed and %s", code, e.Code, e.Hint, uninstallLine)
					}
					var left []string
					for _, f := range e.Details.Files {
						left = append(left, f.Path)
						if f.Error == "" {
							w.bad("%s is named without what the system said of it", f.Path)
						}
					}
					if len(left) != len(running) {
						w.bad("it names %q; %d programs run", left, len(running))
					}
					w.adds(empty, 0, left...)
				case "uninstall":
					if code := run(setup(installed), "uninstall"); code != 0 {
						w.bad("exited %d; want 0", code)
					}
					w.same(empty)
				default:
					t.Fatalf("no such thing to do: %s", do)
				}
				if t.Failed() {
					t.Fatalf("at %d, %s, of: %s", i, do, row)
				}
			}
		})
	}
}

// waits puts into the home a component whose word wait ends with its input,
// and files of others with names like those the installer moves its old
// programs to.
func (w *winWorld) waits() {
	w.t.Helper()
	manifest, err := json.Marshal(map[string]any{"min_reader_version": 1, "min_writer_version": 1,
		"program": filepath.Join(os.Getenv("SystemRoot"), "System32", "findstr.exe"), // findstr wait: the lines of its input with wait in them
		"words":   []map[string]string{{"name": "wait", "description": "wait for the end of the input"}}})
	if err != nil {
		w.t.Fatal(err)
	}
	bin, programs := filepath.Dir(w.installer()), filepath.Dir(w.root())
	files := map[string][]byte{filepath.Join(bin, "wait.json"): manifest}
	for _, p := range []string{
		filepath.Join(programs, ".mingos.exe.replaced.agy"), filepath.Join(programs, "mingos.exe.replaced"), filepath.Join(programs, ".agy.exe.replaced"),
		filepath.Join(bin, ".mingos-install.exe.replaced.agy"), filepath.Join(bin, ".agy.exe.replaced"),
	} {
		files[p] = []byte("another program's\n")
	}
	for p, data := range files {
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, data, 0o644)); err != nil {
			w.t.Fatal(err)
		}
	}
}

// open starts an installed program and leaves it running until close is
// called: with the arguments given, or, given none, stopped before its first
// instruction. close checks that it ran until then.
func (w *winWorld) open(program string, args ...string) (close func()) {
	w.t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Dir, cmd.Env = os.Getenv("SystemRoot"), w.env() // its own directory would not go while it runs
	if len(args) == 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x4 /* CREATE_SUSPENDED */}
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		w.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		w.t.Fatalf("start %s: %v", filepath.Base(program), err)
	}
	ended := false
	end := func() {
		if ended {
			return
		}
		ended = true
		_ = stdin.Close()
		if len(args) == 0 {
			_ = cmd.Process.Kill()
		}
		defer time.AfterFunc(time.Minute, func() { _ = cmd.Process.Kill() }).Stop()
		_ = cmd.Wait() // how it ended is looked at below
	}
	w.t.Cleanup(end) // before the test's directory goes
	return func() {
		w.t.Helper()
		end()
		if code := cmd.ProcessState.ExitCode(); code != 1 { // findstr's when no line matched, and a kill's
			w.bad("control: %s, left running, exited %d; want 1, once it was closed", filepath.Base(program), code)
		}
	}
}

// adds checks that the tree is that of before with the files given added, and
// at most more others.
func (w *winWorld) adds(before map[string]string, more int, files ...string) {
	w.t.Helper()
	after := w.tree()
	for _, p := range files {
		rel, _ := filepath.Rel(filepath.Dir(w.home), p)
		if _, there := after[rel]; !there {
			w.bad("%s is not there", p)
		}
		delete(after, rel)
	}
	for k, v := range before {
		if after[k] != v {
			w.bad("%s was %q, is %q", k, v, after[k])
		}
		delete(after, k)
	}
	if len(after) > more {
		w.bad("there too: %q; want at most %d", slices.Sorted(maps.Keys(after)), more)
	}
}

// Intent 2026-12-26 测什么「已装的那一份自己来卸 → 拒绝，什么都没动，提示里是卸载那一行」; 怎么做「卸载在取锁之前就拒绝…
// 不只认「经根起的」，直接起已装的安装程序同样删不掉自己」. Oracle: started through the
// root and directly, with the lock held by this test all the while (one
// that waited for it would say busy, a minute on): self_uninstall, exit
// not 0, README's uninstall line in the hint, the tree unchanged.
func TestTheInstalledInstallerRefusesToRemoveItselfOnWindows(t *testing.T) {
	t.Parallel()
	a := built(t, "A")
	w := newWinWorld(t)
	w.done(newPage(t, a.files, nil), installLine, "on an empty home")
	w.answers(a)
	w.end()
	before := w.tree()
	for _, program := range []string{w.root(), w.installer()} {
		if !t.Run(filepath.Base(program), func(t *testing.T) {
			w := w.with(t)
			held, err := lock.Acquire(w.lock(), 0)
			if err != nil {
				t.Fatalf("holding the lock: %v", err)
			}
			w.script = filepath.Base(program) + " uninstall"
			code := func() int {
				defer held.Release() // also when run ends the test
				return w.run(&w.out, program, "uninstall")
			}()
			var e struct{ Code, Hint string }
			if err := json.Unmarshal([]byte(w.out), &e); err != nil || code == 0 || e.Code != "self_uninstall" {
				w.bad("exited %d with code %q; want a failure, self_uninstall", code, e.Code)
			}
			if !strings.Contains(e.Hint, uninstallLine) {
				w.bad("the hint does not hold %s", uninstallLine)
			}
			w.same(before)
			w.answers(a)
			w.end()
		}) {
			return
		}
	}
}

// Intent 2026-12-26 怎么做「下到一半的脚本什么都不跑」「`install.ps1`、`uninstall.ps1` 同理」.
// Oracle: each script cut after every line but its last, one after another
// in one window: the page is asked for nothing, nothing is written. The
// control: read the same way and whole, it asks for the release.
func TestAWindowsScriptCutShortRunsNothing(t *testing.T) {
	t.Parallel()
	made := scripts(t)
	for _, name := range []string{"install.ps1", "uninstall.ps1"} {
		data, err := os.ReadFile(filepath.Join(made, name))
		if err != nil {
			t.Error(err)
			continue
		}
		w := newWinWorld(t)
		p := newPage(t, built(t, "A").files, nil)
		before := w.tree()
		script := filepath.Join(w.home, "half.txt")
		if err := os.WriteFile(script, []byte(strings.TrimRight(p.local(string(data)), "\r\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		w.powershell(name+" cut short", "$lines = @(Get-Content '"+script+"'); for ($n = 1; $n -lt $lines.Count; $n++) { try { ($lines[0..($n-1)] -join \"`n\") | iex } catch { } }; 'CUT EVERYWHERE'")
		if !strings.Contains(w.out, "CUT EVERYWHERE") {
			w.bad("%s cut short closed the window", name)
		}
		if asked := p.askedFor(); len(asked) != 0 {
			w.bad("%s cut short asked for %q", name, asked)
		}
		w.same(before)
		w.nothingLeft()
		w.end()
		w.powershell(name+" whole", "@(Get-Content '"+script+"') -join \"`n\" | iex")
		if !slices.Contains(p.askedFor(), sumsName) {
			w.bad("control: %s whole asked for no release (%q)", name, p.askedFor())
		}
		w.end()
	}
}
