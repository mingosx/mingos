//go:build unix

package main

// Where the installer sends a caller who has no release directory (intent
// 2026-12-18 他要什么「安装程序里写死的开发机路径（首装、卸载后的提示指向开发机缓存里的固定发布目录）
// 在 v0.1.0 公开前改成指向 README 那条路」; 测什么「首装失败、卸载后的提示与 `--help` 里只出现
// README 的地址，不出现缓存下的固定发布目录、不出现 `/Users/`」). The no_source hints
// are checked where install_test.go already runs those cases; --help and an
// uninstall here.

import (
	"os"
	"strings"
	"testing"
)

// fmReadme is the README's address, written out here: the way to a
// release for a machine that never had the development machine's cache.
const fmReadme = "https://github.com/mingosx/mingos#readme"

// fmPointsAtTheReadme checks text, a next step the installer gives, holds
// the README's address and not the fixed release directory below this
// world's cache base, and no /Users/ — paths below the test's own
// temporary root, which may lie anywhere, left out of that last look.
func fmPointsAtTheReadme(t *testing.T, w *world, what, text string) {
	t.Helper()
	if !strings.Contains(text, fmReadme) {
		t.Errorf("%s %q does not hold the README's address %s", what, text, fmReadme)
	}
	if fixed, ok := r4NamesFixedRelease(w, text); ok {
		t.Errorf("%s %q names the fixed release directory (%s); a customer's machine has none", what, text, fixed)
	}
	rest := strings.ReplaceAll(text, w.root, "")
	rest = strings.ReplaceAll(rest, strings.TrimPrefix(w.root, "/private"), "")
	if strings.Contains(rest, "/Users/") {
		t.Errorf("%s %q holds /Users/, a path of the development machine", what, text)
	}
}

// r3FixedReleaseSpellings are the ways a text can name the fixed release
// directory of this world, worked out from the cache base the test gave
// the installer (review r2 低6): the absolute path, the same with macOS's
// /private in front, and from the home ("~/", "$HOME/", "${HOME}/" before
// the path below the home); and its last two elements, mingos/release,
// which any other spelling of a cache base (macOS's Library/Caches, say)
// ends in.
func r3FixedReleaseSpellings(w *world) []string {
	abs := w.fixedRelease()
	below := strings.TrimPrefix(abs, w.home+"/")
	return []string{abs, "/private" + abs, "~/" + below, "$HOME/" + below, "${HOME}/" + below, "/mingos/release"}
}

// r4NamesFixedRelease says whether text names the fixed release directory
// in one of r3FixedReleaseSpellings: the spelling followed by the end of
// the text or by a character no path element goes on with (a separator,
// a space, a quote) — so the release page's address,
// github.com/mingosx/mingos/releases/…, which holds "/mingos/release"
// inside a longer element, is not taken for it (review r3 低2).
func r4NamesFixedRelease(w *world, text string) (string, bool) {
	for _, fixed := range r3FixedReleaseSpellings(w) {
		for rest := text; ; {
			i := strings.Index(rest, fixed)
			if i < 0 {
				break
			}
			rest = rest[i+len(fixed):]
			if !r4GoesOn(rest) {
				return fixed, true
			}
		}
	}
	return "", false
}

// r4GoesOn: rest, what follows a spelling, continues its last path
// element — a letter, a digit, - or _, or a . followed by one of those
// (release.json); a . ending a sentence does not (review r4 低1).
func r4GoesOn(rest string) bool {
	if rest == "" {
		return false
	}
	part := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
	}
	if rest[0] == '.' {
		return len(rest) > 1 && part(rest[1])
	}
	return part(rest[0])
}

// Review r3 低2: the reason the hint checks give must be the true one.
// Oracle: texts written out by hand — the README's address and the release
// page's download addresses are not taken for the fixed release directory;
// the directory itself (absolute, from the home, with a file below it,
// before a comma, in quotes) and another cache base's spelling
// ending in mingos/release are.
//
//mingos:tier 2
func TestTheFixedReleaseDirectoryCheckKnowsItFromTheReleasePage(t *testing.T) {
	w := newWorld(t)
	abs := w.fixedRelease()
	below := strings.TrimPrefix(abs, w.home+"/")
	for _, legal := range []string{
		fmReadme,
		"https://github.com/mingosx/mingos/releases/latest/download/SHA256SUMS",
		"see https://github.com/mingosx/mingos/releases for every release",
		abs + ".json",
	} {
		if fixed, ok := r4NamesFixedRelease(w, legal); ok {
			t.Errorf("%q taken for the fixed release directory (%s)", legal, fixed)
		}
	}
	for _, named := range []string{
		abs,
		abs + "/mingos-install_darwin_arm64 install --from " + abs,
		"~/" + below + "/mingos-install_linux_amd64",
		"build it again at " + abs + ", then run it",
		`"` + abs + `"`,
		"/elsewhere/Library/Caches/mingos/release/SHA256SUMS",
		"build the release directory again at " + abs + ".",
		"it was " + abs + ". Build it again.",
	} {
		if _, ok := r4NamesFixedRelease(w, named); !ok {
			t.Errorf("%q not taken for the fixed release directory", named)
		}
	}
}

// Guards: --help still telling a caller to install from the development
// machine's fixed release directory, in first_install or anywhere else.
// Oracle: in a fresh world, the help document's first_install holds the
// README's address (fmPointsAtTheReadme), and the whole document names the
// fixed release directory nowhere.
//
//mingos:tier 2
func TestHelpPointsTheFirstInstallAtTheReadmeNotTheFixedReleaseDirectory(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	src := copyRelease(t, rel)
	r := w.run(installerIn(src), w.env(), "--help")
	doc := r.one(t)
	if r.code != 0 {
		t.Fatalf("--help exited %d\n%s", r.code, r.stdout)
	}
	fmPointsAtTheReadme(t, w, "help's first_install", str(t, doc, "first_install"))
	if fixed, ok := r4NamesFixedRelease(w, string(r.stdout)); ok {
		t.Errorf("help names the fixed release directory (%s): %s", fixed, r.stdout)
	}
}

// Guards: an uninstall that, its recorded release directory gone, says to
// build it again — something only the development machine can — instead
// of pointing at the README; and one that names the fixed release
// directory either way.
// Oracle: release A installed from a copy, the copy deleted (and, as the
// control in the same table, kept); the installed root's uninstall ends
// uninstalled; with the copy gone its restore holds the README's address,
// with no fixed release directory and no /Users/; with the copy kept its
// restore names no fixed release directory either.
//
//mingos:tier 2
func TestUninstallWithTheRecordedSourceGoneRestoresByTheReadme(t *testing.T) {
	rel := built(t, "A")
	for _, gone := range []bool{true, false} {
		name := "the recorded release directory gone"
		if !gone {
			name = "the recorded release directory kept"
		}
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			src := copyRelease(t, rel)
			w.firstInstall(src)
			if gone {
				if err := os.RemoveAll(src); err != nil {
					t.Fatal(err)
				}
			}
			obj := w.rootRun(w.env(), "uninstall").outcome(t, "uninstalled")
			restore := str(t, obj, "restore")
			if gone {
				fmPointsAtTheReadme(t, w, "the uninstall's restore", restore)
			} else {
				if fixed, ok := r4NamesFixedRelease(w, restore); ok {
					t.Errorf("restore %q names the fixed release directory (%s); the release came from %s", restore, fixed, src)
				}
			}
		})
	}
}
