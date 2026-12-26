//go:build unix

package main

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"strings"
	"testing"
)

// Intent 测什么「他终端里敲 `mingos --help`、`mingos --version` 有反应」「卸掉只删它自己装的东西」; intent 2026-12-26 干净的开局
// 测什么「固定放在家目录下同一个位置」:「设了两个 XDG 变量 → 装、更新、卸都在原处，变量指的目录不出现」. Oracle: a home
// with other programs' files and another component; the release's own bytes and
// commit at the places the harness writes out, and nothing there before
// touched; the root's help, which names the component claiming each word; the
// home as it was once `mingos uninstall` is done.
func TestTheInstalledRootUpdatesAndUninstallsWhateverXDGSays(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	w.furnish()
	elsewhere := filepath.Join(w.base, "xdg")
	env := w.env("XDG_DATA_HOME="+filepath.Join(elsewhere, "data"), "XDG_CACHE_HOME="+filepath.Join(elsewhere, "cache"))
	first, next := w.copyRelease(a), w.copyRelease(b)
	before := snapshot(w.home)
	outside := snapshot(w.tmp, w.cwd, first)

	obj := w.run(installerIn(first), env, "install", "--from", first).outcome(t, "installed")
	w.hasVersion(a)
	if str(t, obj, "installed_commit") != a.commit || string(obj["on_path"]) != "true" {
		t.Errorf("the install said %s; want commit %s, on PATH", obj, a.commit)
	}
	w.same(outside, snapshot(w.tmp, w.cwd, first), "the install wrote outside the home")
	for _, line := range diff(timeless(before), timeless(snapshot(w.home))) {
		if !strings.HasPrefix(line, "added ") {
			t.Errorf("the install touched what was there: %s", line)
		}
	}
	for _, p := range []string{w.manifestPath(), w.lockPath()} {
		if !exists(p) {
			t.Errorf("%s is not there", p)
		}
	}
	help := w.run(w.rootPath(), env, "--help").says(t, 0, rootProg)
	var words []struct{ Name, Component string }
	claimed := map[string]string{}
	if err := json.Unmarshal(help["words"], &words); err != nil {
		t.Error(err)
	}
	for _, word := range words {
		claimed[word.Name] = word.Component
	}
	if want := map[string]string{"install": "install", "uninstall": "install", "other": "other"}; !maps.Equal(claimed, want) {
		t.Errorf("mingos --help says who claims what: %v; want %v", claimed, want)
	}
	if string(help["broken"]) != "[]" {
		t.Errorf("mingos --help finds broken %s", help["broken"])
	}

	w.run(w.rootPath(), env, "install", "--from", next).outcome(t, "installed")
	w.hasVersion(b)
	w.run(w.rootPath(), env, "uninstall").outcome(t, "uninstalled")
	w.asBefore(before)
	if exists(elsewhere) {
		t.Errorf("%s was made: the variables were followed", elsewhere)
	}
}

// Intent 2026-12-26 干净的开局 测什么「新版先全部查完」:「换一个字节、编错、退非 0 → 拒绝，家目录一个字节不变，连锁文件
// 都没有」; intent 2026-12-26 怎么做「不带 `--from`、发布目录坏了的提示指向安装那一行」. Oracle: by hand per
// row, the code and README's line in the hint; the world as before.
func TestAnInstallWithNothingSoundToInstallFromHintsTheInstallLine(t *testing.T) {
	t.Parallel()
	a := built(t, "A")
	root, installer := relName(rootProg), relName(installerProg)
	// from is the --from of a copy of rel, listed is one listing what edit left of A.
	from := func(rel release) func(w *world) []string {
		return func(w *world) []string { return []string{"--from", w.copyRelease(rel)} }
	}
	listed := func(edit func(files map[string][]byte)) func(w *world) []string {
		return func(w *world) []string {
			files := maps.Clone(a.files)
			edit(files)
			dir := w.copyRelease(release{files: files})
			if err := writeSums(dir); err != nil {
				w.t.Fatal(err)
			}
			return []string{"--from", dir}
		}
	}
	for _, r := range []struct {
		name, code string
		args       func(w *world) []string
	}{
		{"no --from", "no_source", func(*world) []string { return nil }},
		{"--from a directory that is not there", "no_source", func(w *world) []string { return []string{"--from", filepath.Join(w.aux, "none")} }},
		{"a byte changed", "release_damaged", from(release{files: withFile(a.files, root, flipLast(a.files[root]))})},
		{"no root for this system", "release_unexpected", listed(func(files map[string][]byte) { delete(files, root) })},
		{"no installer for this system", "release_unexpected", listed(func(files map[string][]byte) { delete(files, installer) })},
		{"another program under the root's name", "release_unexpected", listed(func(files map[string][]byte) { files[root] = files[installer] })},
		{"a root that does not start", "release_wont_start", from(built(t, "root-exit"))},
	} {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t)
			args := append([]string{"install"}, r.args(w)...)
			before := w.strict()
			e := w.run(filepath.Join(a.dir, installer), w.env(), args...).says(t, 3, installerProg)
			if str(t, e, "type") != "error" || str(t, e, "code") != r.code || !strings.Contains(str(t, e, "hint"), installLine) {
				t.Errorf("%s; want the error %s and README's install line %q", e, r.code, installLine)
			}
			w.same(before, w.strict(), "a refused install wrote")
		})
	}
}
