//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// badRelease is a copy of a good release changed by edit; sums says
// whether SHA256SUMS is written again afterwards (so the change passes the
// integrity check and only the next check can catch it).
func badRelease(t *testing.T, base release, sums bool, edit func(dir string)) string {
	t.Helper()
	dir := copyRelease(t, base)
	edit(dir)
	if sums {
		if err := writeSums(dir); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func replaceFile(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := writeFile(p, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

// refused runs the installer of the release in src on w and checks the error
// code, and that nothing at all was written: the home, TMPDIR, the working
// directory and the release directory entry for entry as before, directory
// times included, and no lock file where there was none.
func (w *world) refused(src, code string) {
	w.t.Helper()
	before := w.snapStrict()
	w.run(installerIn(src), w.env(), "install", "--from", src).errorObject(w.t, code)
	w.sameAs(before, w.snapStrict(), "a refused install wrote")
}

// Intent 2026-12-26 干净的开局 测什么「新版先全部查完」:「换一个字节 → 拒绝，家目录一个字节不变，连锁文件都
// 没有」. Oracle: each bad release made from release B's real files by one
// change, breaking one file of the two; code release_damaged.
func TestAReleaseSHA256SUMSDoesNotVouchForIsRefusedAndNothingIsWritten(t *testing.T) {
	t.Parallel()
	b := built(t, "B")
	rows := []struct {
		name string
		edit func(dir string)
	}{
		{"one byte of the root changed", func(dir string) {
			p := filepath.Join(dir, relName(rootProg))
			data := []byte(string(b.files[relName(rootProg)]))
			data[len(data)/2] ^= 0xff
			replaceFile(t, p, data)
		}},
		{"the installer's line missing from SHA256SUMS", func(dir string) {
			p := filepath.Join(dir, sumsName)
			var kept []string
			for _, line := range strings.SplitAfter(string(b.files[sumsName]), "\n") {
				if line != "" && !strings.HasSuffix(strings.TrimSpace(line), "  "+relName(installerProg)) {
					kept = append(kept, line)
				}
			}
			if err := os.WriteFile(p, []byte(strings.Join(kept, "")), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"the root cut short", func(dir string) {
			data := b.files[relName(rootProg)]
			replaceFile(t, filepath.Join(dir, relName(rootProg)), data[:len(data)/2])
		}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			newWorld(t).refused(badRelease(t, b, false, r.edit), "release_damaged")
		})
	}
}

// Intent 2026-12-26 干净的开局 测什么「新版先全部查完」:「编错 → 拒绝，家目录一个字节不变，连锁文件都没有」.
// Oracle: each row breaks one of the conditions only — the program is
// built by the real toolchain, SHA256SUMS rewritten so integrity holds:
// another main package of the same clean commit (the installer under the
// root's name); the same source for another platform; built without
// version control; built from a tree with an uncommitted change; the root
// of A with the installer of B; this platform's root removed with its line.
// Code release_unexpected.
func TestAReleaseNotBuiltAsExpectedIsRefusedAndNothingIsWritten(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	fromA := func(name string, vcs bool, dirty bool, env ...string) []byte {
		return single(t, name, func(dir string) (string, error) {
			tr := a.tree // the same commit as release A's installer
			if dirty {
				var err error
				if tr, err = tr.clone("single-tree-" + name); err != nil {
					return "", err
				}
				if err := os.WriteFile(filepath.Join(tr.src, "uncommitted.txt"), []byte("a change\n"), 0o644); err != nil {
					return "", err
				}
			}
			out := filepath.Join(dir, "mingos")
			return out, tr.build(rootPkg, out, vcs, env...)
		})
	}
	goos, goarch := otherPlatform()
	rows := []struct {
		name string
		edit func(dir string)
	}{
		{"another main package under the root's name", func(dir string) {
			replaceFile(t, filepath.Join(dir, relName(rootProg)), a.files[relName(installerProg)])
		}},
		{"built for another platform", func(dir string) {
			replaceFile(t, filepath.Join(dir, relName(rootProg)), fromA("other-platform", true, false, "GOOS="+goos, "GOARCH="+goarch))
		}},
		{"no commit recorded", func(dir string) {
			replaceFile(t, filepath.Join(dir, relName(rootProg)), fromA("novcs", false, false))
		}},
		{"built from a modified tree", func(dir string) {
			replaceFile(t, filepath.Join(dir, relName(rootProg)), fromA("dirty", true, true))
		}},
		{"the two programs from different commits", func(dir string) {
			replaceFile(t, filepath.Join(dir, relName(installerProg)), b.files[relName(installerProg)])
		}},
		{"no root for this platform", func(dir string) {
			if err := os.Remove(filepath.Join(dir, relName(rootProg))); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			newWorld(t).refused(badRelease(t, a, true, r.edit), "release_unexpected")
		})
	}
}

// Intent 2026-12-26 干净的开局 测什么「新版先全部查完」:「退非 0 → 拒绝，家目录一个字节不变，连锁文件都没有」.
// Oracle: a release built clean from one commit, so only running its root
// tells: --version exits 7. Code release_wont_start, on a home without
// mingos and on one it runs in. The ways of not starting are told apart in
// install/internal/release.
func TestAReleaseWhoseRootDoesNotStartIsRefusedAndNothingIsWritten(t *testing.T) {
	t.Parallel()
	bad, installed := copyRelease(t, built(t, "root-exit")), copyRelease(t, built(t, "A"))
	t.Run("without mingos", func(t *testing.T) { newWorld(t).refused(bad, "release_wont_start") })
	t.Run("with an older one", func(t *testing.T) {
		w := newWorld(t)
		w.firstInstall(installed)
		w.refused(bad, "release_wont_start")
	})
}
