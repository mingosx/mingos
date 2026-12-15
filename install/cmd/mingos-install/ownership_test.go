//go:build unix

package main

import (
	"bytes"
	"path/filepath"
	"slices"
	"testing"
)

// Intent 测什么「目标位置上已有一个不是它装的 `mingos`」:「普通文件、软链两种，以及在不分大小写的磁盘上大小写不同
// 的同名文件 → 拒绝、说清是什么挡着、什么都不写」; 怎么做「不在记录里、指纹也对不上的，拒绝并指路（开发标准
// 「5.5」）」(the installed root replaced by something else is that case too).
// Oracle: target_not_ours with details naming the path in the way and
// whether it is a file or a link; nothing written but the lock — the home,
// TMPDIR and working directory unchanged, directory times included. The case row depends on the disk, measured
// here: where case folds, MINGOS is the target and must be refused; where
// it does not, it is another file — the install goes ahead and leaves it as
// it was.
//
//mingos:tier 2
func TestAMingosTheInstallerDidNotPutThereIsRefusedAndNothingIsWritten(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	rows := []struct {
		name    string
		kind    string // what is in the way: "file" or "symlink"
		prepare func(w *world) (blocking []string, installed bool)
	}{
		{"a regular file", "file", func(w *world) ([]string, bool) {
			w.writeFile(w.rootPath(), "#!/bin/sh\necho someone else's mingos\n", 0o755)
			return []string{w.rootPath()}, false
		}},
		{"a symbolic link", "symlink", func(w *world) ([]string, bool) {
			w.symlink(filepath.Join(w.bin(), "agy"), w.rootPath())
			return []string{w.rootPath()}, false
		}},
		{"the same name in other case", "file", func(w *world) ([]string, bool) {
			w.writeFile(filepath.Join(w.bin(), "MINGOS"), "#!/bin/sh\necho MINGOS\n", 0o755)
			return []string{w.rootPath(), filepath.Join(w.bin(), "MINGOS")}, false
		}},
		{"the installed root replaced by something else", "file", func(w *world) ([]string, bool) {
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
			kind := r.kind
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
			before := w.snapStrict()
			obj := w.run(installer, w.env(), "install", "--from", src).errorObject(t, "target_not_ours")
			d := field[struct {
				Path string `json:"path"`
				Kind string `json:"kind"`
			}](t, obj, "details")
			if !slices.Contains(blocking, d.Path) {
				t.Errorf("details.path %q; want what is in the way, one of %q", d.Path, blocking)
			}
			if want := kind; d.Kind != want {
				t.Errorf("details.kind %q; want %q", d.Kind, want)
			}
			w.sameButLock(before, w.snapStrict(), "a refused install wrote")
		})
	}
}

// Intent 测什么「目标位置上已有一个不是它装的 `mingos`」:「另一张清单已认领 `install` → 拒绝、什么都不写」.
// Oracle: word_claimed with details naming the word and the component
// claiming it; nothing written but the lock (directory times, TMPDIR and
// working directory included); uninstall claimed elsewhere is the same
// refusal.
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
			before := w.snapStrict()
			obj := w.run(installerIn(src), w.env(), "install", "--from", src).errorObject(t, "word_claimed")
			d := field[struct {
				Word      string `json:"word"`
				Component string `json:"component"`
			}](t, obj, "details")
			if d.Word != word || d.Component != "rival" {
				t.Errorf("details %+v; want word %s claimed by the component rival", d, word)
			}
			w.sameButLock(before, w.snapStrict(), "a refused install wrote")
		})
	}
}
