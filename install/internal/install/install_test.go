package install

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/cli"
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
	holds(t, c.Places.Root.Path, rel.Files["mingos"])
	holds(t, c.Places.Installer.Path, rel.Files["mingos-install"])
	data, err := os.ReadFile(c.Places.Installer.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	m, err := contract.Decode(data)
	if err != nil || m.Program != c.Places.Installer.Path || len(m.Words) != 1 || m.Words[0].Description != wordOf(rel.Commit) {
		t.Fatalf("the manifest %s (%v); want %s and the word of %s", data, err, c.Places.Installer.Path, rel.Commit)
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

// Intent 2026-12-26 干净的开局 测什么「两个会话同时装不混搭」:「锁一直被占，装与卸都到点报忙」. Oracle: the
// lock held by this test throughout, on synctest's clock: busy, once
// LockWait has gone by and not a second later; and the lock is still held
// where it was.
func TestALockHeldThroughoutEndsBusyAtTheBound(t *testing.T) {
	for name, word := range words {
		t.Run(name, func(t *testing.T) {
			c := homeIn(t, t.TempDir())
			held, err := lock.Acquire(c.Places.Lock, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer held.Release()
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				_, err := word(c, releaseOf("B"))
				var e *cli.Error
				if !errors.As(err, &e) || e.Code != "busy" {
					t.Errorf("got %v; want busy", err)
				}
				if waited := time.Since(began); waited < LockWait || waited > LockWait+time.Second {
					t.Errorf("gave up after %s; want %s", waited, LockWait)
				}
			})
			if _, err := lock.Acquire(c.Places.Lock, 0); err != lock.ErrBusy {
				t.Errorf("after that, a third asking for the lock got %v; want ErrBusy", err)
			}
		})
	}
}

// Intent 2026-12-27 搬进一个文件夹 测什么「两个会话同时装不混搭」:「另一方反复要锁，拿到就放、歇一下再要，至少被挡过
// 一次；装时每次拿到，盘上要么没动过、要么已做完（锁与它所在的空文件夹不算动过）」. Oracle: whoever asks
// all the while is told busy at least once, and whenever it does get the
// lock every file is as before the install or as the install leaves it, by
// size and time. The programs are big, so that an install at work takes far
// longer than asking.
func TestNobodyElseGetsTheLockWhileAnInstallIsAtWork(t *testing.T) {
	for name, installed := range map[string]bool{"a first install": false, "an update": true} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			c := homeIn(t, dir)
			if installed {
				put(t, c, bigReleaseOf("A"))
			}
			before, b := glance(c, dir), bigReleaseOf("B")
			done := make(chan error, 1)
			go func() {
				_, err := Install(c.of("B"), b)
				done <- err
			}()
			busy, free := 0, []map[string]string{}
			var err error
			for working := true; working; time.Sleep(time.Millisecond) {
				select {
				case err = <-done:
					working = false
				default:
					l, err := lock.Acquire(c.Places.Lock, 0)
					switch {
					case err == nil:
						free = append(free, glance(c, dir))
						l.Release()
					case err == lock.ErrBusy:
						busy++
					default:
						t.Errorf("asking for the lock got %v", err)
					}
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if busy == 0 {
				t.Errorf("the lock was free each of the %d times it was asked for", len(free))
			}
			after := glance(c, dir)
			for _, found := range free {
				if !maps.Equal(found, before) && !maps.Equal(found, after) {
					t.Fatalf("the lock was free half way:\n%q\nbefore\n%q\nafter\n%q", found, before, after)
				}
			}
			holdsAll(t, c, b)
		})
	}
}

func bigReleaseOf(commit string) release.Release {
	rel := releaseOf(commit)
	for name, f := range rel.Files {
		rel.Files[name] = append(f, bytes.Repeat([]byte(commit), 20<<20)...)
	}
	return rel
}

// Intent 2026-12-27 搬进一个文件夹 测什么「两个会话同时装不混搭」:「等锁时家里被卸空 → 照样装成」. Oracle:
// an install that waits for the lock on an installed home; whoever holds the
// lock takes everything away meanwhile, step by step as an uninstall does,
// the lock and its directory too. The install then puts everything in place:
// the release that was there too, which an install that looked at the home
// before it had the lock would take for installed.
func TestAnInstallThatWaitedOutAnUninstallInstalls(t *testing.T) {
	for name, commit := range map[string]string{"the same release": "A", "another release": "B"} {
		t.Run(name, func(t *testing.T) {
			c := homeIn(t, t.TempDir())
			put(t, c, releaseOf("A"))
			synctest.Test(t, func(t *testing.T) {
				held, err := lock.Acquire(c.Places.Lock, 0)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan struct{})
				defer func() { <-done }() // whatever the install does
				go func() {
					defer close(done)
					time.Sleep(time.Millisecond) // the install waits by then
					for _, step := range new(UninstallResult).removal(c, held) {
						if err := step(); err != nil {
							t.Error(err)
						}
					}
					if _, err := os.Lstat(filepath.Dir(c.Places.Lock)); err == nil {
						t.Errorf("control: the home was not emptied, %s is there", filepath.Dir(c.Places.Lock))
					}
					held.Release()
				}()
				put(t, c, releaseOf(commit))
			})
		})
	}
}

// Intent 2026-12-26 干净的开局 测什么「正在跑的旧程序不被原地改写」:「更新之后，旧文件的内容没变」. Oracle: a second
// name for each installed program, as a running process holds on to its file:
// after an update that name still holds the old bytes.
func TestAnUpdateDoesNotWriteIntoTheOldPrograms(t *testing.T) {
	c := homeIn(t, t.TempDir())
	a := releaseOf("A")
	put(t, c, a)
	aside := t.TempDir()
	old := map[string][]byte{c.Places.Root.Path: a.Files["mingos"], c.Places.Installer.Path: a.Files["mingos-install"]}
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
// 不写」「Windows 上挪开的旧文件，已装好时不清」. Oracle: already_installed, and nothing below the home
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
			for _, p := range layout.Leftovers(path) {
				write(t, p, "half a fi")
			}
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
			return errors.Join(os.RemoveAll(c.own()), os.RemoveAll(filepath.Dir(c.Places.Lock)))
		},
		"the installer cut short": func(c Config) error { return half(c.Places.Installer.Path) },
		"the manifest cut short":  func(c Config) error { return half(c.Places.Installer.Manifest) },
		"the installer gone":      func(c Config) error { return os.Remove(c.Places.Installer.Path) },
		"the manifest gone":       func(c Config) error { return os.Remove(c.Places.Installer.Manifest) },
		"the command gone":        func(c Config) error { return os.Remove(c.Places.Root.Path) },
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
		{"the command alone", func(c Config) []string { return []string{c.Places.Root.Path} }, Uninstalled},
		{"the installer alone", func(c Config) []string { return []string{c.Places.Installer.Path} }, Uninstalled},
		{"the manifest alone", func(c Config) []string { return []string{c.Places.Installer.Manifest} }, Uninstalled},
		{"a stopped run's files, the lock and empty directories", func(Config) []string { return nil }, AlreadyUninstalled},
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
					for _, p := range layout.Leftovers(path) {
						write(t, p, "half a fi")
					}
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
	c := configOf(t, dir)
	put(t, c, releaseOf("A"))
	if _, err := Uninstall(c); err != nil {
		t.Fatal(err)
	}
	onlyShared(t, dir)
}
