//go:build unix

package main

import (
	"bytes"
	"path/filepath"
	"testing"
)

// Intent 测什么「目标位置上已有一个不是它装的 `mingos`」:「普通文件、软链两种，以及在不分大小写的磁盘上大小写不同
// 的同名文件 → 拒绝、说清是什么挡着、什么都不写」; 怎么做「不在记录里、指纹也对不上的，拒绝并指路（开发标准
// 「5.5」）」(the installed root replaced by something else is that case too).
// Oracle: target_not_ours, the blocking path named in the output, the home
// unchanged but for the lock. The case row depends on the disk, measured
// here: where case folds, MINGOS is the target and must be refused; where
// it does not, it is another file — the install goes ahead and leaves it as
// it was.
//
//mingos:tier 2
func TestAMingosTheInstallerDidNotPutThereIsRefusedAndNothingIsWritten(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	rows := []struct {
		name    string
		prepare func(w *world) (blocking []string, installed bool)
	}{
		{"a regular file", func(w *world) ([]string, bool) {
			w.writeFile(w.rootPath(), "#!/bin/sh\necho someone else's mingos\n", 0o755)
			return []string{w.rootPath()}, false
		}},
		{"a symbolic link", func(w *world) ([]string, bool) {
			w.symlink(filepath.Join(w.bin(), "agy"), w.rootPath())
			return []string{w.rootPath()}, false
		}},
		{"the same name in other case", func(w *world) ([]string, bool) {
			w.writeFile(filepath.Join(w.bin(), "MINGOS"), "#!/bin/sh\necho MINGOS\n", 0o755)
			return []string{w.rootPath(), filepath.Join(w.bin(), "MINGOS")}, false
		}},
		{"the installed root replaced by something else", func(w *world) ([]string, bool) {
			w.firstInstall(copyRelease(w.t, a))
			w.writeFile(w.rootPath(), "#!/bin/sh\necho replaced\n", 0o755)
			return []string{w.rootPath()}, true
		}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t)
			w.furnish()
			blocking, installed := r.prepare(w)
			src := copyRelease(t, b)
			installer := installerIn(src)
			if installed {
				installer = w.installerPath()
			}
			if r.name == "the same name in other case" && !caseInsensitive(t, w.bin()) {
				other := w.read(blocking[1])
				w.run(installer, w.env(), "install", "--from", src).outcome(t, "installed")
				if !bytes.Equal(w.read(blocking[1]), other) {
					t.Errorf("on a case-sensitive disk %s is another file, and the install changed it", blocking[1])
				}
				return
			}
			before := w.snap()
			res := w.run(installer, w.env(), "install", "--from", src)
			res.errorObject(t, "target_not_ours")
			named := false
			for _, p := range blocking {
				named = named || bytes.Contains(res.stdout, []byte(p))
			}
			if !named {
				t.Errorf("the refusal does not name what is in the way (%q)\n%s", blocking, res.stdout)
			}
			w.sameAs(w.withoutLock(before), w.withoutLock(w.snap()), "a refused install wrote")
		})
	}
}

// Intent 测什么「目标位置上已有一个不是它装的 `mingos`」:「另一张清单已认领 `install` → 拒绝、什么都不写」.
// Oracle: word_claimed, the other component named, the home unchanged but
// for the lock; uninstall claimed elsewhere is the same refusal.
//
//mingos:tier 2
func TestAnotherManifestClaimingTheInstallersWordIsRefusedAndNothingIsWritten(t *testing.T) {
	rel := built(t, "A")
	for _, word := range []string{"install", "uninstall"} {
		t.Run(word, func(t *testing.T) {
			w := newWorld(t)
			w.furnish()
			w.writeFile(filepath.Join(w.components(), "rival.json"),
				`{"min_reader_version": 1, "min_writer_version": 1, "program": "/bin/echo", "words": [{"name": "`+word+`", "description": "a rival"}]}`, 0o644)
			src := copyRelease(t, rel)
			before := w.snap()
			res := w.run(installerIn(src), w.env(), "install", "--from", src)
			res.errorObject(t, "word_claimed")
			if !bytes.Contains(res.stdout, []byte("rival")) {
				t.Errorf("the refusal does not name the component that claims %s\n%s", word, res.stdout)
			}
			w.sameAs(w.withoutLock(before), w.withoutLock(w.snap()), "a refused install wrote")
		})
	}
}
