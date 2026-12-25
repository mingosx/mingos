//go:build windows

package main

// install.ps1 and uninstall.ps1, run by README's lines in Windows
// PowerShell 5.1 (powershell.exe, what every Windows has), their two
// addresses alone replaced by the test's page (script_test.go); and the
// installed installer asked to remove itself. Only the hosted Windows
// machine runs these, and only their output comes back from it, so every
// failure prints what the script printed.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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

// README's lines for Windows (intent 2026-12-26 他要什么), written out.
const (
	installLine   = "irm https://raw.githubusercontent.com/mingosx/mingos/main/install.ps1 | iex"
	uninstallLine = "irm https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.ps1 | iex"
)

// winWorld is one test's own user: %USERPROFILE%, %LOCALAPPDATA% and
// %TEMP% below the test's temporary directory.
type winWorld struct {
	t                *testing.T
	home, local, tmp string
	cwd              string
}

func newWinWorld(t *testing.T) *winWorld {
	t.Helper()
	base := t.TempDir()
	w := &winWorld{t: t, home: filepath.Join(base, "home"), local: filepath.Join(base, "local"), tmp: filepath.Join(base, "tmp"), cwd: filepath.Join(base, "cwd")}
	for _, d := range []string{w.home, w.local, w.tmp, w.cwd} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// The installer's places (layout.Windows), written out.
func (w *winWorld) root() string { return filepath.Join(w.local, "Programs", "mingos", "mingos.exe") }
func (w *winWorld) installer() string {
	return filepath.Join(w.local, "mingos", "programs", "mingos-install.exe")
}
func (w *winWorld) lock() string { return filepath.Join(w.local, "mingos", "install.lock") }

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
	own := []string{"USERPROFILE=" + w.home, "HOMEDRIVE=" + drive, "HOMEPATH=" + strings.TrimPrefix(w.home, drive), // PowerShell 5.1's $HOME is the last two
		"LOCALAPPDATA=" + w.local, "APPDATA=" + filepath.Join(w.home, "roaming"), "TEMP=" + w.tmp, "TMP=" + w.tmp}
	named := func(env []string, name string) bool {
		return slices.ContainsFunc(env, func(kv string) bool {
			k, _, _ := strings.Cut(kv, "=")
			return strings.EqualFold(k, name)
		})
	}
	if !named(all, "PROCESSOR_ARCHITECTURE") {
		w.t.Fatalf("Windows did not give this user's default environment (no PROCESSOR_ARCHITECTURE); got %q", all)
	}
	return append(slices.DeleteFunc(all, func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return named(own, k)
	}), own...)
}

func (w *winWorld) run(bin string, args ...string) (code int, out string) {
	w.t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Env = w.cwd, w.env()
	var b bytes.Buffer
	cmd.Stdout, cmd.Stderr = &b, &b
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		w.t.Fatalf("start %s: %v", bin, err)
	}
	late := time.AfterFunc(2*time.Minute, func() { _ = cmd.Process.Kill() })
	err := cmd.Wait()
	if !late.Stop() {
		w.t.Fatalf("%s %q did not end within two minutes\n%s", bin, args, b.String())
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		w.t.Fatalf("%s %q: %v\n%s", bin, args, err, b.String())
	}
	return cmd.ProcessState.ExitCode(), b.String()
}

