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

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/receipt"
	"github.com/mingosx/mingos/root/contract"
)

// Intent 测什么「他终端里敲 `mingos --help`、`mingos --version` 有反应，报出的提交号就是这次装的那一
// 版」「它自己也是一个组件」「`mingos --help` 里列着 `install`、`uninstall`」:「假家目录里首装，经装好的根
// 跑 `--version`，恰一份 JSON、提交号等于发布物的提交号、`modified` 为假」「首装后根、安装程序、登记、安
// 装记录各就各位；经根跑 `--help`，两个词都归安装组件、坏清单为空；组件目录与程序目录都不存在、或都已存在
// 两种状态下首装都成；登记只有三个字段」([裁] 2026-12-16 00:51 ①: exactly the four keys of
// the manifest format, none more); 「直接起时两个变量都不在照样装成」 (this run starts
// the installer directly, with neither dispatch variable).
// Oracle: the places of 怎么做「落点」 written out by hand; the release's own
// bytes and commit; the root's manifest format, read with its owner's
// decoder; the root's real help. The record is checked against the files
// actually there (its fingerprints recomputed here) and against the home
// before the install (every directory it says it created was absent, and
// every directory that appeared — but the lock's — is listed). A furnished
// home's own entries must be left as they were. Three homes: nothing below
// .local; the real machine's shape (agy in .local/bin, another program in
// .local/share, no mingos directory); and both directories there first,
// another component's manifest in the components directory.
func TestFirstInstallPutsEveryPieceInPlaceAndTheRootReportsTheInstalledCommit(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	for _, shape := range []string{"bare home", "the real machine's shape", "another component there first"} {
		furnished, other := shape != "bare home", shape == "another component there first"
		t.Run(shape, func(t *testing.T) {
			w := newWorld(t)
			if furnished {
				w.furnish()
			}
			if other {
				w.otherComponent()
			}
			src := copyRelease(t, rel)
			before := w.snap()
			obj := w.firstInstall(src).outcome(t, "installed")
			identity(t, obj, rel.commit)

			for p, want := range map[string][]byte{w.rootPath(): rel.files[relName(rootProg)], w.installerPath(): rel.files[relName(installerProg)]} {
				info, err := os.Stat(p)
				if err != nil {
					t.Errorf("%s not installed: %v", p, err)
					continue
				}
				if info.Mode().Perm()&0o111 == 0 {
					t.Errorf("%s is not executable (%s)", p, info.Mode())
				}
				if !bytes.Equal(w.read(p), want) {
					t.Errorf("%s is not the release's program byte for byte", p)
				}
			}

			raw := w.read(w.manifestPath())
			var keys map[string]json.RawMessage
			if err := json.Unmarshal(raw, &keys); err != nil {
				t.Fatalf("install.json: %v\n%s", err, raw)
			}
			got := slices.Sorted(func(yield func(string) bool) {
				for k := range keys {
					if !yield(k) {
						return
					}
				}
			})
			if want := []string{"min_reader_version", "min_writer_version", "program", "words"}; !slices.Equal(got, want) {
				t.Errorf("install.json holds the keys %q; want exactly %q", got, want)
			}
			m, err := contract.Decode(raw)
			if err != nil {
				t.Fatalf("install.json is refused by the root's contract: %v\n%s", err, raw)
			}
			if m.Program != w.installerPath() {
				t.Errorf("install.json program %q; want %q", m.Program, w.installerPath())
			}
			var words []string
			for _, word := range m.Words {
				words = append(words, word.Name)
				if strings.TrimSpace(word.Description) == "" {
					t.Errorf("install.json: word %q has no description", word.Name)
				}
			}
			if slices.Sort(words); !slices.Equal(words, []string{"install", "uninstall"}) {
				t.Errorf("install.json claims %q; want install and uninstall", words)
			}

			rc := w.readReceipt()
			if rc.MinReaderVersion != 2 || rc.MinWriterVersion != 2 { // intent 2026-12-26 干净的开局「两个版本数（都抬到 2）」
				t.Errorf("install record versions %d, %d; want 2, 2", rc.MinReaderVersion, rc.MinWriterVersion)
			}
			if rc.Commit != rel.commit || rc.Pending != nil {
				t.Errorf("install record commit %q, pending %+v; want %q and nothing in flight", rc.Commit, rc.Pending, rel.commit)
			}
			for _, p := range w.installed() {
				if !slices.ContainsFunc(rc.Files, func(f receipt.File) bool { return f.Path == p && f.SHA256 == sha(w.read(p)) }) {
					t.Errorf("install record lists no %s with the file's fingerprint: %+v", p, rc.Files)
				}
			}
			if len(rc.Files) != 3 {
				t.Errorf("install record lists %d files; want the root, the installer and the manifest", len(rc.Files))
			}
			after := w.snap()
			for _, d := range rc.Dirs {
				if _, was := before[d]; was {
					t.Errorf("install record says it created %s, which was there before", d)
				}
			}
			for p, v := range w.withoutLock(after) {
				if _, was := before[p]; !was && strings.HasPrefix(v, "d") && !slices.Contains(rc.Dirs, p) {
					t.Errorf("directory %s appeared but the install record does not list it among those it created (%q)", p, rc.Dirs)
				}
			}
			for _, line := range diff(before, after) {
				if !strings.HasPrefix(line, "added ") {
					t.Errorf("first install touched what was there: %s", line)
				}
			}
			entries, _ := os.ReadDir(w.bin())
			var inBin []string
			for _, e := range entries {
				if _, was := before[filepath.Join(w.bin(), e.Name())]; !was {
					inBin = append(inBin, e.Name())
				}
			}
			if !slices.Equal(inBin, []string{"mingos"}) {
				t.Errorf("new in %s: %q; want only mingos (the installer stays off PATH)", w.bin(), inBin)
			}

			if c := w.rootVersion(); c != rel.commit {
				t.Errorf("mingos --version reports commit %q; want the release's %q", c, rel.commit)
			}
			hw, broken := w.rootHelp()
			claim := map[string]string{}
			for _, x := range hw {
				claim[x.Name] = x.Component
			}
			if claim["install"] != "install" || claim["uninstall"] != "install" {
				t.Errorf("mingos --help: install claimed by %q, uninstall by %q; want both by the component install", claim["install"], claim["uninstall"])
			}
			if other && claim["other"] != "other" {
				t.Errorf("mingos --help lost the other component's word: %v", claim)
			}
			if len(broken) != 0 {
				t.Errorf("mingos --help lists broken manifests: %s", broken)
			}
		})
	}
}

