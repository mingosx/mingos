//go:build unix

package main

// The panel in the system's own pseudo-terminal (script), installed from a
// release as a user has it: a bare mingos opens it, and enter hands the terminal
// over. The AI tool, the user's check before it and the curl that stands for the
// page of the releases are small scripts.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// claude stands before codex among the tools: started, it was not the one chosen.
const claude = `#!/bin/sh
echo 'claude was started' | tee -a "$LOG"
`

// codex notes where it is and how the terminal is, reads a line, then waits to
// be interrupted. Not a shell script: a shell sets PWD right by itself.
const codex = `#!/usr/bin/perl
use strict;
use warnings;
use Cwd;
$| = 1;
sub note { open(my $log, '>>', $ENV{LOG}) or die "log: $!"; print $log @_; close $log }
chomp(my $modes = qx(stty -g));
# macOS sets PENDIN by itself when a terminal leaves raw mode: nobody's doing.
$modes =~ s/(?<=lflag=)([0-9a-f]+)/sprintf('%x', hex($1) & ~0x20000000)/e;
note("tool PWD=$ENV{PWD}\n", "tool cwd=", getcwd(), "\n", "tool modes=$modes\n");
print "TOOL-UP\n";
alarm 10; # started when it was not to, it ends and shows in the log
chomp(my $line = <STDIN>);
note("tool read=$line\n");
print "TOOL-READ\n";
sleep 3;
print "TOOL-NOT-INTERRUPTED\n";
`

// start opens the terminal: it gives it a size, notes its modes and types a bare
// mingos at home.
const start = `#!/bin/sh
stty rows 40 cols 200 && stty -g >"$BEFORE" && cd "$HOME" && exec "$HOME/.local/bin/mingos"
`

// curl gives the files of the release in $RELEASE. While $OFFLINE is there it
// gives nothing at all, and the line it is piped into still exits 0.
const curl = `#!/bin/sh
out= url=
while [ $# -gt 0 ]; do
	case $1 in
	-o) out=$2; shift 2 ;;
	-*) shift ;;
	*) url=$1; shift ;;
	esac
done
if [ -e "$OFFLINE" ]; then echo NET-DOWN >&2; exit 22; fi
case $url in
https://github.com/mingosx/mingos/releases/latest/download/*) file=$RELEASE/${url##*/} ;;
*) echo "not a file of the release: $url" >&2; exit 22 ;;
esac
if [ -n "$out" ]; then cp "$file" "$out"; else cat "$file"; fi
`

// terminal is one run of start: what is typed goes to in, what the screen gets
// comes in chunks and is kept in seen.
type terminal struct {
	t      *testing.T
	cmd    *exec.Cmd
	in     io.Writer
	chunks chan []byte
	seen   []byte
}

// open runs the script in a pseudo-terminal; at a minute it and all it started
// are killed.
func open(t *testing.T, script string, env []string) *terminal {
	t.Helper()
	args := []string{"-q", "/dev/null", "/bin/sh", script}
	if runtime.GOOS == "linux" {
		// exec: a shell left between would die of ctrl+c and take the panel along.
		args = []string{"-qec", "exec /bin/sh '" + script + "'", "/dev/null"}
	}
	cmd := exec.Command("/usr/bin/script", args...)
	cmd.Env, cmd.WaitDelay = env, 5*time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	kill := func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	late := time.AfterFunc(time.Minute, kill)
	t.Cleanup(func() {
		late.Stop()
		if cmd.ProcessState == nil {
			kill()
			_ = cmd.Wait()
		}
	})
	chunks := make(chan []byte, 1000)
	go func() {
		defer close(chunks)
		for {
			chunk := make([]byte, 4096)
			n, err := out.Read(chunk)
			if n > 0 {
				chunks <- chunk[:n]
			}
			if err != nil {
				return
			}
		}
	}()
	return &terminal{t: t, cmd: cmd, in: in, chunks: chunks}
}

// wait reads until the screen has had word or, with "", until the command ends.
func (tm *terminal) wait(word string) {
	tm.t.Helper()
	deadline := time.After(20 * time.Second)
	for word == "" || !bytes.Contains(tm.seen, []byte(word)) {
		select {
		case chunk, more := <-tm.chunks:
			if !more {
				if word != "" {
					tm.t.Fatalf("ended without %q:\n%s", word, ansi.Strip(string(tm.seen)))
				}
				_ = tm.cmd.Wait() // how it ended is judged by what it left
				return
			}
			tm.seen = append(tm.seen, chunk...)
		case <-deadline:
			tm.t.Fatalf("no %q, and not ended, within 20 seconds:\n%s", word, ansi.Strip(string(tm.seen)))
		}
	}
}

