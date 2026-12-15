//go:build unix

package main

import (
	"os"
	"strings"
	"testing"
)

// shellWords splits a hint the way a shell splits a command line: blanks
// separate words outside quotes, single and double quotes group and are
// dropped, a backslash takes the next character; backticks separate words.
// The punctuation prose puts around a command — ( ) , . ; : — is trimmed
// off each word's ends.
func shellWords(s string) []string {
	var words []string
	var cur strings.Builder
	in, quote := false, rune(0)
	flush := func() {
		if in {
			words = append(words, strings.Trim(cur.String(), "(),.;:"))
		}
		cur.Reset()
		in = false
	}
	escaped := false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '\\':
			escaped, in = true, true
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '`':
			flush()
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	flush()
	return words
}

// helpCommand finds in a hint a command `<program> [install|uninstall]
// --help` whose program word is accepted by isProgram — with the word
// required when needWord is set — and returns its words.
func helpCommand(hint string, isProgram func(string) bool, needWord bool) []string {
	ws := shellWords(hint)
	for i, w := range ws {
		if !isProgram(w) {
			continue
		}
		rest := ws[i+1:]
		if len(rest) > 1 && (rest[0] == "install" || rest[0] == "uninstall") && rest[1] == "--help" {
			return ws[i : i+3]
		}
		if !needWord && len(rest) > 0 && rest[0] == "--help" {
			return ws[i : i+2]
		}
	}
	return nil
}

// [裁] (测试员交回③; code review r3 低2): 开发标准「3.4」— a usage error's
// hint is a help command that runs where it is read. The installer is not
// on PATH (怎么做「安装程序…不上 PATH」), so a bare `mingos-install --help` runs
// nowhere. Oracle, for each word and for no word: forwarded by the root,
// `mingos <word> --bogus` hints, as words a shell would split, `mingos
// install|uninstall --help` — the installer's help reached through the
// root (`mingos --help` alone is the root's own document); started
// directly — the release directory's installer, and the installed one with
// the release directory deleted (the program an uninstall's hint may send
// the caller to) — `<program> [<word>] --bogus` hints `<path>
// [install|uninstall] --help` where path is an absolute path of the very
// program started (the same file). Either way that command, run as those
// words, exits 0. Which of the words the hint names is left open: their
// help is one document.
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
			h := str(t, w.rootRun(w.env(), word, "--bogus").errorObject(t, "usage"), "hint")
			cmd := helpCommand(h, func(s string) bool { return s == "mingos" }, true)
			if cmd == nil {
				t.Fatalf("hint %q holds no `mingos install|uninstall --help` command", h)
			}
			if r := w.rootRun(w.env(), cmd[1:]...); r.code != 0 { // mingos is on this PATH: the installed root
				t.Errorf("%q, as the hint gives it, exited %d", cmd, r.code)
			}
		})
	}
	direct := func(t *testing.T, w *world, program string, word []string) {
		t.Helper()
		h := str(t, w.run(program, w.env(), append(word, "--bogus")...).errorObject(t, "usage"), "hint")
		want, err := os.Stat(program)
		if err != nil {
			t.Fatal(err)
		}
		cmd := helpCommand(h, func(s string) bool {
			fi, err := os.Stat(s)
			return strings.HasPrefix(s, "/") && err == nil && os.SameFile(fi, want)
		}, false)
		if cmd == nil {
			t.Fatalf("hint %q holds no `<absolute path of %s> [install|uninstall] --help` command", h, program)
		}
		if r := w.run(cmd[0], w.env(), cmd[1:]...); r.code != 0 {
			t.Errorf("%q, as the hint gives it, exited %d", cmd, r.code)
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