// Intent 2026-12-26 怎么做「这是唯一入口」「不带 `--from`、发布目录坏了的提示指向安装那一行」: an
// install that has nothing sound to install from says how to get it, and
// that is README's install line — nothing about a directory to build.
// Oracle: by hand per row, the code and README's line in the hint; the
// world as before.
func TestAnInstallWithNothingSoundToInstallFromHintsTheInstallLine(t *testing.T) {
	t.Parallel()
	a := built(t, "A")
	for _, r := range []struct {
		name, code string
		run        func(t *testing.T, w *world) func() result
	}{
		{"no --from on a fresh home", "no_source", func(t *testing.T, w *world) func() result {
			src := copyRelease(t, a)
			return func() result { return w.run(installerIn(src), w.env(), "install") }
		}},
		{"--from a directory that is not there", "no_source", func(t *testing.T, w *world) func() result {
			src := copyRelease(t, a)
			return func() result {
				return w.run(installerIn(src), w.env(), "install", "--from", filepath.Join(w.aux, "no-such-release"))
			}
		}},
		{"a release with a byte changed", "release_damaged", func(t *testing.T, w *world) func() result {
			src := copyRelease(t, a)
			root := filepath.Join(src, relName(rootProg))
			w.writeBytes(root, flipLast(w.read(root)), 0o755)
			return func() result { return w.run(installerIn(src), w.env(), "install", "--from", src) }
		}},
		{"a release without this system's root", "release_unexpected", func(t *testing.T, w *world) func() result {
			src := copyRelease(t, a)
			if err := os.Remove(filepath.Join(src, relName(rootProg))); err != nil {
				t.Fatal(err)
			}
			if err := writeSums(src); err != nil {
				t.Fatal(err)
			}
			return func() result { return w.run(installerIn(src), w.env(), "install", "--from", src) }
		}},
		{"a release whose root does not start", "release_wont_start", func(t *testing.T, w *world) func() result {
			src := copyRelease(t, built(t, "root-exit"))
			return func() result { return w.run(installerIn(src), w.env(), "install", "--from", src) }
		}},
	} {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t)
			run := r.run(t, w)
			before := w.snap()
			obj := run().errorObject(t, r.code)
			if h := str(t, obj, "hint"); !strings.Contains(h, installLine) {
				t.Errorf("hint %q; want it to hold README's install line %q", h, installLine)
			}
			w.sameAs(before, w.snap(), "a refused install wrote")
		})
	}
}

