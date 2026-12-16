//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Intent 测什么「在临时克隆里编齐」:「主目录有未提交的改动与未跟踪的文件时，产物的提交号等于目标提交、未改动；
// 主目录前后不变」; 「四个系统……加一份 `SHA256SUMS`」:「恰好八个程序加一份校验和，文件名照约定，没有
// darwin/amd64」; 「核每个程序的提交号」:「构建信息里主包、平台、提交号、未改动逐项对得上；编出的程序里不含构建
// 机的家目录路径、`/Users/`、`/home/`」; 怎么做「`CGO_ENABLED=0 -trimpath -buildvcs=true` 编齐
// 四个系统的根与安装程序，写 `SHA256SUMS`……输出到一个目录——默认是开发机的固定发布目录（缓存基准下
// `mingos/release/`）」; and the earlier slip the intent names (他要什么「`SHA256SUMS` 要用
// 裸文件名在发布目录里生成」).
// Oracle: the main checkout carries a change to a tracked file and an
// untracked file of package main that would put a marker into the root;
// the tool builds base (not HEAD). The fixed release directory below the
// fake home then holds exactly the nine files written out in wantNames;
// each program's build information, read without running it, names its
// main package, its platform, base, a clean tree, cgo off and -trimpath;
// each program is byte for byte the harness's own build of base with
// those flags; no program holds the fake home, the world's or checkout's
// path, /Users/ or /home/, nor the marker; SHA256SUMS holds one bare-name
// shasum line per program (in any order) and the real shasum -c accepts it
// in the directory; the output lists the nine files with their
// sizes and fingerprints; the main checkout's files, HEAD, branch, status
// and stash are as before.
//
//mingos:tier 2
func TestBuildCompilesTheNamedCommitInACloneWhateverTheMainCheckoutHolds(t *testing.T) {
	w := newWorld(t, "plain")
	marker := "UNTRACKED-" + "MARKER-" + "d41c"
	mainGo := filepath.Join(w.local, "root", "cmd", "mingos", "main.go")
	data, err := os.ReadFile(mainGo)
	if err != nil {
		t.Fatal(err)
	}
	w.write(mainGo, string(data)+"\n// an uncommitted change in the main checkout\n")
	w.write(filepath.Join(w.local, "root", "cmd", "mingos", "zz_untracked.go"),
		"package main\n\nimport \"os\"\n\nfunc init() {\n\tif len(os.Args) > 999 {\n\t\tprintln(\""+marker+"\")\n\t}\n}\n")
	before := w.tree(w.local)

	obj := w.run(w.env(), "build", w.seed.base).ok(t)
	if c := str(t, obj, "commit"); c != w.seed.base {
		t.Errorf("build reports commit %s; want base %s (the commit named, not HEAD %s)", c, w.seed.base, w.seed.head)
	}
	dir := str(t, obj, "dir")
	if real, err := filepath.EvalSymlinks(dir); err != nil || real != w.releaseDir() {
		t.Errorf("build reports dir %s; want the fixed release directory %s", dir, w.releaseDir())
	}

	got := dirFiles(t, w.releaseDir())
	if n := names(got); !slices.Equal(n, wantNames) {
		t.Fatalf("the release directory holds %q; want exactly %q", n, wantNames)
	}
	ref := reference(t, "plain", w.seed.base)
	for _, r := range ref {
		data := got[r.Name]
		checkProgram(t, r.Name, data, w.seed.base)
		if sha(data) != r.SHA256 {
			t.Errorf("%s differs from the harness's build of base with CGO_ENABLED=0 -trimpath -buildvcs=true (sha256 %s, want %s)", r.Name, sha(data), r.SHA256)
		}
		for _, p := range append(w.homePaths(), marker) {
			if bytes.Contains(data, []byte(p)) {
				t.Errorf("%s holds %q", r.Name, p)
			}
		}
	}
	checkSums(t, got[sumsName], ref)
	sumsCheck(t, w.releaseDir())

	var want []listed
	for _, n := range wantNames {
		want = append(want, listed{Name: n, Size: int64(len(got[n])), SHA256: sha(got[n])})
	}
	if l := files(t, obj); !slices.Equal(l, want) {
		t.Errorf("build lists\n%v\nwant the files it wrote\n%v", l, want)
	}
	sameMap(t, "the main checkout", before, w.tree(w.local))
}