func (tm *terminal) send(keys string) {
	tm.t.Helper()
	if _, err := io.WriteString(tm.in, keys); err != nil {
		tm.t.Fatal(err)
	}
}

// succeed runs a program that sets the test up.
func succeed(t *testing.T, env []string, program string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env, cmd.WaitDelay = env, 5*time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %q: %v\n%s", program, args, err, out)
	}
}

// read is what file holds, "" when nothing wrote it.
func read(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, file, content string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// system ends the name of each program in a release.
const system = "_" + runtime.GOOS + "_" + runtime.GOARCH

// sum writes the SHA256SUMS of the programs in release.
func sum(t *testing.T, release string) {
	t.Helper()
	programs, err := filepath.Glob(filepath.Join(release, "*"+system))
	if err != nil {
		t.Fatal(err)
	}
	sums := ""
	for _, p := range programs {
		sums += fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(read(t, p))), filepath.Base(p))
	}
	write(t, filepath.Join(release, "SHA256SUMS"), sums)
}

// installed is a temporary home with mingos installed from a release of four
// programs, and two spaces in it, willow and harbor. tools is first on the PATH
// of env.
func installed(t *testing.T) (home, release, tools string, env []string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	release, tools = t.TempDir(), t.TempDir()

	programs := []string{"root/cmd/mingos", "components/install/cmd/mingos-install", "components/space/cmd/mingos-space", "components/panel/cmd/mingos-panel"}
	build := []string{"build", "-buildvcs=false", "-o", release + "/"}
	for _, p := range programs {
		build = append(build, "github.com/mingosx/mingos/"+p)
	}
	succeed(t, append(os.Environ(), "GOTOOLCHAIN=local"), "go", build...)
	for _, p := range programs {
		built := filepath.Join(release, path.Base(p))
		if err := os.Rename(built, built+system); err != nil {
			t.Fatal(err)
		}
	}
	sum(t, release)

	env = []string{"HOME=" + home, "PWD=" + home, "PATH=" + tools + ":/usr/bin:/bin", "SHELL=/bin/sh", "TERM=xterm"}
	succeed(t, env, filepath.Join(release, "mingos-install"+system), "install", "--from", release, "--components", "space,panel")
	for _, dir := range []string{filepath.Join(home, "willow"), filepath.Join(home, "harbor")} {
		succeed(t, env, filepath.Join(home, ".local/bin/mingos"), "space", "new", "--path", dir, "--language", "en")
	}
	return home, release, tools, env
}

// The user types mingos, picks a space and a tool, presses enter and types: it
// must be that tool in that space, on the terminal as he had it, and ctrl+c must
// still stop it. His check before it has the last word.
func TestEnterInThePanelHandsTheTerminalToTheTool(t *testing.T) {
	home, _, tools, env := installed(t)
	space := filepath.Join(home, "harbor")

	script, check := filepath.Join(tools, "start"), filepath.Join(tools, "check")
	write(t, script, start)
	write(t, filepath.Join(tools, "claude"), claude)
	write(t, filepath.Join(tools, "codex"), codex)
	settings, err := json.Marshal(map[string]any{"language": "en", "before_start": map[string][]string{"codex": {check, "two words"}}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".mingos/settings.json"), string(settings))

	// enter opens the panel with checking as the check, moves to the second space
	// and the second tool, and presses enter. What the panel remembers of the run
	// before is removed, so that every run has to choose.
	enter := func(t *testing.T, checking string) (tm *terminal, log, before string) {
		t.Helper()
		write(t, check, checking)
		if err := os.RemoveAll(filepath.Join(home, ".mingos/panel")); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		log, before = filepath.Join(dir, "log"), filepath.Join(dir, "before")
		tm = open(t, script, append(env, "LOG="+log, "BEFORE="+before))
		tm.wait("harbor")
		tm.send("\x1b[B\x1b[C\r") // down, right, enter
		return tm, log, before
	}

	t.Run("the tool takes over", func(t *testing.T) {
		tm, log, before := enter(t, "#!/bin/sh\nfor a; do echo \"check arg=$a\"; done >>\"$LOG\"\n")
		tm.wait("TOOL-UP")
		tm.send("hello\r")
		tm.wait("TOOL-READ")
		tm.send("\x03")
		tm.wait("")
		want := "check arg=two words\ntool PWD=" + space + "\ntool cwd=" + space + "\ntool modes=" + read(t, before) + "tool read=hello\n"
		if got := read(t, log); got != want {
			t.Errorf("noted:\n%swant:\n%s", got, want)
		}
		if bytes.Contains(tm.seen, []byte("TOOL-NOT-INTERRUPTED")) {
			t.Error("ctrl+c does not stop the tool: it has inherited the signal ignored")
		}
	})
	t.Run("the check says no", func(t *testing.T) {
		tm, log, _ := enter(t, "#!/bin/sh\necho CHECK-SAYS-NO\nexit 3\n")
		tm.wait("")
		if got := read(t, log); got != "" || !bytes.Contains(tm.seen, []byte("CHECK-SAYS-NO")) {
			t.Errorf("noted %q, on the screen:\n%s\nwant no tool, and the check's words left there", got, ansi.Strip(string(tm.seen)))
		}
	})
	// A check may catch the signal and still answer 0. The panel must outlive it,
	// or the check is cut off in the middle.
	t.Run("ctrl+c during a check that then says yes", func(t *testing.T) {
		tm, log, _ := enter(t, `#!/bin/sh
trap 'sleep 1; echo cleaned up >>"$LOG"; exit 0' INT
echo CHECK-WAITING
for i in 1 2 3 4 5 6 7 8 9; do sleep 1; done
exit 4
`)
		tm.wait("CHECK-WAITING")
		tm.send("\x03")
		tm.wait("")
		if got := read(t, log); got != "cleaned up\n" {
			t.Errorf("noted %q; want the check to finish, and no tool", got)
		}
	})
}

