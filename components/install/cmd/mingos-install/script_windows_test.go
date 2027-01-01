package main

// install.ps1 and uninstall.ps1, run by the lines people paste, in Windows
// PowerShell 5.1 (powershell.exe, what every Windows has), their two
// addresses alone replaced by the test's page (script_test.go); and the
// installed installer asked to remove itself. Only the hosted Windows
// machine runs these, so what is wrong has to be read off its log: a failed
// test says last which script it started and what that printed.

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
)

// The lines for Windows, written out.
const (
	installLine   = "irm https://github.com/mingosx/mingos/releases/latest/download/install.ps1 | iex"
	uninstallLine = "irm https://github.com/mingosx/mingos/releases/latest/download/uninstall.ps1 | iex"
)

// winWorld is one test's own user: %USERPROFILE%, %LOCALAPPDATA% and
// %TEMP% below the test's temporary directory.
type winWorld struct {
	t                *testing.T
	home, local, tmp string
	cwd              string
	script, out      string // the script started last, and what it printed
	stdout           string // its standard output alone
}

// with is w for a subtest.
func (w *winWorld) with(t *testing.T) *winWorld {
	sub := &winWorld{t: t, home: w.home, local: w.local, tmp: w.tmp, cwd: w.cwd}
	sub.tellIfFailed()
	return sub
}

func (w *winWorld) tellIfFailed() {
	w.t.Cleanup(func() {
		if w.t.Failed() {
			w.t.Logf("last started: %s; it printed:\n%s", w.script, w.out)
		}
	})
}

// end ends the test if anything is wrong by now: what comes next builds on it.
func (w *winWorld) end() {
	if w.t.Failed() {
		w.t.FailNow()
	}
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
	w.tellIfFailed()
	return w
}

// scriptOf is the script one of the lines runs.
func scriptOf(line string) string {
	return strings.TrimSuffix(line[strings.LastIndex(line, "/")+1:], " | iex")
}

// The installer's places, written out.
func (w *winWorld) root() string { return filepath.Join(w.local, "Programs", "mingos", "mingos.exe") }
func (w *winWorld) installer() string {
	return filepath.Join(w.own(), "bin", "mingos-install.exe")
}
func (w *winWorld) own() string { return filepath.Join(w.home, ".mingos") }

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
		w.t.Fatalf("Windows did not give this user's default environment (no PROCESSOR_ARCHITECTURE, no SystemDrive, or %%SystemDrive%% left unexpanded); got\n%s", strings.Join(all, "\n"))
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

// done runs one of the lines, which must succeed, leave the window
// open and leave nothing in the profile, the working directory and the
// temporary directory, which held something while SHA256SUMS was served.
func (w *winWorld) done(p *page, line, when string) {
	w.t.Helper()
	var during []os.DirEntry
	p.onSums = func() { during, _ = os.ReadDir(w.tmp) }
	code := w.powershell(scriptOf(line)+", "+when, p.local(line)+"; 'WINDOW STILL OPEN'")
	if code != 0 || !strings.Contains(w.out, "WINDOW STILL OPEN") {
		w.t.Errorf("it exited %d; want 0 and the window still open", code)
	}
	if strings.Contains(strings.ToLower(w.stdout), "download") || !strings.Contains(strings.ToLower(w.out), "download") {
		w.t.Errorf("it does not say on stderr alone that it downloads")
	}
	if len(during) == 0 {
		w.t.Errorf("%%TEMP%% was empty while the release was downloaded: it went somewhere this test does not see")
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
				w.t.Errorf("%s is left in the test's %s", e.Name(), filepath.Base(dir))
			}
		}
	}
	if _, err := os.Lstat(w.elsewhere()); err == nil {
		w.t.Errorf("%s was made: HOME was followed", w.elsewhere())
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
			w.t.Errorf("%s was %q, is %q", k, v, after[k])
		}
	}
	for k, v := range after {
		if _, was := before[k]; !was {
			w.t.Errorf("%s appeared (%s)", k, v)
		}
	}
}

// answers checks the installed root's --version names rel's commit.
func (w *winWorld) answers(rel release) {
	w.t.Helper()
	if _, err := os.Stat(w.root()); err != nil {
		w.t.Errorf("no root is installed")
		return
	}
	var out string
	code := w.run(&out, w.root(), "--version")
	var id struct{ Version, Commit string }
	if err := json.Unmarshal([]byte(out), &id); err != nil || code != 0 || id.Version == "" || id.Commit != rel.commit {
		w.t.Errorf("mingos --version exited %d; want a version and commit %s; it printed %s", code, rel.commit, out)
	}
}

