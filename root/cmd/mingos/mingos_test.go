//go:build unix

package main

// The root as a program: what it hands a component, what it exits with and
// what it answers itself. Which command lines are wrong is tested in
// internal/command; which manifests are, in contract and internal/registry.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) {
	code := testseal.Run(m, testseal.Seal)
	_ = os.RemoveAll(built)
	os.Exit(code)
}

var built string // the directory the root is built in; "" before it is

// mingos is the root, built once.
var mingos = sync.OnceValue(func() string {
	var err error
	if built, err = os.MkdirTemp("", "mingos-root-"); err != nil {
		panic(err)
	}
	path := filepath.Join(built, "mingos")
	if out, err := goTool(built, "build", "-o", path, ".").CombinedOutput(); err != nil {
		panic(fmt.Sprintf("building the root: %v\n%s", err, out))
	}
	return path
})

// goTool is go on this package. Its module cache is named, below dir: go
// has no home to look for it in.
func goTool(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOMODCACHE="+filepath.Join(dir, "mod"), "GOFLAGS=-buildvcs=false", "GOTOOLCHAIN=local")
	return cmd
}

// world is a home the root runs in and a component to forward to.
type world struct {
	*testing.T
	home, component, log string
}

// newWorld makes one. The component writes its process id and its arguments,
// each ended by a zero byte, to the end of log, says "component" and exits
// with $EXIT.
func newWorld(t *testing.T) world {
	dir := t.TempDir()
	w := world{t, filepath.Join(dir, "home"), filepath.Join(dir, "component"), filepath.Join(dir, "log")}
	w.write(w.component, `#!/bin/sh
{ echo $$; for a; do printf '%s\0' "$a"; done; } >>"$LOG"
echo component
exit "$EXIT"
`, 0o755)
	return w
}

func (w world) write(path, content string, mode os.FileMode) {
	w.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		w.Fatal(err)
	}
}

func (w world) components() string { return filepath.Join(w.home, ".local/share/mingos/components") }

// claim registers component for the words, program starting it.
func (w world) claim(component, program string, words ...string) {
	w.Helper()
	m := contract.Manifest{MinReaderVersion: 1, MinWriterVersion: 1, Program: program}
	for _, word := range words {
		m.Words = append(m.Words, contract.Word{Name: word, Description: "does " + word})
	}
	data, err := json.Marshal(m)
	if err != nil {
		w.Fatal(err)
	}
	w.write(filepath.Join(w.components(), component+".json"), string(data), 0o644)
}

// command is the root in this world, the environment going on with env.
func (w world) command(args []string, env ...string) *exec.Cmd {
	cmd := exec.Command(mingos(), args...)
	cmd.Dir = w.TempDir()
	cmd.Env = append([]string{"PATH=/usr/bin:/bin", "HOME=" + w.home, "LOG=" + w.log, "EXIT=0"}, env...)
	return cmd
}

// run runs cmd, for at most a minute, and returns what it wrote to stdout;
// nothing may come on stderr.
func (w world) run(cmd *exec.Cmd) string {
	w.Helper()
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Start(); err != nil {
		w.Fatal(err)
	}
	defer time.AfterFunc(time.Minute, func() { _ = cmd.Process.Kill() }).Stop()
	_ = cmd.Wait() // its callers look at how it ended
	if errs.Len() > 0 {
		w.Errorf("stderr %q", errs.Bytes())
	}
	return out.String()
}

// started is the component's log, "" when it never ran.
func (w world) started() string {
	data, _ := os.ReadFile(w.log)
	return string(data)
}

// Intent 测什么「`mingos <假词>` 转给它、退出码原样带回」:「假组件以 0、1、7 退出时根各原样退；参数与 `--` 之后的原样
// 转交」「转交时 Mac 与 Linux 原地替换进程」; plan「`mingos --help <词>`、`mingos --version <词>` 等同于把选项放
// 到词后面」. Oracle: what the component itself noted — the process id of the
// root the test started, and its arguments, the word first — and its own
// output, to which the root adds nothing.
func TestAWordBecomesItsComponent(t *testing.T) {
	for _, r := range []struct {
		name       string
		args, want []string
		exit       int
	}{
		{"alone", []string{"fake"}, []string{"fake"}, 0},
		{"exit 1", []string{"fake", "a"}, []string{"fake", "a"}, 1},
		{"arguments as they are", []string{"fake", "", "two words", "line\nbreak", "-x", "--", "--help"}, []string{"fake", "", "two words", "line\nbreak", "-x", "--", "--help"}, 7},
		{"after --", []string{"--", "fake", "--help"}, []string{"fake", "--help"}, 0},
		{"--help before the word", []string{"--help", "fake"}, []string{"fake", "--help"}, 0},
		{"--version before the word", []string{"--version", "fake"}, []string{"fake", "--version"}, 0},
	} {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t)
			w.claim("one", w.component, "fake")
			cmd := w.command(r.args, fmt.Sprintf("EXIT=%d", r.exit))
			out := w.run(cmd)
			if code := cmd.ProcessState.ExitCode(); code != r.exit || out != "component\n" {
				t.Errorf("exit %d, stdout %q; want %d and the component's own line", code, out, r.exit)
			}
			if got, want := w.started(), fmt.Sprintf("%d\n%s\x00", cmd.Process.Pid, strings.Join(r.want, "\x00")); got != want {
				t.Errorf("the component noted %q; want %q", got, want)
			}
		})
	}
}

