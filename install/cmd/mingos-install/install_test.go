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
// home's own entries must be left as they were.
//
//mingos:tier 2
func TestFirstInstallPutsEveryPieceInPlaceAndTheRootReportsTheInstalledCommit(t *testing.T) {
	rel := built(t, "A")
	for _, furnished := range []bool{false, true} {
		name := "bare home: no programs or components directory yet"
		if furnished {
			name = "lived-in home: both directories there, with agy and another component"
		}
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			if furnished {
				w.furnish()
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
			if rc.MinReaderVersion != receipt.FormatVersion || rc.MinWriterVersion != receipt.FormatVersion {
				t.Errorf("install record versions %d, %d; want %d, %d", rc.MinReaderVersion, rc.MinWriterVersion, receipt.FormatVersion, receipt.FormatVersion)
			}
			if rc.Source != src || rc.Commit != rel.commit || rc.Pending != nil {
				t.Errorf("install record source %q, commit %q, pending %+v; want %q, %q and nothing in flight", rc.Source, rc.Commit, rc.Pending, src, rel.commit)
			}
			roles := map[receipt.Role]receipt.File{}
			for _, f := range rc.Files {
				roles[f.Role] = f
			}
			for role, p := range w.installed() {
				f, ok := roles[role]
				switch {
				case !ok:
					t.Errorf("install record lists no %s file", role)
				case f.Path != p:
					t.Errorf("install record: %s at %q; want %q", role, f.Path, p)
				case f.SHA256 != sha(w.read(p)):
					t.Errorf("install record: %s fingerprint %s is not the file's (%s)", role, f.SHA256, sha(w.read(p)))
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
			if furnished && claim["other"] != "other" {
				t.Errorf("mingos --help lost the other component's word: %v", claim)
			}
			if len(broken) != 0 {
				t.Errorf("mingos --help lists broken manifests: %s", broken)
			}
		})
	}
}

// Intent 测什么「提交一行根的改动、编好再敲 `mingos install`」:「固定发布目录换成新提交编的那一份后，经根
// 跑不带 `--from` 的 `mingos install` → 两个程序都换新、目标文件身份变了（改名替换、不是原地写）、安装记
// 录写新版、回显来源」; 怎么做「升级由已装的旧代码执行」.
// Oracle: release B's bytes and commit; the files' identity (device and
// inode) before and after; the record; the source echoed as the fixed
// directory, taken from the record. The installer that answers is the one
// installed from A, so the output carries A's commit.
//
//mingos:tier 2
func TestInstallWithoutFromTakesTheRecordedSourceAndReplacesBothPrograms(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	w.furnish()
	copyDir(t, a.dir, w.fixedRelease())
	w.firstInstall(w.fixedRelease())
	rootID, installerID := ident(t, w.rootPath()), ident(t, w.installerPath())

	if err := os.RemoveAll(w.fixedRelease()); err != nil {
		t.Fatal(err)
	}
	copyDir(t, b.dir, w.fixedRelease())
	obj := w.rootRun(w.env(), "install").outcome(t, "installed")
	identity(t, obj, a.commit)
	src := field[struct {
		Path string `json:"path"`
		From string `json:"from"`
	}](t, obj, "source")
	if src.Path != w.fixedRelease() || src.From != "receipt" {
		t.Errorf("source echoed as %+v; want path %s from the receipt", src, w.fixedRelease())
	}
	w.hasVersion(b)
	if ident(t, w.rootPath()) == rootID || ident(t, w.installerPath()) == installerID {
		t.Errorf("a program kept its identity across the upgrade: it was written in place, not renamed into place")
	}
	if rc := w.readReceipt(); rc.Source != w.fixedRelease() {
		t.Errorf("install record source %q; want %q", rc.Source, w.fixedRelease())
	}
	w.noTempFiles()
}

// Intent 测什么「提交一行根的改动…」:「`--from` 另一个目录时装它并改记来源；装一个更早的提交也换上」; 怎么做
// 「换不换只看提交号与已装的同不同，不分新旧」.
// Oracle: release A's bytes and commit after B was installed; the source
// echoed as given on the command line and recorded.
//
//mingos:tier 2
func TestInstallFromAnotherDirectoryInstallsItEvenAnEarlierCommitAndRecordsIt(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	copyDir(t, b.dir, w.fixedRelease())
	w.firstInstall(w.fixedRelease())
	other := copyRelease(t, a)

	obj := w.rootRun(w.env(), "install", "--from", other).outcome(t, "installed")
	src := field[struct {
		Path string `json:"path"`
		From string `json:"from"`
	}](t, obj, "source")
	if src.Path != other || src.From != "option" {
		t.Errorf("source echoed as %+v; want path %s from the option", src, other)
	}
	w.hasVersion(a)
	if rc := w.readReceipt(); rc.Source != other {
		t.Errorf("install record source %q; want the new source %q", rc.Source, other)
	}
}

// Intent 测什么「提交一行根的改动…」:「没记录又没给 `--from` 时报运行期错、提示里是固定发布目录里那条首装命
// 令」; 怎么做「首装就是直接起发布目录里的安装程序：`<发布目录>/mingos-install_darwin_arm64 install
// --from <发布目录>`」.
// Oracle: the code no_source; the hint holds that command for this world's
// fixed release directory (the cache base's mingos/release), spelled out
// here; nothing is written but the lock.
//
//mingos:tier 2
func TestInstallWithNoRecordAndNoFromIsARuntimeErrorPointingAtTheFirstInstall(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src := copyRelease(t, rel)
	before := w.snap()
	obj := w.run(installerIn(src), w.env(), "install").errorObject(t, "no_source")
	want := filepath.Join(w.fixedRelease(), relName(installerProg)) + " install --from " + w.fixedRelease()
	if h := str(t, obj, "hint"); !strings.Contains(h, want) {
		t.Errorf("hint %q; want it to hold the first install command %q", h, want)
	}
	w.sameAs(w.withoutLock(before), w.withoutLock(w.snap()), "an install refused for want of a source wrote")
}

// Intent 测什么「同一版再装一次，什么都不动、报本已达成」:「退 0、四样文件的身份与修改时间都不变」; 怎么做
// 「全部已是这一版时退 0、报本已达成、不碰任何文件」.
// Oracle: the outcome already_installed, and the whole home — the four
// files with it — unchanged in identity, time and content (the lock file is
// the one entry left out). Both ways in: the release's installer with
// --from, and the installed root without it.
//
//mingos:tier 2
func TestInstallingTheSameVersionAgainTouchesNothing(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	copyDir(t, rel.dir, w.fixedRelease())
	w.firstInstall(w.fixedRelease())
	for name, run := range map[string]func() result{
		"release installer with --from": func() result {
			return w.run(installerIn(w.fixedRelease()), w.env(), "install", "--from", w.fixedRelease())
		},
		"installed root without --from": func() result { return w.rootRun(w.env(), "install") },
	} {
		t.Run(name, func(t *testing.T) {
			w := w.with(t)
			before := w.snap()
			run().outcome(t, "already_installed")
			w.sameAs(w.withoutLock(before), w.withoutLock(w.snap()), "installing the installed version again changed files")
		})
	}
}

// Intent 测什么「它守命令接口的那套规矩」:「`install --dry-run` 前后假家目录的目录树完全一致、列出要写的路
// 径」; 怎么做「`install --dry-run` 列出要写的路径、零写入：不取锁、不建目录」.
// Oracle: the whole home unchanged — the lock file included; the list holds
// the root, the installer, the manifest, the record and the lock, all in
// the home, and every path it lists exists once the real install has run
// (it lists nothing that is not then written).
//
//mingos:tier 2
func TestDryRunListsThePathsItWouldWriteAndWritesNothing(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src := copyRelease(t, rel)
	before := w.snap()
	obj := w.run(installerIn(src), w.env(), "install", "--dry-run", "--from", src).outcome(t, "installed")
	if !flag(t, obj, "dry_run") {
		t.Errorf("a --dry-run output without dry_run true")
	}
	w.sameAs(before, w.snap(), "install --dry-run wrote")
	writes := field[[]string](t, obj, "writes")
	for _, must := range []string{w.rootPath(), w.installerPath(), w.manifestPath(), w.receiptPath(), w.lockPath()} {
		if !slices.Contains(writes, must) {
			t.Errorf("--dry-run does not list %s among %q", must, writes)
		}
	}
	w.firstInstall(src)
	for _, p := range writes {
		if !strings.HasPrefix(p, w.home+string(filepath.Separator)) {
			t.Errorf("--dry-run lists %s, outside the home", p)
		} else if !exists(p) {
			t.Errorf("--dry-run listed %s, which the install did not write", p)
		}
	}
}

// Intent 测什么「两条路只差程序从哪来」:「发布目录设成只读也照装，不往里写任何东西」.
// Oracle: the release directory and its files made read-only; the install
// succeeds with A in place, and the directory is unchanged entry for entry.
//
//mingos:tier 2
func TestAReadOnlyReleaseDirectoryInstallsAndIsLeftUnwritten(t *testing.T) {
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
	before := snapshot(src)
	w.firstInstall(src)
	w.hasVersion(rel)
	w.sameAs(before, snapshot(src), "the install wrote into the release directory")
}

// Intent 测什么「它守命令接口的那套规矩」:「经根转交时转交层数与约定版本两个变量被读出并不传给它起的子进程，直
// 接起时两个变量都不在照样装成」(the direct half: every first install in these
// tests). Oracle: a release whose root logs, on --version, the environment
// the kernel handed it — the installer runs it there to check it starts
// (怎么做「起得来（在临时文件上跑 `--version`…）」); forwarded by the installed
// root, which sets both variables (the root's own tests show it does), the
// install succeeds and no logged environment holds either variable. Sanity:
// the probe logged at least one environment.
//
//mingos:tier 2
func TestTheDispatchVariablesAreTakenAndNotHandedToWhatTheInstallerStarts(t *testing.T) {
	a, probe := built(t, "A"), built(t, "probe-env")
	w := newWorld(t)
	w.firstInstall(copyRelease(t, a))
	log := probeLog("probe-env")
	_ = os.Remove(log)
	src := copyRelease(t, probe)
	w.rootRun(w.env(), "install", "--from", src).outcome(t, "installed")
	data, err := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if err != nil || len(lines) == 0 || lines[0] == "" {
		t.Fatalf("the probe root's --version never ran (log %s: %v): the installer did not start the program it installs", log, err)
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "error:") {
			t.Fatalf("the probe could not read its environment: %s", line)
		}
		for _, v := range []string{contract.EnvDepth + "=", contract.EnvVersion + "="} {
			if strings.Contains(line, v) {
				t.Errorf("a process the installer started got %s…: %s", v, line)
			}
		}
	}
}