// others puts other programs' files beside where mingos goes, one of them
// in its own directory and one in the command's.
func (w *winWorld) others() {
	w.t.Helper()
	for _, p := range []string{filepath.Join(w.local, "Programs", "agy", "agy.exe"), filepath.Join(w.local, "otherapp", "data.txt"), filepath.Join(w.own(), "note", "notes.jsonl"), filepath.Join(filepath.Dir(w.root()), "notes.txt")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			w.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("another program's\n"), 0o644); err != nil {
			w.t.Fatal(err)
		}
	}
}

// The lines on Windows, in the order a person meets them: install, again,
// update, uninstall, each leaving everybody else's files alone. One test, since
// each start of PowerShell costs seconds there.
func TestTheWindowsLinesInstallUpdateAndTakeEverythingAway(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWinWorld(t)
	w.others()
	empty := w.tree()
	pa, pb := newPage(t, a.files, nil), newPage(t, b.files, nil)

	w.done(pa, installLine, "on an empty home")
	w.answers(a)
	for _, name := range []string{"mingos-space.exe", "space.json"} {
		if _, err := os.Lstat(filepath.Join(w.own(), "bin", name)); !os.IsNotExist(err) {
			t.Errorf("plain install left %s (%v)", name, err)
		}
	}
	pa.onlyOwn(t)
	w.end()
	before := w.tree()
	w.done(pa, installLine, "again")
	if !strings.Contains(w.out, `"already_installed"`) {
		w.t.Errorf("the second run does not say already_installed")
	}
	w.same(before)
	w.end()
	w.script = "mingos.exe install"
	if code := w.run(&w.out, w.root(), "install"); code != 2 || !strings.Contains(w.out, `"usage"`) {
		w.t.Errorf("exited %d; want 2 and usage", code)
	}
	w.end()
	w.done(pb, installLine, "over an older release")
	w.answers(b)
	w.end()
	w.done(pb, uninstallLine, "over an install, others' files beside it")
	w.same(empty)
	w.end()
	// Nobody else's file in the two directories: they go too.
	if err := errors.Join(os.RemoveAll(w.own()), os.RemoveAll(filepath.Dir(w.root()))); err != nil {
		t.Fatal(err)
	}
	empty = w.tree()
	w.done(pa, old(installLine), "on an empty home, the old line")
	w.answers(a)
	w.end()
	w.done(pa, old(uninstallLine), "over an install, the old line")
	w.same(empty)
	w.end()
	w.done(pb, uninstallLine, "with nothing installed")
	w.same(empty)
	if asked := pb.askedFor(); slices.Contains(asked, "main/install.ps1") {
		t.Errorf("asked for %q; want nothing but the release's files", asked)
	}
}

// Installed, mingos must be found by its name in a window opened next. The one
// test that looks at the real Path of the user, and so the one that is not
// parallel: the others add to it and take away from it, each its own directory.
func TestANewWindowFindsTheInstalledCommandOnWindows(t *testing.T) {
	a := built(t, "A")
	w := newWinWorld(t)
	for _, step := range []struct {
		args []string
		runs bool
	}{{[]string{"install", "--from", a.dir}, true}, {[]string{"uninstall"}, false}} {
		if code := w.run(&w.out, filepath.Join(a.dir, relName(installerProg)), step.args...); code != 0 {
			w.t.Errorf("%s exited %d; want 0", step.args[0], code)
		}
		if code := w.run(&w.out, filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/c", "mingos", "--version"); (code == 0 && strings.Contains(w.out, a.commit)) != step.runs {
			w.t.Errorf("after the %s, mingos in a new window exited %d; want it found: %v", step.args[0], code, step.runs)
		}
	}
}