// Intent 测什么「同一版再装一次，什么都不动、报本已达成」:「退 0、四样文件的身份与修改时间都不变」; 怎么做
// 「全部已是这一版时退 0、报本已达成、不碰任何文件」.
// Oracle: the outcome already_installed, and the whole home — the four
// files with it — with TMPDIR and the working directory unchanged in
// identity, time and content, directory times included, so a file written
// and removed again shows (the lock file, and directories made for it by
// this run, are left out). Whichever directory holds the release.
func TestInstallingTheSameVersionAgainTouchesNothing(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src, again := copyRelease(t, rel), copyRelease(t, rel)
	w.firstInstall(src)
	for name, run := range map[string]func() result{
		"release installer with --from": func() result {
			return w.run(installerIn(src), w.env(), "install", "--from", src)
		},
		// Intent 2026-12-26「同一版再跑一次，一个字节不动」: the install line downloads
		// into a new directory each time.
		"the same release in another directory": func() result {
			return w.run(installerIn(again), w.env(), "install", "--from", again)
		},
		"dry run of the installed version": func() result {
			return w.run(installerIn(src), w.env(), "install", "--dry-run", "--from", src)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := w.with(t)
			before := w.snapStrict()
			obj := run().outcome(t, "already_installed")
			w.sameButLock(before, w.snapStrict(), "installing the installed version again changed files")
			// Code review r1 中2; 开发标准「3.8」「3.5」「3.3」: writes is a list, and
			// with this version installed nothing is written: empty, never
			// null or absent.
			if raw := strings.TrimSpace(string(obj["writes"])); raw != "[]" {
				t.Errorf("writes is %q; want [] — nothing is written", raw)
			}
		})
	}
}

// Intent 测什么「它守命令接口的那套规矩」:「`install --dry-run` 前后假家目录的目录树完全一致、列出要写的路
// 径」; 怎么做「`install --dry-run` 列出要写的路径、零写入：不取锁、不建目录」.
// Oracle: the home, TMPDIR and working directory unchanged to the last
// entry, directory times and the lock file included; on a first install the
// list is complete — every entry the real install then adds to the home
// (files, the directories it makes, the lock and its directories) is on it
// — and holds nothing the install does not write. On an installed home
// (A, dry run of B) the list holds the two programs and the record.
func TestDryRunListsThePathsItWouldWriteAndWritesNothing(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	t.Run("first install", func(t *testing.T) {
		w := newWorld(t)
		w.furnish()
		src := copyRelease(t, a)
		before, strict := w.snap(), w.snapStrict()
		obj := w.run(installerIn(src), w.env(), "install", "--dry-run", "--from", src).outcome(t, "installed")
		if !flag(t, obj, "dry_run") {
			t.Errorf("a --dry-run output without dry_run true")
		}
		w.sameAs(strict, w.snapStrict(), "install --dry-run wrote")
		writes := field[[]string](t, obj, "writes")
		w.firstInstall(src)
		temporary := map[string]bool{layout.TempName(w.receiptPath()): true}
		for _, p := range w.installed() {
			temporary[layout.TempName(p)] = true
		}
		for _, p := range writes {
			if !strings.HasPrefix(p, w.home+string(filepath.Separator)) {
				t.Errorf("--dry-run lists %s, outside the home", p)
			} else if _, was := before[p]; was {
				t.Errorf("--dry-run lists %s, which was there before and is not the install's to write", p)
			} else if !exists(p) && !temporary[p] {
				t.Errorf("--dry-run listed %s, which the install did not write", p)
			}
		}
		for p := range w.snap() {
			if _, was := before[p]; !was && !slices.Contains(writes, p) {
				t.Errorf("the install wrote %s, which --dry-run did not list (%q)", p, writes)
			}
		}
	})
	t.Run("upgrade", func(t *testing.T) {
		w := newWorld(t)
		w.furnish()
		w.firstInstall(copyRelease(t, a))
		src := copyRelease(t, b)
		strict := w.snapStrict()
		obj := w.run(w.installerPath(), w.env(), "install", "--dry-run", "--from", src).outcome(t, "installed")
		w.sameAs(strict, w.snapStrict(), "install --dry-run on an installed home wrote")
		writes := field[[]string](t, obj, "writes")
		for _, must := range []string{w.rootPath(), w.installerPath(), w.receiptPath()} {
			if !slices.Contains(writes, must) {
				t.Errorf("--dry-run of an upgrade does not list %s among %q", must, writes)
			}
		}
	})
}

