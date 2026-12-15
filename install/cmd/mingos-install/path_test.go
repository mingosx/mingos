//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Intent 测什么「PATH 里没有那个目录时只提示、不改 shell 配置」:「装成、退 0、`on_path` 为假带提示；尾斜杠与
// 经链接的同一目录算在 PATH 里；假家目录下的 `.zshrc`、`.bashrc`、`.profile` 字节不变」; 怎么做「PATH 比对按
// 文件身份比（尾斜杠、链接、大小写不同的同一目录算在内）」.
// Oracle: PATH as given to the installer, one row each; whether a PATH
// entry is the programs directory is known here by construction — the
// other-case spelling is the same directory only where the disk folds case,
// measured here. The control row (no such directory on PATH) is false and
// carries a hint; the shell start-up files keep bytes, identity and time.
// An empty entry and ".", with the installer run from the programs
// directory, are not the programs directory (开发标准「2.5」).
//
//mingos:tier 2
func TestOnPathIsJudgedByTheDirectoryItselfAndShellFilesAreLeftAlone(t *testing.T) {
	rel := built(t, "A")
	rows := []struct {
		name   string
		path   func(w *world) string
		want   func(w *world) bool
		cwdBin bool // the installer runs in the programs directory
	}{
		{"not on PATH", func(w *world) string { return "/usr/bin:/bin" }, func(*world) bool { return false }, false},
		{"on PATH as it is", func(w *world) string { return "/usr/bin:" + w.bin() + ":/bin" }, func(*world) bool { return true }, false},
		{"on PATH with a trailing slash", func(w *world) string { return w.bin() + "/:/usr/bin:/bin" }, func(*world) bool { return true }, false},
		{"on PATH through a link", func(w *world) string {
			link := filepath.Join(w.aux, "bin-link")
			w.symlink(w.bin(), link)
			return link + ":/usr/bin:/bin"
		}, func(*world) bool { return true }, false},
		{"on PATH in other case", func(w *world) string {
			return filepath.Join(w.home, ".local", "BIN") + ":/usr/bin:/bin"
		}, func(w *world) bool { return caseInsensitive(w.t, w.bin()) }, false},
		// 开发标准「2.5」: an empty PATH entry and "." do not count, even run
		// from the programs directory itself.
		{"only an empty entry, run from the programs directory", func(w *world) string { return ":/usr/bin:/bin" },
			func(*world) bool { return false }, true},
		{"only ., run from the programs directory", func(w *world) string { return ".:/usr/bin:/bin" },
			func(*world) bool { return false }, true},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t)
			w.furnish()
			path := r.path(w)
			var rcs []string
			for _, rc := range []string{".zshrc", ".zprofile", ".bashrc", ".bash_profile", ".profile"} {
				rcs = append(rcs, filepath.Join(w.home, rc))
			}
			before := map[string]string{}
			for _, rc := range rcs {
				before[rc] = snapshot(rc)[rc]
			}
			src := copyRelease(t, rel)
			o := runOpts{}
			if r.cwdBin {
				if err := os.MkdirAll(w.bin(), 0o755); err != nil {
					t.Fatal(err)
				}
				o.dir = w.bin()
			}
			obj := w.runWith(o, installerIn(src), w.withPath(path), "install", "--from", src).outcome(t, "installed")
			want := r.want(w)
			if got := flag(t, obj, "on_path"); got != want {
				t.Errorf("PATH=%s: on_path %v; want %v", path, got, want)
			}
			if !want && strings.TrimSpace(str(t, obj, "path_hint")) == "" {
				t.Errorf("on_path false with no path_hint")
			}
			after := map[string]string{}
			for _, rc := range rcs {
				after[rc] = snapshot(rc)[rc]
			}
			w.sameAs(before, after, "the install changed a shell start-up file")
		})
	}
}

// Intent 测什么「PATH 更前面有别的 `mingos` 抢在前头时如实报出」:「报出那一个的路径，退 0」.
// Oracle: an executable mingos in a directory placed before the programs
// directory on PATH; shadowed_by is its path. Control in the same test: the
// same directory after the programs directory shadows nothing; nor does
// it as the working directory behind a "." or an empty PATH entry
// (开发标准「2.5」).
//
//mingos:tier 2
func TestAMingosEarlierOnPathIsReported(t *testing.T) {
	rel := built(t, "A")
	type row struct {
		name, path string
		dir        string // working directory; "" for the world's
		want       string
	}
	for _, mk := range []func(w *world, early string) row{
		func(w *world, early string) row {
			return row{"earlier", early + ":" + w.bin() + ":/usr/bin:/bin", "", filepath.Join(early, "mingos")}
		},
		func(w *world, early string) row {
			return row{"later", w.bin() + ":" + early + ":/usr/bin:/bin", "", ""}
		},
		// The programs directory under another spelling first: the mingos found
		// there is the installed one itself, shadowing nothing (怎么做「PATH 比对按
		// 文件身份比」).
		func(w *world, early string) row {
			return row{"programs directory with a trailing slash first", w.bin() + "/:" + early + ":/usr/bin:/bin", "", ""}
		},
		func(w *world, early string) row {
			link := filepath.Join(w.aux, "bin-link")
			w.symlink(w.bin(), link)
			return row{"programs directory through a link first", link + ":" + early + ":/usr/bin:/bin", "", ""}
		},
		// 开发标准「2.5」: "." and an empty entry are not the working directory,
		// even when it holds a mingos.
		func(w *world, early string) row { return row{". first", ".:" + w.bin() + ":/usr/bin:/bin", early, ""} },
		func(w *world, early string) row {
			return row{"empty entry first", ":" + w.bin() + ":/usr/bin:/bin", early, ""}
		},
	} {
		w := newWorld(t)
		early := filepath.Join(w.aux, "early")
		w.writeFile(filepath.Join(early, "mingos"), "#!/bin/sh\necho an earlier mingos\n", 0o755)
		r := mk(w, early)
		path, want := r.path, r.want
		src := copyRelease(t, rel)
		obj := w.runWith(runOpts{dir: r.dir}, installerIn(src), w.withPath(path), "install", "--from", src).outcome(t, "installed")
		var got string
		if raw, ok := obj["shadowed_by"]; ok && string(raw) != "null" {
			got = str(t, obj, "shadowed_by")
		}
		if got != want {
			t.Errorf("PATH=%s: shadowed_by %q; want %q", path, got, want)
		}
		if !flag(t, obj, "on_path") {
			t.Errorf("PATH=%s: on_path false; the programs directory is on it", path)
		}
	}
}