// A line that fails must say so to its caller without closing his window or
// changing its settings, and harm nothing that is installed.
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
	}{
		{installLine, "install.ps1", missing},
		{installLine, "install.ps1", cut},
		{installLine, sumsName, missing},
		{installLine, root, missing},
		{installLine, root, cut},
		{installLine, installer, cut},
		{uninstallLine, "install.ps1", missing},
		{uninstallLine, "install.ps1", cut},
		{uninstallLine, "install.ps1", empty},
		{uninstallLine, installer, missing},
	} {
		if !t.Run(scriptOf(r.line)+", "+r.file+" "+string(r.fault), func(t *testing.T) {
			w := w.with(t)
			p := newPage(t, b.files, map[string]fault{r.file: r.fault})
			w.throws(p, r.line)
			// Of its own script not there a line can say nothing; whether 5.1
			// notices a file cut short is not known here.
			if (r.fault == missing || r.fault == empty) && r.file != scriptOf(r.line) && !strings.Contains(w.out, "again") {
				w.t.Errorf("it does not say to paste the same line again")
			}
			if !slices.Contains(p.askedFor(), r.file) {
				w.t.Errorf("control: %s was never asked for (%q)", r.file, p.askedFor())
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
		w.t.Errorf("the program in the root's place holds %q (%v); want it untouched, and nobody told to paste the line again", got, err)
	}
	if _, err := os.Stat(w.installer()); err == nil {
		w.t.Errorf("%s is left, though it is the installer's", w.installer())
	}
	w.end()
}

// throws runs one of the lines wrapped in try, as its caller: it must
// throw, and the window go on with its settings as they were.
func (w *winWorld) throws(p *page, line string) {
	w.t.Helper()
	const settings = `"$ErrorActionPreference $ProgressPreference $([Net.ServicePointManager]::SecurityProtocol) $PWD"`
	w.powershell(scriptOf(line)+", to fail", `$was = `+settings+`; try { `+p.local(line)+`; 'WENT THROUGH' } catch { "THREW $_" }; `+
		`if ($was -eq `+settings+`) { 'WINDOW AS BEFORE' } else { "WINDOW CHANGED from $was" }`)
	for _, want := range []string{"THREW ", "WINDOW AS BEFORE"} {
		if !strings.Contains(w.out, want) {
			w.t.Errorf("it did not print %q (THREW: the line threw; WINDOW AS BEFORE: the window goes on, its settings as they were)", want)
		}
	}
	if strings.Contains(w.out, "WENT THROUGH") {
		w.t.Errorf("the line went through; want it to throw")
	}
}

// Windows neither replaces nor removes a running program: somebody with a mingos
// open must still be able to update, any number of times, and be told what to
// close when he uninstalls. Each row is what is done, one after another. The
// command runs as `mingos wait`, a word of another component that ends with its
// input; the installer has no word that lasts, and is stopped before its first
// instruction.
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
			var files []string // what an install puts there, as the first one did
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
						w.t.Errorf("exited %d; want 0", code)
					}
					w.answers(next)
					next, installed = installed, next
					if files == nil {
						for rel := range w.tree() {
							if _, was := empty[rel]; !was {
								files = append(files, filepath.Join(filepath.Dir(w.home), rel))
							}
						}
					}
					if do == "update" { // the other way the programs it replaces run too
						w.adds(empty, len(running), files...)
					}
				case "the same again":
					if code := run(setup(installed), "install", "--from", installed.dir); code != 0 || !strings.Contains(w.out, `"already_installed"`) {
						w.t.Errorf("exited %d; want 0 and already_installed", code)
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
						w.t.Errorf("exited %d with code %q and hint %q; want 3, not_removed and %s", code, e.Code, e.Hint, uninstallLine)
					}
					var left []string
					for _, f := range e.Details.Files {
						left = append(left, f.Path)
						if f.Error == "" {
							w.t.Errorf("%s is named without what the system said of it", f.Path)
						}
					}
					if len(left) != len(running) {
						w.t.Errorf("it names %q; %d programs run", left, len(running))
					}
					w.adds(empty, 0, left...)
				case "uninstall":
					if code := run(setup(installed), "uninstall"); code != 0 {
						w.t.Errorf("exited %d; want 0", code)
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
	manifest, err := json.Marshal(map[string]any{"min_reader_version": 1,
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
			w.t.Errorf("control: %s, left running, exited %d; want 1, once it was closed", filepath.Base(program), code)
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
			w.t.Errorf("%s is not there", p)
		}
		delete(after, rel)
	}
	for k, v := range before {
		if after[k] != v {
			w.t.Errorf("%s was %q, is %q", k, v, after[k])
		}
		delete(after, k)
	}
	if len(after) > more {
		w.t.Errorf("there too: %q; want at most %d", slices.Sorted(maps.Keys(after)), more)
	}
}

// Windows removes no running program: the installed installer asked to
// uninstall would leave itself behind and take the rest. Oracle: started
// through the root and directly: self_uninstall, exit not 0, the uninstall line
// in the hint, the tree unchanged.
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
			w.script = filepath.Base(program) + " uninstall"
			code := w.run(&w.out, program, "uninstall")
			var e struct{ Code, Hint string }
			if err := json.Unmarshal([]byte(w.out), &e); err != nil || code == 0 || e.Code != "self_uninstall" {
				w.t.Errorf("exited %d with code %q; want a failure, self_uninstall", code, e.Code)
			}
			if !strings.Contains(e.Hint, uninstallLine) {
				w.t.Errorf("the hint does not hold %s", uninstallLine)
			}
			w.same(before)
			w.answers(a)
			w.end()
		}) {
			return
		}
	}
}

