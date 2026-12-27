//go:build unix

package main

import (
	"runtime"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
)

// Intent 2026-12-27 贴一行就真装上 他要什么「`mingos` 对坐在终端前的人说人话，看帮助、看版本、敲错了都是」; 测什么「终端 → 人话、最
// 后一行是结局，敲错词也是」. Oracle: both programs on the system's own pseudo-terminal
// (script), in one home: by hand per call, the exit code, how the last line
// begins and what else is there; never JSON, never a colour; the bare root
// says what --help says. Into a pipe: every other test here.
func TestAPersonAtATerminalReadsWordsAndTheOutcomeLast(t *testing.T) {
	t.Parallel()
	a := built(t, "A")
	w := newWorld(t)
	dir := w.copyRelease(a)
	installer, version := installerIn(dir), "mingos "+cli.Version+" ("+a.commit[:7]+")"
	env := w.withPath("/usr/bin:/bin", "SHELL=/bin/zsh", "TERM=xterm")
	said := map[string]string{}
	for _, r := range []struct {
		name, program string
		args          []string
		exit          int
		last          string
		holds         []string
	}{
		{"install", installer, []string{"install", "--from", dir}, 0, "✓ " + version + " is installed", []string{".zshrc", "mingos --version"}},
		{"version", w.rootPath(), []string{"--version"}, 0, version, nil},
		{"help", w.rootPath(), []string{"--help"}, 0, "", []string{"install", "uninstall", installLine}},
		{"bare", w.rootPath(), nil, 2, "", nil},
		{"a wrong word", w.rootPath(), []string{"frob"}, 2, "✗ ", []string{"fatal: ", "frob", "hint: ", "word_not_found"}},
		{"a wrong word to the installer", installer, []string{"frob"}, 2, "✗ ", []string{"fatal: ", "frob", "hint: ", "usage"}},
		{"uninstall", installer, []string{"uninstall"}, 0, "✓ ", nil},
	} {
		argv := append([]string{"-q", "/dev/null", r.program}, r.args...)
		if runtime.GOOS == "linux" {
			argv = []string{"-qec", "'" + strings.Join(append([]string{r.program}, r.args...), "' '") + "'", "/dev/null"}
		}
		res := w.run("/usr/bin/script", env, argv...)
		out := strings.TrimSpace(strings.NewReplacer("\r", "", "^D\b\b", "").Replace(string(res.stdout))) // script's own echo of the end of its input
		said[r.name] = out
		last := out[strings.LastIndex(out, "\n")+1:]
		if res.code != r.exit || !strings.HasPrefix(last, r.last) || strings.Contains(out, `{"`) || strings.Contains(out, "\x1b") {
			t.Errorf("%s: exit %d, last line %q; want %d, %q, and words without a colour:\n%s", r.name, res.code, last, r.exit, r.last, out)
		}
		for _, part := range r.holds {
			if !strings.Contains(out, part) {
				t.Errorf("%s: %q is not in\n%s", r.name, part, out)
			}
		}
	}
	if said["version"] != version || said["bare"] != said["help"] {
		t.Errorf("--version says %q, want %q alone; bare, mingos says\n%s\nand --help\n%s", said["version"], version, said["bare"], said["help"])
	}
}