// A download that broke off must leave him knowing that nothing was installed,
// with a line to type; installed, what opens must be the panel just put in, not
// the one that was running.
func TestInstallingSpacesFromThePanelOpensTheNewPanel(t *testing.T) {
	home, release, tools, env := installed(t)
	succeed(t, env, filepath.Join(home, ".local/bin/mingos"), "uninstall", "--components", "space")
	write(t, filepath.Join(home, ".mingos/settings.json"), `{"language":"zh"}`)

	// The release now on the page: these programs and the install script, the
	// panel behind a script that notes how it is started.
	panel, behind := filepath.Join(release, "mingos-panel"+system), filepath.Join(tools, "panel")
	if err := os.Rename(panel, behind); err != nil {
		t.Fatal(err)
	}
	write(t, panel, "#!/bin/sh\necho \"$*\" >>\"$LOG\"\nexec '"+behind+"' \"$@\"\n")
	write(t, filepath.Join(release, "install.sh"), read(t, "../../../../install.sh"))
	sum(t, release)

	script, log, offline := filepath.Join(tools, "start"), filepath.Join(tools, "log"), filepath.Join(tools, "offline")
	write(t, script, start)
	write(t, filepath.Join(tools, "curl"), curl)
	write(t, offline, "")
	env = append(env, "LOG="+log, "BEFORE="+filepath.Join(tools, "before"), "RELEASE="+release, "OFFLINE="+offline, "TMPDIR="+t.TempDir())
	for _, proxy := range []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		env = append(env, proxy+"=http://127.0.0.1:9") // past the curl above, nothing gets out
	}

	// install opens the panel, which without spaces is on its components, and
	// presses space; what the screen had till then is forgotten.
	install := func() *terminal {
		t.Helper()
		tm := open(t, script, env)
		tm.wait("安装组件")
		tm.seen = nil
		tm.send(" ")
		return tm
	}
	started := func() bool { return strings.Contains("\n"+read(t, log), "\npanel\n") }

	tm := install()
	tm.wait("")
	said := ansi.Strip(string(tm.seen))
	for _, want := range []string{"NET-DOWN", "✗", "curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/install.sh | sh -s -- install space"} {
		if !strings.Contains(said, want) {
			t.Errorf("no %q on the screen:\n%s", want, said)
		}
	}
	if started() {
		t.Errorf("a panel was started after the download broke off; noted:\n%s", read(t, log))
	}

	if err := os.Remove(offline); err != nil {
		t.Fatal(err)
	}
	tm = install()
	tm.wait("harbor")
	if !bytes.Contains(tm.seen, []byte("willow")) || !started() {
		t.Errorf("noted %q, on the screen:\n%s\nwant the panel just installed, listing willow too", read(t, log), ansi.Strip(string(tm.seen)))
	}
	tm.send("\x03")
	tm.wait("")
}