// As on Unix: a script cut short after any line must do nothing at all.
func TestAWindowsScriptCutShortRunsNothing(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"install.ps1", "uninstall.ps1"} {
		data, err := os.ReadFile(filepath.Join("../../../..", name))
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
			w.t.Errorf("%s cut short closed the window", name)
		}
		if asked := p.askedFor(); len(asked) != 0 {
			w.t.Errorf("%s cut short asked for %q", name, asked)
		}
		w.same(before)
		w.nothingLeft()
		w.end()
		w.powershell(name+" whole", "@(Get-Content '"+script+"') -join \"`n\" | iex")
		if !slices.Contains(p.askedFor(), sumsName) {
			w.t.Errorf("control: %s whole asked for no release (%q)", name, p.askedFor())
		}
		w.end()
	}
}

// A stale session PATH must not hide a fresh Git install from either command.
func TestWindowsFindsGitOutsideTheSessionPath(t *testing.T) {
	t.Parallel()
	a := built(t, "A")
	tmp := t.TempDir()
	src, proxy := filepath.Join(tmp, "forward.go"), filepath.Join(tmp, "git.exe")
	// The runner has Git on its real Path. A successful init alone would not tell which Git was found.
	if err := os.WriteFile(src, []byte(`package main
import ("os";"os/exec";"fmt")
func main(){
    f,err:=os.OpenFile(os.Args[0]+".calls",os.O_APPEND|os.O_WRONLY|os.O_CREATE,0600)
    if err!=nil {panic(err)}
    fmt.Fprintln(f,os.Args[1:])
    f.Close()
    cmd:=exec.Command(os.Getenv("REAL_GIT"),os.Args[1:]...)
    cmd.Stdout,cmd.Stderr=os.Stdout,os.Stderr
    if err:=cmd.Run();err!=nil{os.Exit(1)}
}
`), 0600); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-buildvcs=false", "-o", proxy, src)
	build.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOMODCACHE="+filepath.Join(tmp, "mod"))
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, base := range []string{"ProgramFiles", "LOCALAPPDATA"} {
		t.Run(base, func(t *testing.T) {
			w := newWinWorld(t)
			p := newPage(t, a.files, nil)
			defer w.done(p, uninstallLine, "after choosing space")
			dir := filepath.Join(filepath.Dir(w.home), "programs", "Git", "cmd")
			if base == "LOCALAPPDATA" {
				dir = filepath.Join(w.local, "Programs", "Git", "cmd")
			}
			git := filepath.Join(dir, "git.exe")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(proxy, git); err != nil {
				t.Fatal(err)
			}
			code := w.powershell("install space and create a repository", p.local(`
$ErrorActionPreference = 'Stop'
$env:REAL_GIT = (Get-Command git.exe).Source
$env:Path = $env:TEMP
$env:ProgramFiles = "$env:USERPROFILE\..\programs"
$env:GIT_CONFIG_NOSYSTEM = '1'
$env:GIT_CONFIG_GLOBAL = 'NUL'
$text = irm 'https://github.com/mingosx/mingos/releases/latest/download/install.ps1'
iex "& { $text } install space"
if (-not (Test-Path '`+git+`.calls')) { throw 'installer did not try the Git in the temporary home' }
& "$env:LOCALAPPDATA\Programs\mingos\mingos.exe" space new --path "$env:USERPROFILE\..\repo"
exit $LASTEXITCODE`))
			head := filepath.Join(filepath.Dir(w.home), "repo", ".git", "HEAD")
			record, err := os.ReadFile(git + ".calls")
			if _, missing := os.Stat(head); code != 0 || err != nil || missing != nil || !bytes.Contains(record, []byte("init")) {
				t.Errorf("Git outside PATH: exit %d, HEAD %v, calls %q (%v)\n%s", code, missing, record, err, w.out)
			}
		})
	}
}
