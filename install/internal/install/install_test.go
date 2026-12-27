package install

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// put installs rel, which must go through, and checks that all three files
// are its.
func put(t *testing.T, c Config, rel release.Release) {
	t.Helper()
	if _, err := Install(c.of(rel.Commit), rel); err != nil {
		t.Fatal(err)
	}
	holdsAll(t, c, rel)
}

// holdsAll checks that both programs are rel's and that the manifest is the
// one of its installer, in this home.
func holdsAll(t *testing.T, c Config, rel release.Release) {
	t.Helper()
	holds(t, c.command(), rel.Files["mingos"])
	holds(t, c.installer(), rel.Files["mingos-install"])
	data, err := os.ReadFile(c.manifest())
	if err != nil {
		t.Fatal(err)
	}
	m, bad := contract.Decode(data)
	if bad != nil || m.Program != c.installer() || len(m.Words) != 1 || m.Words[0].Description != wordOf(rel.Commit) {
		t.Fatalf("the manifest %s (%v); want %s and the word of %s", data, bad, c.installer(), rel.Commit)
	}
}

func holds(t *testing.T, path string, want []byte) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%s holds %.80q (%v); want %.80q", path, got, err, want)
	}
}

// words are the two that change a home, install putting the release in place.
var words = map[string]func(Config, release.Release) (Outcome, error){
	"install": func(c Config, rel release.Release) (Outcome, error) {
		r, err := Install(c.of(rel.Commit), rel)
		return r.Outcome, err
	},
	"uninstall": func(c Config, _ release.Release) (Outcome, error) {
		r, err := Uninstall(c)
		return r.Outcome, err
	},
}

// Intent 2026-12-26 干净的开局 测什么「正在跑的旧程序不被原地改写」:「更新之后，旧文件的内容没变」. Oracle: a second
// name for each installed program, as a running process holds on to its file:
// after an update that name still holds the old bytes.
func TestAnUpdateDoesNotWriteIntoTheOldPrograms(t *testing.T) {
	c := homeIn(t, t.TempDir())
	a := releaseOf("A")
	put(t, c, a)
	aside := t.TempDir()
	old := map[string][]byte{c.command(): a.Files["mingos"], c.installer(): a.Files["mingos-install"]}
	for path := range old {
		if err := os.Link(path, filepath.Join(aside, filepath.Base(path))); err != nil {
			t.Fatal(err)
		}
	}
	put(t, c, releaseOf("B"))
	for path, data := range old {
		holds(t, filepath.Join(aside, filepath.Base(path)), data)
	}
}

// Intent 2026-12-27 搬进一个文件夹 测什么「已是最新的再贴一次」:「一个字节不写」; 怎么做「三个内容都相同就答已装好、什么都
// 不写」 (the old files Windows moves aside: script_windows_test.go in
// cmd/mingos-install). Oracle: already_installed, and nothing below the home
// written, removed or made: every file the same one, every time as it was,
// a directory's too, which a file put there and taken away again moves.
// Files only their owner may run, as a umask of 077 leaves them, lost
// nothing.
func TestTheSameReleaseAgainWritesNothing(t *testing.T) {
	for name, then := range map[string]func(t *testing.T, path string){
		"just installed": func(*testing.T, string) {},
		"its owner's alone": func(t *testing.T, path string) {
			info, err := os.Stat(path)
			if err == nil {
				err = os.Chmod(path, info.Mode()&0o700)
			}
			if err != nil {
				t.Fatal(err)
			}
		},
		"beside what a stopped run left": func(t *testing.T, path string) {
			write(t, layout.TempName(path), "half a fi")
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			c := homeIn(t, dir)
			put(t, c, releaseOf("A"))
			for _, path := range c.files() {
				then(t, path)
			}
			before := tree(t, dir)
			outcome, err := words["install"](c, releaseOf("A"))
			if err != nil || outcome != AlreadyInstalled {
				t.Errorf("got %q, %v; want %q", outcome, err, AlreadyInstalled)
			}
			after := tree(t, dir)
			sameTree(t, before, after)
			for p, was := range before {
				if is, there := after[p]; there && (!os.SameFile(was.info, is.info) || !was.info.ModTime().Equal(is.info.ModTime())) {
					t.Errorf("%s was written", p)
				}
			}
		})
	}
}

