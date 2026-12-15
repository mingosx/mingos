//go:build unix

package main

import (
	"os"
	"strings"
	"testing"
)

// unquoted is a hint with its quotes taken out, so a quoted path or word
// reads like a bare one.
func unquoted(h string) string { return strings.NewReplacer("'", "", `"`, "", "`", "").Replace(h) }

// [裁] (测试员交回③; code review r3 低2): 开发标准「3.4」— a usage error's
// hint is a help command that runs where it is read. The installer is not
// on PATH (怎么做「安装程序…不上 PATH」), so a bare `mingos-install --help` runs
// nowhere. Oracle, for each word and for no word: forwarded by the root,
// `mingos <word> --bogus` hints `mingos <word> --help`, and that command
// exits 0; started directly — the release directory's installer, and the
// installed one with the release directory deleted (the program an
// uninstall's hint may send the caller to) — `<program> [<word>] --bogus`
// hints `<path> [<word>] --help` where path is an absolute path of the very
// program started (the same file), and that command, run with the path the
// hint gives, exits 0. Quotes around the path or the words are left open.
//
//mingos:tier 2
func TestAUsageErrorHintsAHelpCommandThatRunsWhereItIsRead(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	src := copyRelease(t, rel)
	w.firstInstall(src)

	for _, word := range []string{"install", "uninstall"} {
		t.Run("forwarded by the root, "+word, func(t *testing.T) {
			w := w.with(t)
			h := unquoted(str(t, w.rootRun(w.env(), word, "--bogus").errorObject(t, "usage"), "hint"))
			if want := "mingos " + word + " --help"; !strings.Contains(h, want) {
				t.Errorf("hint %q; want `%s`, the help reached through the root", h, want)
			}
			if r := w.rootRun(w.env(), word, "--help"); r.code != 0 {
				t.Errorf("control: mingos %s --help exited %d", word, r.code)
			}
		})
	}
	direct := func(t *testing.T, w *world, program string, word []string) {
		t.Helper()
		h := unquoted(str(t, w.run(program, w.env(), append(word, "--bogus")...).errorObject(t, "usage"), "hint"))
		want, err := os.Stat(program)
		if err != nil {
			t.Fatal(err)
		}
		var named string
		for _, p := range absolutePaths(h, w.home) {
			if fi, err := os.Stat(p); err == nil && os.SameFile(fi, want) {
				named = p
			}
		}
		tail := strings.Join(append(word, "--help"), " ")
		switch {
		case named == "":
			t.Errorf("hint %q names no absolute path of the program started (%s)", h, program)
		case !strings.Contains(h, named+" "+tail):
			t.Errorf("hint %q; want %s %s", h, named, tail)
		default:
			if r := w.run(named, w.env(), append(word, "--help")...); r.code != 0 {
				t.Errorf("%s %s, as the hint gives it, exited %d", named, tail, r.code)
			}
		}
	}
	for _, word := range [][]string{{"install"}, {"uninstall"}, nil} {
		t.Run("the release directory's installer, "+strings.Join(append([]string{"word"}, word...), " "), func(t *testing.T) {
			direct(t, w.with(t), installerIn(src), word)
		})
	}
	t.Run("the installed installer, the release directory gone", func(t *testing.T) {
		w := w.with(t)
		if err := os.RemoveAll(src); err != nil {
			t.Fatal(err)
		}
		for _, word := range [][]string{{"install"}, {"uninstall"}} {
			direct(t, w, w.installerPath(), word)
		}
	})
}
