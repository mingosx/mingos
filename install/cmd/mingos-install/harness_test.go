//go:build unix

package main

// The homes the Unix tests install into, and how a program is run there and
// what it said read. Every path the installer uses is written out here, not
// taken from the code under test.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

type world struct {
	t                   *testing.T
	base                string // everything of this world lies below it
	home, tmp, cwd, aux string // the user's home, TMPDIR and working directory; the test's own files
}

func newWorld(t *testing.T) *world {
	t.Helper()
	base := t.TempDir()
	w := &world{t: t, base: base, home: filepath.Join(base, "home"), tmp: filepath.Join(base, "tmp"),
		cwd: filepath.Join(base, "cwd"), aux: filepath.Join(base, "aux")}
	for _, d := range []string{w.home, w.tmp, w.cwd, w.aux} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w *world) with(t *testing.T) *world {
	c := *w
	c.t = t
	return &c
}

func (w *world) bin() string           { return filepath.Join(w.home, ".local/bin") }
func (w *world) rootPath() string      { return filepath.Join(w.bin(), "mingos") }
func (w *world) dataDir() string       { return filepath.Join(w.home, ".local/share/mingos") }
func (w *world) installerPath() string { return filepath.Join(w.dataDir(), "programs/mingos-install") }
func (w *world) manifestPath() string  { return filepath.Join(w.dataDir(), "components/install.json") }
func (w *world) receiptPath() string   { return filepath.Join(w.dataDir(), "install/receipt.json") }
func (w *world) lockPath() string      { return filepath.Join(w.home, ".cache/mingos/install.lock") }

// furnish puts other programs' files into the home: beside where mingos goes,
// one under a name that begins with the installer's temporary one; shell
// start-up files; another component; something beside the lock.
func (w *world) furnish() {
	w.t.Helper()
	for path, content := range map[string]string{
		".local/bin/agy":                    "#!/bin/sh\n",
		".local/bin/.mingos.installing.agy": "not the installer's\n",
		".zshrc":                            "export PATH=\"$HOME/bin:$PATH\"\n",
		".profile":                          "export PATH=\"$HOME/bin:$PATH\"\n",
		".local/share/otherapp/data.txt":    "another program's\n",
		".local/share/mingos/components/other.json": `{"min_reader_version": 1, "min_writer_version": 1, "program": "/bin/echo", "words": [{"name": "other", "description": "another component"}]}`,
		".cache/mingos/other":                       "another component's\n",
	} {
		w.writeFile(filepath.Join(w.home, path), []byte(content), 0o755)
	}
	if err := os.Symlink("/bin/echo", filepath.Join(w.bin(), "echo-link")); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) writeFile(p string, content []byte, mode fs.FileMode) {
	w.t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), writeFile(p, content, mode)); err != nil {
		w.t.Fatal(err)
	}
}

// writeFile is os.WriteFile while no process is started: one forked with
// the file open for writing holds it open until its own exec, and Linux
// refuses to start a program that anyone has open for writing — the tests
// here run in parallel, and write programs they then start.
func writeFile(p string, data []byte, mode fs.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(p, data, mode)
}

// copyRelease copies a release into a directory of its own.
func (w *world) copyRelease(r release) string {
	w.t.Helper()
	dir := w.t.TempDir()
	for name, data := range r.files {
		w.writeFile(filepath.Join(dir, name), data, 0o755)
	}
	return dir
}

// env is the environment of a program under test: PATH with ~/.local/bin on
// it, HOME and TMPDIR of this world, and extra.
func (w *world) env(extra ...string) []string {
	return w.withPath(w.bin()+":/usr/bin:/bin", extra...)
}

func (w *world) withPath(path string, extra ...string) []string {
	return append([]string{"PATH=" + path, "HOME=" + w.home, "TMPDIR=" + w.tmp}, extra...)
}

type result struct {
	stdout, stderr []byte
	code           int
	args           []string
}

func (w *world) run(bin string, env []string, args ...string) result {
	w.t.Helper()
	return w.feed(nil, bin, env, args...)
}