// Intent 2026-12-27 搬进一个文件夹 测什么「这一版把 `~/.mingos/` 整个删掉」:「全没了、安装程序坏了、登记坏了，三行一张
// 表 → 再贴就好；直接卸也卸净」. Oracle: an installed home with one thing gone or
// broken; whichever line comes next goes through, and after an uninstall the
// home is as before the install.
func TestWhatIsBrokenOrGoneIsPutRightByTheNextLine(t *testing.T) {
	half := func(path string) error {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		return os.Truncate(path, info.Size()/2)
	}
	for name, harm := range map[string]func(Config) error{
		"everything but the command gone": func(c Config) error {
			return os.RemoveAll(c.own())
		},
		"the installer cut short": func(c Config) error { return half(c.installer()) },
		"the manifest cut short":  func(c Config) error { return half(c.manifest()) },
		"the installer gone":      func(c Config) error { return os.Remove(c.installer()) },
		"the manifest gone":       func(c Config) error { return os.Remove(c.manifest()) },
		"the command gone":        func(c Config) error { return os.Remove(c.command()) },
	} {
		for line, paste := range lines {
			t.Run(name+", then "+line, func(t *testing.T) {
				dir := t.TempDir()
				c := homeIn(t, dir)
				before := tree(t, dir)
				put(t, c, releaseOf("B"))
				if err := harm(c); err != nil {
					t.Fatal(err)
				}
				paste(t, c)
				if r, err := Uninstall(c); err != nil || r.Outcome != Uninstalled {
					t.Errorf("uninstall: %q, %v; want %q", r.Outcome, err, Uninstalled)
				}
				sameTree(t, before, tree(t, dir))
			})
		}
	}
}

// Intent 2026-12-27 搬进一个文件夹 测什么「程序还在就不许报已卸载」:「家目录搬过、复制过 → 照 README 那两行装、卸都成，旧家
// 不动」. Oracle: a home that is now at another path, moved there or copied,
// its manifest naming the installer of the old one. An install leaves a
// manifest naming this home's; an uninstall leaves nothing; and the home it
// came from stays as the move left it.
func TestAHomeAtAnotherPathIsLikeAnyOther(t *testing.T) {
	for name, move := range map[string]func(from, to string) error{
		"moved":  os.Rename,
		"copied": func(from, to string) error { return os.CopyFS(to, os.DirFS(from)) },
	} {
		for line, paste := range lines {
			t.Run(name+", then "+line, func(t *testing.T) {
				old, dir := t.TempDir(), t.TempDir()
				from, to := filepath.Join(old, "home"), filepath.Join(dir, "home")
				put(t, homeIn(t, from), releaseOf("B"))
				if err := move(from, to); err != nil {
					t.Fatal(err)
				}
				left := tree(t, old)
				c := homeIn(t, to)
				paste(t, c)
				if r, err := Uninstall(c); err != nil || r.Outcome != Uninstalled {
					t.Errorf("uninstall: %q, %v; want %q", r.Outcome, err, Uninstalled)
				}
				onlyShared(t, to)
				sameTree(t, left, tree(t, old))
			})
		}
	}
}

// Intent 2026-12-27 搬进一个文件夹 怎么做「三样里删掉了至少一样答 `uninstalled`；三样本来都不在，只剩临时文件、锁、空文件夹
// 的，答 `already_uninstalled`」; 他要什么「程序还在就不许报已卸载」. Oracle: by hand per row; and
// nothing of mingos is left in any.
func TestAnUninstallSaysWhetherAnythingWasInstalled(t *testing.T) {
	for _, r := range []struct {
		name string
		left func(Config) []string // of an install, before the uninstall
		want Outcome
	}{
		{"the command alone", func(c Config) []string { return []string{c.command()} }, Uninstalled},
		{"the installer alone", func(c Config) []string { return []string{c.installer()} }, Uninstalled},
		{"the manifest alone", func(c Config) []string { return []string{c.manifest()} }, Uninstalled},
		{"a stopped run's files and empty directories", func(Config) []string { return nil }, AlreadyUninstalled},
	} {
		t.Run(r.name, func(t *testing.T) {
			dir := t.TempDir()
			c := homeIn(t, dir)
			before := tree(t, dir)
			put(t, c, releaseOf("A"))
			left := r.left(c)
			for _, path := range c.files() {
				if len(left) == 0 || left[0] != path {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				if len(left) == 0 {
					write(t, layout.TempName(path), "half a fi")
				}
			}
			for _, want := range []Outcome{r.want, AlreadyUninstalled} { // and once more, with nothing there
				if got, err := Uninstall(c); err != nil || got.Outcome != want {
					t.Errorf("got %q, %v; want %q", got.Outcome, err, want)
				}
				sameTree(t, before, tree(t, dir))
			}
		})
	}
}

// Intent 2026-12-27 搬进一个文件夹 他要什么「卸载以后 `~/.local/bin` 空着也留下」; 怎么做「只删三个文件夹」. Oracle: a home
// with nothing in it at all; an install and an uninstall later it holds the
// directories every program shares, written out in home_test.go, and nothing
// else.
func TestAnUninstallLeavesTheDirectoriesEveryProgramShares(t *testing.T) {
	dir := t.TempDir()
	c := startUp(t, dir, configOf(t, dir))
	put(t, c, releaseOf("A"))
	if _, err := Uninstall(c); err != nil {
		t.Fatal(err)
	}
	onlyShared(t, dir)
}