// powershell runs command in Windows PowerShell 5.1, under the execution
// policy a desktop has by default, which runs no script file.
func (w *winWorld) powershell(command string) (int, string) {
	w.t.Helper()
	return w.run(filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Restricted", "-Command", command)
}

// done runs one of README's lines, which must succeed, leave the window
// open and leave nothing in the profile, the working directory and the
// temporary directory, which held something while SHA256SUMS was served.
func (w *winWorld) done(p *page, line string) string {
	w.t.Helper()
	var during []os.DirEntry
	p.onSums = func() { during, _ = os.ReadDir(w.tmp) }
	code, out := w.powershell(p.local(line) + "; 'WINDOW STILL OPEN'")
	if code != 0 || !strings.Contains(out, "WINDOW STILL OPEN") {
		w.t.Fatalf("%s exited %d; want 0 and the window still open\n%s", line, code, out)
	}
	if len(during) == 0 {
		w.t.Errorf("%%TEMP%% was empty while the release was downloaded: it went somewhere this test does not see\n%s", out)
	}
	w.nothingLeft(out)
	return out
}

// nothingLeft checks the temporary and the working directory and the
// profile hold nothing but what Windows itself puts there.
func (w *winWorld) nothingLeft(out string) {
	w.t.Helper()
	windowsOwn := []string{"roaming", "AppData", "half.txt"} // half.txt: this file's own
	for _, dir := range []string{w.tmp, w.cwd, w.home} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !slices.Contains(windowsOwn, e.Name()) && !strings.HasPrefix(e.Name(), "__PSScriptPolicyTest_") {
				w.t.Errorf("%s is left in %s\n%s", e.Name(), dir, out)
			}
		}
	}
}

// tree is every entry below %LOCALAPPDATA% but Windows' and PowerShell's
// own (Microsoft, Temp): a file with its time and fingerprint.
func (w *winWorld) tree() map[string]string {
	s := map[string]string{}
	_ = filepath.WalkDir(w.local, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(w.local, p)
		switch {
		case err != nil:
			s[rel] = err.Error()
		case rel == "Microsoft" || rel == "Temp":
			return fs.SkipDir
		case d.IsDir():
			s[rel] = "directory"
		default:
			info, _ := d.Info()
			data, err := os.ReadFile(p)
			s[rel] = fmt.Sprint(info.ModTime(), " ", len(data), " ", sha(data), " ", err)
		}
		return nil
	})
	return s
}

func (w *winWorld) same(before map[string]string, what, out string) {
	w.t.Helper()
	after := w.tree()
	for k, v := range before {
		if after[k] != v {
			w.t.Errorf("%s: %s was %q, is %q\n%s", what, k, v, after[k], out)
		}
	}
	for k, v := range after {
		if _, was := before[k]; !was {
			w.t.Errorf("%s: %s appeared (%s)\n%s", what, k, v, out)
		}
	}
}

// answers checks the installed root's --version names rel's commit.
func (w *winWorld) answers(rel release, printed string) {
	w.t.Helper()
	if _, err := os.Stat(w.root()); err != nil {
		w.t.Errorf("no root is installed: %v; the line printed\n%s", err, printed)
		return
	}
	code, out := w.run(w.root(), "--version")
	var id struct{ Version, Commit string }
	if err := json.Unmarshal([]byte(out), &id); err != nil || code != 0 || id.Version == "" || id.Commit != rel.commit {
		w.t.Errorf("mingos --version exited %d, %s; want a version and commit %s", code, out, rel.commit)
	}
}