// Intent 测什么「两条路只差程序从哪来」:「发布目录设成只读也照装，不往里写任何东西」.
// Oracle: the release directory and its files made read-only; the install
// succeeds with A in place, and the directory is unchanged entry for entry.
func TestAReadOnlyReleaseDirectoryInstallsAndIsLeftUnwritten(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	w := newWorld(t)
	src := copyRelease(t, rel)
	entries, _ := os.ReadDir(src)
	for _, e := range entries {
		if err := os.Chmod(filepath.Join(src, e.Name()), 0o555); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(src, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(src, 0o755) })
	before := snapshotWith(true, src)
	w.firstInstall(src)
	w.hasVersion(rel)
	w.sameAs(before, snapshotWith(true, src), "the install wrote into the release directory")
}

// Intent 2026-12-26 干净的开局 测什么「固定放在家目录下同一个位置」:「设了两个 XDG 变量 → 装、更新、卸都在原处，变量指
// 的目录不出现」. Oracle: the places of the harness, written out; the update
// and the uninstall go through the installed root, which has to find its
// component under the same variables; the home as before afterwards.
func TestTheXDGVariablesMoveNothing(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	w.furnish()
	elsewhere := filepath.Join(w.base, "xdg")
	env := w.env("XDG_DATA_HOME="+filepath.Join(elsewhere, "data"), "XDG_CACHE_HOME="+filepath.Join(elsewhere, "cache"))
	first, next := copyRelease(t, a), copyRelease(t, b)
	before := w.snap()
	w.run(installerIn(first), env, "install", "--from", first).outcome(t, "installed")
	w.hasVersion(a)
	if !exists(w.lockPath()) {
		t.Errorf("the lock is not at %s", w.lockPath())
	}
	w.rootRun(env, "install", "--from", next).outcome(t, "installed")
	w.hasVersion(b)
	w.rootRun(env, "uninstall").outcome(t, "uninstalled")
	w.sameAfterUninstall(before, w.snap(), "after uninstall the home differs from before the install")
	if exists(elsewhere) {
		t.Errorf("%s was made: the variables were followed", elsewhere)
	}
}

// Intent 怎么做「发布目录里放裸程序…外加一份 `SHA256SUMS`（`shasum -a 256` 的格式…）」「完整
// （`SHA256SUMS` 那一行对得上）」; 「开发机上的发布目录…由主会话…重编、整份换掉」: a directory
// built by hand holds more than this machine's two programs. Oracle: release
// A with programs and lines for two other platforms, a .DS_Store that no line
// covers, and a stale line for SHA256SUMS itself (what `shasum -a 256 *` run
// again over the directory leaves) — only this platform's two lines are
// checked, so the install succeeds with A in place.
func TestAReleaseDirectoryHoldingMoreThanThisPlatformInstalls(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	w := newWorld(t)
	src := copyRelease(t, rel)
	// Two platforms other than this machine's (first run on the hosted
	// linux/amd64 machine: a fixed linux_amd64 there overwrote this
	// platform's own installer with a fake); names written out by hand.
	others := 0
	for _, p := range []string{"linux_amd64", "windows_amd64", "darwin_arm64", "linux_arm64"} {
		if p == plat || others == 2 {
			continue
		}
		others++
		ext := ""
		if strings.HasPrefix(p, "windows_") {
			ext = ".exe"
		}
		for _, prog := range []string{rootProg, installerProg} {
			name := prog + "_" + p + ext
			w.writeFile(filepath.Join(src, name), "a build for another platform: "+name+"\n", 0o755)
		}
	}
	if err := writeSums(src); err != nil {
		t.Fatal(err)
	}
	sums := w.read(filepath.Join(src, sumsName))
	stale := []byte(sha([]byte("an older SHA256SUMS\n")) + "  " + sumsName + "\n")
	w.writeBytes(filepath.Join(src, sumsName), append(sums, stale...), 0o644)
	w.writeFile(filepath.Join(src, ".DS_Store"), "Finder's\n", 0o644)
	w.firstInstall(src)
	w.hasVersion(rel)
}
