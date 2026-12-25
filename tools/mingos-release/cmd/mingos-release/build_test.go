//go:build linux || (unix && releasetests)

package main

import (
	"bytes"
	"debug/buildinfo"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Intent 测什么「在临时克隆里编齐」:「主目录有未提交的改动与未跟踪的文件时，产物的提交号等于目标提交、未改动；
// 主目录前后不变」; 「四个系统……加一份 `SHA256SUMS`」:「恰好八个程序加一份校验和，文件名照约定，没有
// darwin/amd64」 — since intent 2026-12-18 ⑥ ten files: the eight programs, FORMAT
// (「`FORMAT` 只写一个数（最低读者版本，现为 1），列进 `SHA256SUMS`」) and SHA256SUMS; 「核每个程序的提交号」:「构建信息里主包、平台、提交号、未改动逐项对得上；编出的程序里不含构建
// 机的家目录路径、`/Users/`、`/home/`」; 怎么做「`CGO_ENABLED=0 -trimpath -buildvcs=true` 编齐
// 四个系统的根与安装程序，写 `SHA256SUMS`……输出到一个目录——默认是开发机的固定发布目录（缓存基准下
// `mingos/release/`）」; and the earlier slip the intent names (他要什么「`SHA256SUMS` 要用
// 裸文件名在发布目录里生成」).
// Oracle: the main checkout carries a change to a tracked file and an
// untracked file of package main that would put a marker into the root;
// the tool builds base (not HEAD). The fixed release directory below the
// fake home then holds exactly the ten files written out in wantNames,
// FORMAT holding the bytes "1\n";
// each program's build information, read without running it, names its
// main package, its platform, base, a clean tree, cgo off and -trimpath;
// each program is byte for byte the harness's own build of base with
// those flags; no program holds the fake home, the world's or checkout's
// path, /Users/ or /home/, nor the marker; SHA256SUMS holds one bare-name
// shasum line per program and one for FORMAT (in any order) and the real
// shasum -c accepts it in the directory; the output lists the ten files with their
// sizes and fingerprints; the main checkout's files, HEAD, branch, status
// and stash are as before.
//
//mingos:tier 2
func TestBuildCompilesTheNamedCommitInACloneWhateverTheMainCheckoutHolds(t *testing.T) {
	t.Parallel()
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
	if f := string(got[bdFormatName]); f != bdFormatContent {
		t.Errorf("FORMAT holds %q; want %q (the lowest reader version, 1)", f, bdFormatContent)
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
// build; after it, exactly the ten files of the new release, SHA256SUMS
// that of the new programs. Once with only HOME set, once with
// XDG_CACHE_HOME set elsewhere (the directory below HOME then untouched).
//
//mingos:tier 2
func TestBuildReplacesTheWholeReleaseDirectory(t *testing.T) {
	t.Parallel()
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
// about the content, not every build. Intent 测什么「有程序含词表里的词或家目录路径 → 停
// 在出证明、建草稿之前，日志里不出现那个词」(review r1 高1): on the hosted machine
// the refusal is printed into a public run log, so nothing the tool prints
// on it — stdout and stderr whole, into the fixed directory or --out —
// holds a word of the list (any case), the tainted products' own paths or
// this world's home; details.files naming the programs is the control that
// the refusal still says which files (an empty error would pass the rest).
//
//mingos:tier 2
func TestBuildRefusesProductsHoldingAListedWordOrAHomePath(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		variant string
		out     bool
	}{{"tainted", false}, {"tainted", true}, {"plain", false}} {
		name := row.variant
		if row.out {
			name += " --out"
		}
		t.Run(name, func(t *testing.T) {
			v := row.variant
			w := newWorld(t, v)
			w.write(filepath.Join(w.releaseDir(), "mingos_darwin_arm64"), "an earlier release\n")
			w.write(filepath.Join(w.releaseDir(), sumsName), strings.Repeat("1", 64)+"  mingos_darwin_arm64\n")
			before := dirFiles(t, w.releaseDir())
			checkout := w.tree(w.local)

			args := []string{"build", w.seed.head}
			if row.out {
				args = append(args, "--out", filepath.Join(w.root, "r2-out"))
			}
			r := w.run(w.env(), args...)
			if v == "plain" {
				r.ok(t)
				return
			}
			obj := r.errorObject(t, "forbidden_content")
			r2PrintsNothingPrivate(t, w, r)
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

// r2PrintsNothingPrivate: nothing the tool printed holds a word of the
// fake list (case ignored), a tainted product's own path ("someone/src",
// see taints) or this world's home.
func r2PrintsNothingPrivate(t *testing.T, w *world, r result) {
	t.Helper()
	for what, out := range map[string][]byte{"stdout": r.stdout, "stderr": r.stderr} {
		low := strings.ToLower(string(out))
		for _, word := range r3Words() {
			if strings.Contains(low, word) {
				t.Errorf("the tool's %s holds a word of the list (line of %q)", what, word[:2]+"…")
			}
		}
		if strings.Contains(low, "someone/src") {
			t.Errorf("the tool's %s repeats a path a product holds", what)
		}
		if strings.Contains(string(out), w.home) {
			t.Errorf("the tool's %s holds the build machine's home %s", what, w.home)
		}
	}
}

// Intent 怎么做「build……扫私有词表」 and the repository's own rule for the list
// (AGENTS.md「没给词表的判决不算通过」): without the list the scan cannot be
// done, so nothing is put out.
// Oracle: MINGOS_FORBIDDEN_WORDS_FILE unset, naming an empty file, or one
// holding a single newline — the build, into the fixed directory or --out,
// is refused with no_word_list, the release directory holding an earlier
// release is as before and --out's directory is not made; the same run
// with the list given builds (the control).
//
//mingos:tier 2
func TestBuildWithoutTheWordListRefusesAndLeavesTheReleaseDirectory(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	w.write(filepath.Join(w.releaseDir(), "mingos_darwin_arm64"), "an earlier release\n")
	before := dirFiles(t, w.releaseDir())

	empty := filepath.Join(w.root, "r2-empty-list.txt")
	newline := filepath.Join(w.root, "r2-newline-list.txt")
	w.write(empty, "")
	w.write(newline, "\n")
	for _, row := range []struct {
		name string
		env  []string
	}{
		{"the variable unset", w.env(wordsVar)},
		// Intent 测什么「词表 secret 空着 → 拒」(review r1 中4): the hosted machine
		// writes an empty secret out as a file holding one newline.
		{"an empty file", w.env(wordsVar + "=" + empty)},
		{"a file holding one newline", w.env(wordsVar + "=" + newline)},
	} {
		t.Run(row.name, func(t *testing.T) {
			out := filepath.Join(w.root, "r2-out-"+strings.ReplaceAll(row.name, " ", "-"))
			w.run(row.env, "build", w.seed.head).errorObject(t, "no_word_list")
			w.run(row.env, "build", w.seed.head, "--out", out).errorObject(t, "no_word_list")
			after := dirFiles(t, w.releaseDir())
			if !slices.Equal(names(after), names(before)) || !bytes.Equal(after["mingos_darwin_arm64"], before["mingos_darwin_arm64"]) {
				t.Errorf("a build without a usable word list changed the release directory: %q", names(after))
			}
			if exists(out) {
				t.Errorf("a build without a usable word list made %s", out)
			}
		})
	}
	w.run(w.env(), "build", w.seed.head).ok(t)
}

// bdCheckRelease holds a release directory to what the reference build of
// commit c of the plain module is: exactly the ten files of wantNames, each
// program byte for byte the harness's own build, FORMAT the bytes "1\n",
// SHA256SUMS one line per program and FORMAT.
func bdCheckRelease(t *testing.T, dir, c string) {
	t.Helper()
	got := dirFiles(t, dir)
	if n := names(got); !slices.Equal(n, wantNames) {
		t.Fatalf("%s holds %q; want exactly %q", dir, n, wantNames)
	}
	ref := reference(t, "plain", c)
	for _, r := range ref {
		if sha(got[r.Name]) != r.SHA256 {
			t.Errorf("%s differs from the harness's own build of %s (sha256 %s, want %s)", r.Name, c, sha(got[r.Name]), r.SHA256)
		}
	}
	if f := string(got[bdFormatName]); f != bdFormatContent {
		t.Errorf("FORMAT holds %q; want %q", f, bdFormatContent)
	}
	checkSums(t, got[sumsName], ref)
}

// Intent 怎么做「`go tool mingos-release build` 加输出目录选项编进运行临时目录」「`build` 留给托管机器
// 与开发机共用，开发机的固定发布目录保留（开发机现有的安装记录指着它），它编出的发布目录同样带 `FORMAT`」.
// Oracle: build head with --out naming a directory that does not exist yet
// (under an existing one), written "--out <dir>" in one row and
// "--out=<dir>" in another (开发标准 3.6: the two are the same). The
// release — the ten files, as the harness's own build — lies in that
// directory, and the output's dir names it. The fixed release directory
// is not made where there was none, and where it held an earlier release
// that release is byte for byte as before (the same files, the same
// bytes): --out builds there instead of the fixed directory, not besides.
//
//mingos:tier 2
func TestBuildWithOutPutsTheReleaseThereAndLeavesTheFixedDirectoryAlone(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name        string
		joined      bool // --out=<dir>
		fixedBefore bool // the fixed release directory holds an earlier release
	}{
		{"--out dir, no fixed directory", false, false},
		{"--out=dir, an earlier release in the fixed directory", true, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := newWorld(t, "plain")
			out := filepath.Join(w.root, "runner-temp", "release")
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				t.Fatal(err)
			}
			var before map[string][]byte
			if row.fixedBefore {
				w.write(filepath.Join(w.releaseDir(), "mingos_darwin_arm64"), "an earlier release\n")
				w.write(filepath.Join(w.releaseDir(), sumsName), strings.Repeat("2", 64)+"  mingos_darwin_arm64\n")
				before = dirFiles(t, w.releaseDir())
			}
			args := []string{"build", w.seed.head, "--out", out}
			if row.joined {
				args = []string{"build", "--out=" + out, w.seed.head}
			}
			obj := w.run(w.env(), args...).ok(t)
			if d := str(t, obj, "dir"); d != out {
				if real, err := filepath.EvalSymlinks(d); err != nil || real != out {
					t.Errorf("build reports dir %s; want the --out directory %s", d, out)
				}
			}
			bdCheckRelease(t, out, w.seed.head)
			if !row.fixedBefore {
				if exists(w.releaseDir()) {
					t.Errorf("build --out also made the fixed release directory %s", w.releaseDir())
				}
				return
			}
			after := dirFiles(t, w.releaseDir())
			if !slices.Equal(names(after), names(before)) {
				t.Errorf("build --out changed the fixed release directory: it holds %q; want the earlier %q", names(after), names(before))
			}
			for n, b := range before {
				if !bytes.Equal(after[n], b) {
					t.Errorf("build --out changed %s in the fixed release directory", n)
				}
			}
		})
	}
}

// Intent ③「编译继承调用方 `GOFLAGS` 改成显式给环境」, 测什么「③调用方带 `GOFLAGS=-tags=x`，编出的程序
// 构建信息不变」.
// Oracle: the tool runs with GOFLAGS=-tags=x in its environment — the
// setting a caller's go would honour and record in a program's build
// information — and builds head into the fixed release directory; every
// program is byte for byte the harness's own build of head (made without
// the tool and without GOFLAGS), and none carries a -tags build setting.
//
//mingos:tier 2
func TestBuildIgnoresTheCallersGOFLAGS(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	w.run(w.env("GOFLAGS=-tags=x"), "build", w.seed.head).ok(t)
	bdCheckRelease(t, w.releaseDir(), w.seed.head)
	for _, n := range wantNames {
		if n == sumsName || n == bdFormatName {
			continue
		}
		data, err := os.ReadFile(filepath.Join(w.releaseDir(), n))
		if err != nil {
			t.Fatal(err)
		}
		info, err := buildinfo.Read(bytes.NewReader(data))
		if err != nil {
			t.Errorf("%s carries no build information: %v", n, err)
			continue
		}
		for _, s := range info.Settings {
			if s.Key == "-tags" {
				t.Errorf("%s was built with the caller's -tags=%s", n, s.Value)
			}
		}
	}
}

// bdEntries is the names of the entries of dir (none when dir is not there).
func bdEntries(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

// bdAppeared is what after holds that before did not.
func bdAppeared(before, after []string) []string {
	var out []string
	for _, n := range after {
		if !slices.Contains(before, n) {
			out = append(out, n)
		}
	}
	return out
}

// Intent ⑤「构建失败可能在旁边留下临时目录，失败路径也清干净」, 测什么「⑤构建中途失败后不留临时目录」.
// Oracle: the judge first — the entries of a directory before and after,
// with a .release-new-x put there by hand in between, report exactly that
// entry (a known positive: the comparison does see a leftover). Then
// builds that fail part way: variant bdbrokenwin (every program compiles
// but the root for Windows, the last system built), variant tainted (all
// eight compile, the scan refuses), variant bdbeta (all compile, the
// version has a suffix). Into the fixed release directory, which holds an
// earlier release: the command fails, the fixed directory holds the earlier
// release as before, nothing new appears in its parent (no .release-new-*,
// no .release-old-*, nothing else), nothing new in the tool's TMPDIR. With
// --out naming a directory not there yet: the command fails and leaves no
// such directory, nothing new in its parent, nothing new in TMPDIR. The
// plain module with --out in the same table builds (the control: the
// refusal is the failing part's, and --out itself works).
//
//mingos:tier 2
func TestBuildThatFailsPartWayLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	t.Run("the judge sees a leftover", func(t *testing.T) {
		dir := t.TempDir()
		before := bdEntries(t, dir)
		if err := os.Mkdir(filepath.Join(dir, ".release-new-x"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := bdAppeared(before, bdEntries(t, dir)); !slices.Equal(got, []string{".release-new-x"}) {
			t.Fatalf("the comparison of entries reports %q; want [.release-new-x]", got)
		}
	})
	for _, row := range []struct {
		variant string
		out     bool
		code    string // "": the build must succeed
	}{
		{"bdbrokenwin", false, "build_failed"},
		{"tainted", false, "forbidden_content"},
		{"bdbeta", false, "build_failed"},
		{"bdbrokenwin", true, "build_failed"},
		{"tainted", true, "forbidden_content"},
		{"plain", true, ""},
	} {
		name := row.variant + map[bool]string{false: " into the fixed directory", true: " with --out"}[row.out]
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, row.variant)
			env := w.env("TMPDIR=" + w.tmp)
			tmpBefore := bdEntries(t, w.tmp)
			target := w.releaseDir()
			args := []string{"build", w.seed.head}
			var before map[string][]byte
			if row.out {
				target = filepath.Join(w.root, "runner-temp", "release")
				if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--out", target)
			} else {
				w.write(filepath.Join(target, "mingos_darwin_arm64"), "an earlier release\n")
				w.write(filepath.Join(target, sumsName), strings.Repeat("3", 64)+"  mingos_darwin_arm64\n")
				before = dirFiles(t, target)
			}
			parentBefore := bdEntries(t, filepath.Dir(target))

			r := w.run(env, args...)
			if row.code == "" {
				r.ok(t)
				bdCheckRelease(t, target, w.seed.head)
				return
			}
			if r.code == 0 {
				t.Fatalf("build of variant %s succeeded; want it refused with %s\nstdout: %s", row.variant, row.code, r.stdout)
			}
			r.errorObject(t, row.code)
			if row.out {
				if exists(target) {
					t.Errorf("a failed build --out left %s behind (holding %q)", target, bdEntries(t, target))
				}
			} else {
				after := dirFiles(t, target)
				if !slices.Equal(names(after), names(before)) {
					t.Errorf("a failed build left the fixed release directory holding %q; want the earlier %q", names(after), names(before))
				}
				for n, b := range before {
					if !bytes.Equal(after[n], b) {
						t.Errorf("a failed build changed %s in the fixed release directory", n)
					}
				}
			}
			if got := bdAppeared(parentBefore, bdEntries(t, filepath.Dir(target))); len(got) != 0 {
				t.Errorf("a failed build left %q beside %s", got, target)
			}
			if got := bdAppeared(tmpBefore, bdEntries(t, w.tmp)); len(got) != 0 {
				t.Errorf("a failed build left %q in its TMPDIR %s", got, w.tmp)
			}
		})
	}
}

// Intent 测什么「这一版就是 v0.1.0」:「标签是 `v` 加两个程序的 `--version`，没有后缀；两个不一致 → 拒」;
// 他要什么「每次发版抬中间那位、只修错抬最后一位，不加 -beta 后缀」. The tag is what build reports
// (the release workflow hands it to the step that makes the draft).
// Oracle: the plain module builds with tag v and the version its source
// carries; variant rtnext (both programs another version) with that one's
// tag — the tag follows the version the programs carry, not a constant;
// variant bdbeta (both with a -beta suffix) is refused with build_failed;
// variant bdsplit (the installer's version not the root's) is refused with
// build_failed. A refused build leaves the
// fixed release directory, which holds an earlier release, as before.
//
//mingos:tier 2
func TestBuildTagIsVPlusTheProgramsVersionWithoutASuffix(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		variant, tag, code string
	}{
		{"plain", "v" + rtVersion(t), ""},
		{"rtnext", "v" + rtNextVersion, ""},
		{"bdbeta", "", "build_failed"},
		{"bdsplit", "", "build_failed"},
	} {
		t.Run(row.variant, func(t *testing.T) {
			w := newWorld(t, row.variant)
			w.write(filepath.Join(w.releaseDir(), "mingos_darwin_arm64"), "an earlier release\n")
			before := dirFiles(t, w.releaseDir())
			r := w.run(w.env(), "build", w.seed.head)
			if row.code == "" {
				if tag := str(t, r.ok(t), "tag"); tag != row.tag {
					t.Errorf("build of %s reports tag %s; want %s", row.variant, tag, row.tag)
				}
				return
			}
			if r.code == 0 {
				t.Fatalf("build of variant %s succeeded; want it refused with %s\nstdout: %s", row.variant, row.code, r.stdout)
			}
			r.errorObject(t, row.code)
			after := dirFiles(t, w.releaseDir())
			if !slices.Equal(names(after), names(before)) || !bytes.Equal(after["mingos_darwin_arm64"], before["mingos_darwin_arm64"]) {
				t.Errorf("a refused build changed the fixed release directory: %q", names(after))
			}
		})
	}
}
