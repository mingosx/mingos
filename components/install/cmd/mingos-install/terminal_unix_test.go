//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
)

// A person at a terminal must be told how it ended, and what to do. Oracle: both
// programs with the system's own pseudo-terminal (script) as standard output
// alone, in one home with another program's command, a component's data and a
// manifest cut short in it, another mingos first on the PATH of the second
// install: by hand per call, the exit code, how the last line begins and what
// else is there; never JSON, never a colour; the bare root says what --help
// says. Into a pipe: every other test here.
func TestAPersonAtATerminalReadsWordsAndTheOutcomeLast(t *testing.T) {
	t.Parallel()
	a := built(t, "A")
	w := newWorld(t)
	dir := w.copyRelease(a)
	installer, version := installerIn(dir), "mingos "+cli.Version+" ("+a.commit[:7]+")"
	w.writeFile(filepath.Join(w.bin(), "agy"), []byte("#!/bin/sh\n"), 0o755)
	early, notes := filepath.Join(w.aux, "early"), filepath.Join(w.home, ".mingos/note/notes.jsonl")
	w.writeFile(filepath.Join(early, "mingos"), []byte("#!/bin/sh\n"), 0o755)
	w.writeFile(notes, []byte(`{"text":"a note"}`+"\n"), 0o600)
	w.writeFile(filepath.Join(w.home, ".mingos/bin/cut.json"), []byte("{"), 0o644)
	errs, start := filepath.Join(w.aux, "stderr"), filepath.Join(w.aux, "start")
	w.writeFile(start, []byte("#!/bin/sh\nSHELL=$AS exec \"$@\" </dev/null 2>'"+errs+"'\n"), 0o755)
	const zsh, fish, bare = "/bin/zsh", "/usr/bin/fish", "/usr/bin:/bin"
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(git, filepath.Join(w.aux, "git")); err != nil {
		t.Fatal(err)
	}
	said := map[string]string{}
	for _, r := range []struct {
		name, program string
		args          []string
		shell, path   string
		exit          int
		last          string
		warnings      int // that PATH lacks mingos, or finds another first; none that is not true
		holds         []string
	}{
		{"install for fish", installer, []string{"install", "--from", dir}, fish, bare, 0, "✓ " + version + " is installed", 1, []string{`export PATH="$PATH:$HOME/.local/bin" # mingos`}},
		{"install", installer, []string{"install", "--from", dir}, zsh, early + ":" + bare, 0, "✓ " + version + " is installed", 1, []string{".zshrc", "mingos --version", filepath.Join(early, "mingos")}},
		{"version", w.rootPath(), []string{"--version"}, zsh, bare, 0, version, 0, nil},
		{"help", w.rootPath(), []string{"--help"}, zsh, bare, 0, "", 0, []string{installLine, "cut.json"}},
		{"the installer's help", installer, []string{"uninstall", "--help"}, zsh, bare, 0, "", 0, []string{"mingos install ", "mingos uninstall"}},
		{"bare", w.rootPath(), nil, zsh, bare, 2, "", 0, nil},
		{"a wrong word", w.rootPath(), []string{"frob"}, zsh, bare, 2, "✗ ", 0, []string{"fatal: ", "frob", "hint: ", "word_not_found"}},
		{"a wrong option to the installer", installer, []string{"install", "--frob"}, zsh, bare, 2, "✗ the install did not finish", 0, []string{"fatal: ", "frob", "hint: ", "mingos install --help", "usage"}},
		{"select", installer, []string{"install", "--from", dir, "--components", "space"}, zsh, w.aux, 0, "✓ ", 0, nil},
		{"new space", filepath.Join(dir, relName("mingos-space")), []string{"space", "new"}, zsh, w.aux, 0, "✓ ", 0, []string{"commit", "history"}},
		{"uninstall", installer, []string{"uninstall"}, zsh, bare, 0, "✓ ", 0, []string{".zshrc", filepath.Join(w.home, ".mingos") + "\n"}},
	} {
		argv := append([]string{"-q", "/dev/null", start, r.program}, r.args...)
		if runtime.GOOS == "linux" {
			argv = []string{"-qec", "'" + strings.Join(argv[2:], "' '") + "'", "/dev/null"}
		}
		res := w.run("/usr/bin/script", w.withPath(r.path, "SHELL=/bin/sh", "AS="+r.shell, "TERM=xterm"), argv...) // Linux's starts SHELL
		stderr, _ := os.ReadFile(errs)
		out := strings.TrimSpace(strings.NewReplacer("\r", "", "^D\b\b", "").Replace(string(stderr) + string(res.stdout))) // script's own echo of the end of its input
		said[r.name] = out
		last := out[strings.LastIndex(out, "\n")+1:]
		if res.code != r.exit || !strings.HasPrefix(last, r.last) || strings.Contains(out, `{"`) || strings.Contains(out, "\x1b") {
			t.Errorf("%s: exit %d, last line %q; want %d, %q, and words without a colour:\n%s", r.name, res.code, last, r.exit, r.last, out)
		}
		if r.name == "select" && !strings.Contains(last, "space") {
			t.Errorf("selected component missing from last line: %s", last)
		}
		if n := strings.Count(out, "warning: "); n != r.warnings {
			t.Errorf("%s: %d warnings; want %d:\n%s", r.name, n, r.warnings, out)
		}
		for _, part := range r.holds {
			if !strings.Contains(out, part) {
				t.Errorf("%s: %q is not in\n%s", r.name, part, out)
			}
		}
	}
	if !regexp.MustCompile(`(?s)^[^\n]*\w \w+ \w.*\n *install +\w+ \w+.*\n *uninstall +\w+ \w+`).MatchString(said["help"]) {
		t.Errorf("help does not say what mingos is, then each word with what it does:\n%s", said["help"])
	}
	if said["version"] != version || said["bare"] != said["help"] {
		t.Errorf("--version says %q, want %q alone; bare, mingos says\n%s\nand --help\n%s", said["version"], version, said["bare"], said["help"])
	}
}