// others puts other programs' files beside where mingos goes, one of them
// in the directory that holds its data and its lock.
func (w *winWorld) others() {
	w.t.Helper()
	for _, p := range []string{filepath.Join(w.local, "Programs", "agy", "agy.exe"), filepath.Join(w.local, "otherapp", "data.txt"), filepath.Join(w.local, "mingos", "test", "record.json")} {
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
//
//mingos:tier 2
func TestTheWindowsLinesInstallUpdateAndTakeEverythingAway(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWinWorld(t)
	w.others()
	empty := w.tree()
	pa, pb := newPage(t, a.files, nil), newPage(t, b.files, nil)

	w.answers(a, w.done(pa, installLine))
	pa.onlyOwn(t)
	before := w.tree()
	out := w.done(pa, installLine)
	if !strings.Contains(out, `"already_installed"`) {
		t.Errorf("the second run does not say already_installed\n%s", out)
	}
	w.same(before, "the second run wrote", out)
	w.answers(b, w.done(pb, installLine))
	for _, when := range []string{"over an install, others' files beside it", "over an install", "with nothing installed"} {
		if when == "over an install" { // nobody else's file beside the lock: its directory goes too
			if err := os.RemoveAll(filepath.Join(w.local, "mingos")); err != nil {
				t.Fatal(err)
			}
			empty = w.tree()
			w.answers(b, w.done(pb, installLine))
		}
		out := w.done(pb, uninstallLine)
		if !slices.Contains(pb.askedFor(), "uninstall.ps1") {
			t.Errorf("control: uninstall.ps1 was never asked for\n%s", out)
		}
		w.same(empty, "the uninstall line "+when, out)
	}
}

// Intent 2026-12-26 测什么「下到一半断开、取不到脚本或文件 → 退非 0，家目录不变，已装的照跑，临时目录已删」「任一程序换一
// 个字节 → 拒装，除空锁文件外家目录不变」; 怎么做「不改调用方窗口的设置，失败用 `throw` 不用 `exit`（会关掉人家的
// 窗口）」. Oracle: release A installed, then a line against a page of B
// that fails: the line, wrapped in try as its caller, throws; the window
// goes on, its settings as they were; the tree and A's root as before.
// Last, the uninstall line where the installer itself fails (the record
// gone, the root there: 「没有记录、根还在 → 报失败」) throws too.
// Whether 5.1 notices a file cut short is not known here: if it does not,
// the installer refuses it. The lock is there from A's install.
//
//mingos:tier 2
func TestAWindowsLineThatFailsThrowsAndChangesNothing(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWinWorld(t)
	w.done(newPage(t, a.files, nil), installLine)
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
		{installLine, fmFormatName, missing, b.files},
		{installLine, root, cut, b.files},
		{installLine, installer, cut, b.files},
		{installLine, root, "has a byte changed", withFile(b.files, root, flipLast(b.files[root]))},
		{installLine, installer, "has a byte changed", withFile(b.files, installer, flipLast(b.files[installer]))},
		{uninstallLine, "uninstall.ps1", missing, b.files},
		{uninstallLine, "install.ps1", missing, b.files},
		{uninstallLine, "install.ps1", cut, b.files},
		{uninstallLine, "install.ps1", empty, b.files},
		{uninstallLine, installer, missing, b.files},
	} {
		t.Run(r.line[strings.LastIndex(r.line, "/")+1:]+", "+r.file+" "+string(r.fault), func(t *testing.T) {
			w := &winWorld{t: t, home: w.home, local: w.local, tmp: w.tmp, cwd: w.cwd}
			p := newPage(t, r.files, map[string]fault{r.file: r.fault})
			out := w.throws(p, r.line)
			if !slices.Contains(p.askedFor(), r.file) {
				t.Errorf("control: %s was never asked for (%q)\n%s", r.file, p.askedFor(), out)
			}
			w.same(before, "a failed line changed something", out)
			w.nothingLeft(out)
			w.answers(a, out)
		})
	}
	if err := os.Remove(filepath.Join(w.local, "mingos", "install", "receipt.json")); err != nil {
		t.Fatal(err)
	}
	out := w.throws(newPage(t, a.files, nil), uninstallLine)
	w.nothingLeft(out)
	w.answers(a, out)
}

// throws runs one of README's lines wrapped in try, as its caller: it must
// throw, and the window go on with its settings as they were.
func (w *winWorld) throws(p *page, line string) string {
	w.t.Helper()
	const settings = `"$ErrorActionPreference $ProgressPreference $([Net.ServicePointManager]::SecurityProtocol) $PWD"`
	_, out := w.powershell(`$was = ` + settings + `; try { ` + p.local(line) + `; 'WENT THROUGH' } catch { "THREW $_" }; ` +
		`if ($was -eq ` + settings + `) { 'WINDOW AS BEFORE' } else { "WINDOW CHANGED from $was" }`)
	if !strings.Contains(out, "THREW ") || strings.Contains(out, "WENT THROUGH") || !strings.Contains(out, "WINDOW AS BEFORE") {
		w.t.Errorf("%s: want it to throw and leave the window as before; it printed\n%s", line, out)
	}
	return out
}

// Intent 2026-12-26 测什么「已装的那一份自己来卸 → 拒绝，什么都没动，提示里是卸载那一行」; 怎么做「卸载在取锁之前就拒绝…
// 不只认「经根起的」，直接起已装的安装程序同样删不掉自己」. Oracle: started through the
// root and directly, with the lock held by this test all the while (one
// that waited for it would say busy, a minute on): self_uninstall, exit
// not 0, README's uninstall line in the hint, the tree unchanged.
//
//mingos:tier 2
func TestTheInstalledInstallerRefusesToRemoveItselfOnWindows(t *testing.T) {
	t.Parallel()
	a := built(t, "A")
	w := newWinWorld(t)
	w.done(newPage(t, a.files, nil), installLine)
	before := w.tree()
	for _, program := range []string{w.root(), w.installer()} {
		t.Run(filepath.Base(program), func(t *testing.T) {
			w := &winWorld{t: t, home: w.home, local: w.local, tmp: w.tmp, cwd: w.cwd}
			held, err := lock.Acquire(w.lock(), 0, lock.Clock{Now: time.Now, Sleep: time.Sleep})
			if err != nil {
				t.Fatalf("holding the lock: %v", err)
			}
			code, out := func() (int, string) {
				defer held.Release() // also when run ends the test
				return w.run(program, "uninstall")
			}()
			var e struct{ Code, Hint string }
			if err := json.Unmarshal([]byte(out), &e); err != nil || code == 0 || e.Code != "self_uninstall" || !strings.Contains(e.Hint, uninstallLine) {
				t.Errorf("exited %d; want self_uninstall with README's uninstall line in the hint\n%s", code, out)
			}
			w.same(before, "a refused uninstall changed something", out)
		})
	}
	w.answers(a, "")
}

// Intent 2026-12-26 怎么做「下到一半的脚本什么都不跑」「`install.ps1`、`uninstall.ps1` 同理」.
// Oracle: each script cut after every line but its last, one after another
// in one window: the page is asked for nothing, nothing is written. The
// control: read the same way and whole, it asks for the release.
//
//mingos:tier 2
func TestAWindowsScriptCutShortRunsNothing(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"install.ps1", "uninstall.ps1"} {
		data, err := os.ReadFile(filepath.Join(projectRoot(t), name))
		if err != nil {
			t.Errorf("the repository root holds no %s: %v", name, err)
			continue
		}
		w := newWinWorld(t)
		p := newPage(t, built(t, "A").files, nil)
		before := w.tree()
		script := filepath.Join(w.home, "half.txt")
		if err := os.WriteFile(script, []byte(strings.TrimRight(p.local(string(data)), "\r\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		_, out := w.powershell("$lines = @(Get-Content '" + script + "'); for ($n = 1; $n -lt $lines.Count; $n++) { try { ($lines[0..($n-1)] -join \"`n\") | iex } catch { } }; 'CUT EVERYWHERE'")
		if !strings.Contains(out, "CUT EVERYWHERE") {
			t.Errorf("%s cut short closed the window\n%s", name, out)
		}
		if asked := p.askedFor(); len(asked) != 0 {
			t.Errorf("%s cut short asked for %q\n%s", name, asked, out)
		}
		w.same(before, name+" cut short wrote", out)
		w.nothingLeft(out)
		_, out = w.powershell("@(Get-Content '" + script + "') -join \"`n\" | iex")
		if !slices.Contains(p.askedFor(), sumsName) {
			t.Errorf("control: %s whole asked for no release (%q)\n%s", name, p.askedFor(), out)
		}
	}
}