// Intent 怎么做「输出到一个目录——默认是开发机的固定发布目录（缓存基准下 `mingos/release/`，整份换掉）」;
// 测什么「恰好八个程序加一份校验和……没有 darwin/amd64」; the cache base as the module defines it
// (shared/basedir, AGENTS.md: $XDG_CACHE_HOME when it is an absolute path,
// else $HOME/.cache).
// Oracle: the fixed release directory holds an earlier release's leftovers
// — an Intel Mac program, a stale SHA256SUMS, a stray file — before the
// build; after it, exactly the nine files of the new release, SHA256SUMS
// that of the new programs. Once with only HOME set, once with
// XDG_CACHE_HOME set elsewhere (the directory below HOME then untouched).
//
//mingos:tier 2
func TestBuildReplacesTheWholeReleaseDirectory(t *testing.T) {
	for _, xdg := range []bool{false, true} {
		t.Run(map[bool]string{false: "HOME", true: "XDG_CACHE_HOME"}[xdg], func(t *testing.T) {
			w := newWorld(t, "plain")
			env, dir := w.env(), w.releaseDir()
			if xdg {
				cache := filepath.Join(w.root, "xdg-cache")
				env, dir = w.env("XDG_CACHE_HOME="+cache), filepath.Join(cache, "mingos", "release")
			}
			w.write(filepath.Join(dir, "mingos_darwin_amd64"), "an old Intel Mac build\n")
			w.write(filepath.Join(dir, sumsName), strings.Repeat("0", 64)+"  mingos_darwin_amd64\n")
			w.write(filepath.Join(dir, "notes.txt"), "left over\n")

			w.run(env, "build", w.seed.head).ok(t)
			got := dirFiles(t, dir)
			if n := names(got); !slices.Equal(n, wantNames) {
				t.Fatalf("the release directory holds %q; want exactly %q", n, wantNames)
			}
			checkSums(t, got[sumsName], reference(t, "plain", w.seed.head))
			if xdg && exists(w.releaseDir()) {
				t.Errorf("with XDG_CACHE_HOME set the build also wrote below HOME (%s)", w.releaseDir())
			}
		})
	}
}

// Intent 测什么「核每个程序的提交号」:「编出的程序里不含构建机的家目录路径、`/Users/`、`/home/`；产物里出现
// 词表里的词（假词表）→ 拒绝发布」; 怎么做「扫私有词表与 `/Users/`、`/home/`……整份换掉」; 他要什么「发出去
// 的程序（不许带构建机的家目录路径）……不出现能指到他本人的字样与另一家工作室的名字」.
// Oracle: in variant tainted each of the eight programs keeps one thing no
// product may hold (see taints: a word of the list in another case —
// listed as "zorbwick !docs", the marker belonging to the list's format,
// not to the word — "/Users/…" or "/home/…"); the build is refused with
// forbidden_content, its details.files naming exactly the eight programs
// (so a scan leaving any one out is caught), the fixed release directory
// (holding an earlier release) byte for byte as before, the main checkout
// as before. The plain module in the same table builds: the refusal is
// about the content, not every build.
//
//mingos:tier 2
func TestBuildRefusesProductsHoldingAListedWordOrAHomePath(t *testing.T) {
	for _, v := range []string{"tainted", "plain"} {
		t.Run(v, func(t *testing.T) {
			w := newWorld(t, v)
			w.write(filepath.Join(w.releaseDir(), "mingos_darwin_arm64"), "an earlier release\n")
			w.write(filepath.Join(w.releaseDir(), sumsName), strings.Repeat("1", 64)+"  mingos_darwin_arm64\n")
			before := dirFiles(t, w.releaseDir())
			checkout := w.tree(w.local)

			r := w.run(w.env(), "build", w.seed.head)
			if v == "plain" {
				r.ok(t)
				return
			}
			obj := r.errorObject(t, "forbidden_content")
			var want []string
			for n := range taints {
				want = append(want, n)
			}
			slices.Sort(want)
			got := slices.Sorted(slices.Values(field[[]string](t, field[map[string]json.RawMessage](t, obj, "details"), "files")))
			if !slices.Equal(got, want) {
				t.Errorf("details.files names %q; want every program, %q", got, want)
			}
			after := dirFiles(t, w.releaseDir())
			if !slices.Equal(names(after), names(before)) {
				t.Errorf("a refused build left the release directory holding %q; want the earlier %q", names(after), names(before))
			}
			for n, b := range before {
				if !bytes.Equal(after[n], b) {
					t.Errorf("a refused build changed %s in the release directory", n)
				}
			}
			sameMap(t, "the main checkout", checkout, w.tree(w.local))
		})
	}
}

// Intent 怎么做「build……扫私有词表」 and the repository's own rule for the list
// (AGENTS.md「没给词表的判决不算通过」): without the list the scan cannot be
// done, so nothing is put out.
// Oracle: MINGOS_FORBIDDEN_WORDS_FILE unset — the build is refused with
// no_word_list and the release directory holding an earlier release is as
// before; the same run with the list given builds (the control).
//
//mingos:tier 2
func TestBuildWithoutTheWordListRefusesAndLeavesTheReleaseDirectory(t *testing.T) {
	w := newWorld(t, "plain")
	w.write(filepath.Join(w.releaseDir(), "mingos_darwin_arm64"), "an earlier release\n")
	before := dirFiles(t, w.releaseDir())

	w.run(w.env(wordsVar), "build", w.seed.head).errorObject(t, "no_word_list")
	after := dirFiles(t, w.releaseDir())
	if !slices.Equal(names(after), names(before)) || !bytes.Equal(after["mingos_darwin_arm64"], before["mingos_darwin_arm64"]) {
		t.Errorf("a build without the word list changed the release directory: %q", names(after))
	}
	w.run(w.env(), "build", w.seed.head).ok(t)
}