// 开发标准 2.3「能做进程替换的根做进程替换」: what the root changed for itself does not
// reach the component. Oracle: a program that writes for ever ends by SIGPIPE
// once its reader is gone, as when it is started directly.
func TestAComponentKeepsTheDefaultBrokenPipeHandling(t *testing.T) {
	w := newWorld(t)
	w.claim("one", "/usr/bin/yes", "yes")
	cmd := w.command([]string{"yes"})
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer time.AfterFunc(time.Minute, func() { _ = cmd.Process.Kill() }).Stop()
	if _, err := out.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	_ = out.Close()
	_ = cmd.Wait()
	if s := cmd.ProcessState.Sys().(syscall.WaitStatus); !s.Signaled() || s.Signal() != syscall.SIGPIPE {
		t.Errorf("yes ended with %v; want SIGPIPE", cmd.ProcessState)
	}
}

// Intent 测什么「认领了却起不来」「两张清单抢同一个词」「清单坏了只隔离那一张」, plan 「五」第 1 样: a word that cannot be
// forwarded. Oracle: the exit code and the error's code written out by hand —
// 2 only when every manifest was read and none claims the word — and no
// component started.
func TestAWordThatCannotBeForwardedSaysWhy(t *testing.T) {
	for _, r := range []struct {
		name, code string
		exit       int
		world      func(w world)
		env        string
	}{
		{"claimed by none", "word_not_found", 2, func(w world) { w.claim("one", w.component, "other") }, ""},
		{"claimed by none, a manifest broken", "word_not_found", 3, func(w world) {
			w.claim("one", w.component, "other")
			w.write(filepath.Join(w.components(), "cut.json"), `{"min_reader_version": 1, "prog`, 0o644)
		}, ""},
		{"claimed by two", "word_conflict", 3, func(w world) {
			w.claim("one", w.component, "word")
			w.claim("two", w.component, "word")
		}, ""},
		{"its program not there", "component_start_failed", 3, func(w world) { w.claim("one", w.component+"-gone", "word") }, ""},
		{"no home", "components_dir_unreadable", 3, func(w world) { w.claim("one", w.component, "word") }, "HOME="},
		{"the components directory a file", "components_dir_unreadable", 3, func(w world) { w.write(w.components(), "", 0o644) }, ""},
	} {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t)
			r.world(w)
			cmd := w.command([]string{"word"}, r.env)
			var e struct{ Type, Code, Program string }
			if out := w.run(cmd); json.Unmarshal([]byte(out), &e) != nil || e.Type != "error" || e.Code != r.code || e.Program != "mingos" {
				t.Errorf("%s; want the root's error %s", out, r.code)
			}
			if code := cmd.ProcessState.ExitCode(); code != r.exit {
				t.Errorf("exit %d; want %d", code, r.exit)
			}
			if s := w.started(); s != "" {
				t.Errorf("a component started: %q", s)
			}
		})
	}
}

// Intent 测什么「转圈的，到第 8 层拦下」. Oracle: a component that starts the root
// again with its own word notes seven starts; the eighth is refused.
func TestALoopBackToTheRootEndsAtTheEighthForward(t *testing.T) {
	w := newWorld(t)
	w.write(w.component, "#!/bin/sh\necho start >>\"$LOG\"\nexec '"+mingos()+"' \"$@\"\n", 0o755)
	w.claim("one", w.component, "again")
	cmd := w.command([]string{"again"})
	if out := w.run(cmd); cmd.ProcessState.ExitCode() != 3 || !strings.Contains(out, `"dispatch_depth_exceeded"`) {
		t.Errorf("exit %d, %s; want 3 and dispatch_depth_exceeded", cmd.ProcessState.ExitCode(), out)
	}
	if n := strings.Count(w.started(), "start"); n != 7 {
		t.Errorf("the component started %d times; want 7", n)
	}
}

// Intent 测什么「`mingos --help` 列出装了哪些词」「清单坏了只隔离那一张」「两张清单抢同一个词」. Oracle: the manifests
// written here; no component started.
func TestHelpListsTheWordsAndWhatIsWrong(t *testing.T) {
	w := newWorld(t)
	w.claim("one", w.component, "x", "both")
	w.claim("two", w.component, "y", "both")
	w.write(filepath.Join(w.components(), "cut.json"), `{"min_reader_version": 1, "prog`, 0o644)
	type help struct {
		Program   string
		Words     []struct{ Name, Description, Component string }
		Broken    []struct{ File, Problem string }
		Conflicts []struct {
			Word       string
			Components []string
		}
	}
	var got, want help
	cmd := w.command([]string{"--help"})
	if out := w.run(cmd); json.Unmarshal([]byte(out), &got) != nil || !cmd.ProcessState.Success() {
		t.Fatalf("%v: %s", cmd.ProcessState, out)
	}
	if err := json.Unmarshal([]byte(`{"program": "mingos",
		"words": [{"name": "x", "description": "does x", "component": "one"}, {"name": "y", "description": "does y", "component": "two"}],
		"broken": [{"file": "cut.json", "problem": "unparsable"}],
		"conflicts": [{"word": "both", "components": ["one", "two"]}]}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("help says %+v; want %+v", got, want)
	}
	if s := w.started(); s != "" {
		t.Errorf("a component started: %q", s)
	}
}

// 测试标准 4.3, 开发标准 on a program started all the time: every word typed goes
// through the root, which is quick while it links little. Oracle: at most
// 100 packages, itself among them, as go list counts them for this system;
// the merge queue counts on each.
func TestTheRootLinksAtMostAHundredPackages(t *testing.T) {
	out, err := goTool(t.TempDir(), "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(out, []byte("\n")); n < 2 || n > 100 {
		t.Errorf("the root links %d packages; want at most 100", n)
	}
}