// feed runs a program with stdin; at a minute it and all it started are
// killed, and the test fails.
func (w *world) feed(stdin io.Reader, bin string, env []string, args ...string) result {
	w.t.Helper()
	var out, errs bytes.Buffer
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = w.cwd, env, stdin, &out, &errs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 5 * time.Second // for what it leaves behind, which may hold its output
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	late := time.AfterFunc(time.Minute, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	err := cmd.Wait()
	if !late.Stop() {
		w.t.Fatalf("%q did not end within a minute\nstdout: %s\nstderr: %s", args, out.Bytes(), errs.Bytes())
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		w.t.Fatalf("%q: %v", args, err)
	}
	return result{out.Bytes(), errs.Bytes(), cmd.ProcessState.ExitCode(), args}
}

// installerIn is the installer of the release in dir.
func installerIn(dir string) string { return filepath.Join(dir, relName(installerProg)) }

// says is the one JSON object r is, exited with code; program is who says it.
func (r result) says(t *testing.T, code int, program string) map[string]json.RawMessage {
	t.Helper()
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(r.stdout, &obj); err != nil || bytes.Count(r.stdout, []byte("\n")) != 1 || len(r.stderr) > 0 {
		t.Fatalf("%q did not say one JSON object on one line and nothing else (exit %d, %v)\nstdout: %s\nstderr: %s", r.args, r.code, err, r.stdout, r.stderr)
	}
	if r.code != code || str(t, obj, "program") != program {
		t.Fatalf("%q exited %d; want %d and %s's own answer\n%s", r.args, r.code, code, program, r.stdout)
	}
	return obj
}

func (r result) outcome(t *testing.T, want string) map[string]json.RawMessage {
	t.Helper()
	obj := r.says(t, 0, installerProg)
	if got := str(t, obj, "outcome"); got != want {
		t.Errorf("%q: outcome %q; want %q", r.args, got, want)
	}
	return obj
}

func str(t *testing.T, obj map[string]json.RawMessage, key string) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(obj[key], &s); err != nil {
		t.Errorf("%q of %s: %v", key, obj, err)
	}
	return s
}

// commit is the commit the installed root says it was built from.
func (w *world) commit() string {
	w.t.Helper()
	return str(w.t, w.run(w.rootPath(), w.env(), "--version").says(w.t, 0, rootProg), "commit")
}

// hasVersion checks the installed programs are rel's and run, and the record
// says so, with nothing in flight.
func (w *world) hasVersion(rel release) {
	w.t.Helper()
	for path, program := range map[string]string{w.rootPath(): rootProg, w.installerPath(): installerProg} {
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, rel.files[relName(program)]) {
			w.t.Errorf("%s is not that of commit %s (%v)", path, rel.commit, err)
		}
		if c := str(w.t, w.run(path, w.env(), "--version").says(w.t, 0, program), "commit"); c != rel.commit {
			w.t.Errorf("%s --version says commit %q; want %q", path, c, rel.commit)
		}
	}
	var record struct{ Commit, Pending any }
	data, err := os.ReadFile(w.receiptPath())
	if err != nil || json.Unmarshal(data, &record) != nil || record.Commit != rel.commit || record.Pending != nil {
		w.t.Errorf("the record %s (%v); want commit %s and nothing in flight", data, err, rel.commit)
	}
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// snapshot is every entry below the directories: its kind, permissions and
// identity, a link's target, a file's time and content, a directory's time —
// a file written there and removed again shows in it.
func snapshot(dirs ...string) map[string]string {
	s := map[string]string{}
	for _, dir := range dirs {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			info, lerr := os.Lstat(p)
			if err := errors.Join(err, lerr); err != nil {
				s[p] = err.Error()
				return nil
			}
			target, _ := os.Readlink(p)
			data, _ := os.ReadFile(p)
			s[p] = fmt.Sprintf("%s %d %q %s %s", info.Mode(), info.Sys().(*syscall.Stat_t).Ino, target, info.ModTime(), sha(data))
			return nil
		})
	}
	return s
}

// strict is every directory a program under test is told of.
func (w *world) strict() map[string]string { return snapshot(w.home, w.tmp, w.cwd) }

// timeless is a snapshot with no directory's time: what is put into it and
// taken away again moves it.
func timeless(s map[string]string) map[string]string {
	out := map[string]string{}
	for p, v := range s {
		if v[0] == 'd' {
			v = strings.Join(strings.Fields(v)[:2], " ")
		}
		out[p] = v
	}
	return out
}

// asBefore checks that after an uninstall the home is as it was.
func (w *world) asBefore(before map[string]string) {
	w.t.Helper()
	w.same(timeless(before), timeless(snapshot(w.home)), "after the uninstall the home differs from before the install")
}

func diff(before, after map[string]string) []string {
	var out []string
	for p, v := range before {
		if a, there := after[p]; !there {
			out = append(out, "removed "+p)
		} else if a != v {
			out = append(out, "changed "+p+": "+v+" => "+a)
		}
	}
	for p := range after {
		if _, was := before[p]; !was {
			out = append(out, "added "+p)
		}
	}
	slices.Sort(out)
	return out
}

func (w *world) same(before, after map[string]string, what string) {
	w.t.Helper()
	if d := diff(before, after); len(d) > 0 {
		w.t.Errorf("%s:\n  %s", what, strings.Join(d, "\n  "))
	}
}
