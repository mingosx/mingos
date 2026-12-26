package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/install/internal/program"
	"github.com/mingosx/mingos/install/internal/release"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// homeIn is a home in dir, which holds nothing but the cache base, which is
// every program's.
func homeIn(t *testing.T, dir string) Config {
	t.Helper()
	places, err := layout.Resolve(basedir.Env{Home: dir, LocalAppData: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Dir(places.Lock)), 0o755); err != nil {
		t.Fatal(err)
	}
	return Config{Places: places, Clock: Clock{Now: time.Now, Sleep: time.Sleep}}
}

// of is c for the installer of the release commit: the words it registers
// are its own.
func (c Config) of(commit string) Config {
	c.Places.Installer.Words = []contract.Word{{Name: "install", Description: "the word of " + commit}}
	return c
}

// releaseOf is a judged release whose two programs are short texts naming
// commit: an install neither runs nor reads them.
func releaseOf(commit string) release.Release {
	files := map[string]release.File{}
	for _, name := range []string{"mingos", "mingos-install"} {
		files[name] = release.File{Name: name, Data: []byte(name + " of " + commit + "\n")}
	}
	return release.Release{Commit: commit, Files: files}
}

func fingerprint(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// put installs rel, which must go through, and checks both programs are its.
func put(t *testing.T, c Config, rel release.Release) {
	t.Helper()
	if _, err := Install(c.of(rel.Commit), rel, false); err != nil {
		t.Fatal(err)
	}
	holdsPrograms(t, c, rel)
}

func holdsPrograms(t *testing.T, c Config, rel release.Release) {
	t.Helper()
	holds(t, c.Places.Root.Path, rel.Files["mingos"].Data)
	holds(t, c.Places.Installer.Path, rel.Files["mingos-install"].Data)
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
		r, err := Install(c.of(rel.Commit), rel, false)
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
			held, err := lock.Acquire(c.Places.Lock, 0, lock.Clock{Now: time.Now, Sleep: time.Sleep})
			if err != nil {
				t.Fatal(err)
			}
			defer held.Release()
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				_, err := word(c, releaseOf("B"))
				var e *program.Error
				if !errors.As(err, &e) || e.Code != "busy" {
					t.Errorf("got %v; want busy", err)
				}
				if waited := time.Since(began); waited < LockWait || waited > LockWait+time.Second {
					t.Errorf("gave up after %s; want %s", waited, LockWait)
				}
			})
			if _, err := lock.Acquire(c.Places.Lock, 0, lock.Clock{Now: time.Now, Sleep: time.Sleep}); err != lock.ErrBusy {
				t.Errorf("after that, a third asking for the lock got %v; want ErrBusy", err)
			}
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
	old := map[string][]byte{c.Places.Root.Path: a.Files["mingos"].Data, c.Places.Installer.Path: a.Files["mingos-install"].Data}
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

// Intent 2026-12-26 干净的开局 测什么「程序还在就不许报已卸载」:「记录缺版本数、缺文件那一栏、坏、太新 → 拒绝」.
// Oracle: an installed home whose record is replaced: the code, for both
// words, and the programs and that record left as they are.
func TestARecordThatCannotBeUsedStopsEveryWord(t *testing.T) {
	for _, r := range []struct{ name, code, record string }{
		{"no versions", "record_unreadable", `{"commit":"A","files":[],"dirs":[]}`},
		{"no files", "record_unreadable", `{"min_reader_version":2,"min_writer_version":2,"commit":"A","dirs":[]}`},
		{"cut short", "record_unreadable", `{"min_reader_version":2,"min_wri`},
		{"too new to read", "record_too_new", `{"min_reader_version":3,"min_writer_version":3,"files":[],"dirs":[]}`},
		{"too new to write", "record_too_new", `{"min_reader_version":2,"min_writer_version":3,"files":[],"dirs":[]}`},
	} {
		for name, word := range words {
			t.Run(r.name+", "+name, func(t *testing.T) {
				c := homeIn(t, t.TempDir())
				a := releaseOf("A")
				put(t, c, a)
				if err := os.WriteFile(c.Places.Receipt, []byte(r.record), 0o644); err != nil {
					t.Fatal(err)
				}
				outcome, err := word(c, releaseOf("B"))
				var e *program.Error
				if !errors.As(err, &e) || string(e.Code) != r.code {
					t.Errorf("got %s, %v; want %s", outcome, err, r.code)
				}
				holdsPrograms(t, c, a)
				holds(t, c.Places.Receipt, []byte(r.record))
			})
		}
	}
}

// Intent 2026-12-26 干净的开局 他要什么「程序还在就不许报已卸载」「目录里别人的文件都不碰」. Oracle: a home
// that is now at another path, moved there or copied, so that its record
// names the programs of the old one. Whichever word comes first is refused,
// the programs and the record left as they are; whoever then removes by hand
// what each error names, in this home, gets through it, an install and an
// uninstall; and the home it came from stays as the move left it.
func TestARecordOfAHomeAtAnotherPathIsNoRecord(t *testing.T) {
	for name, move := range map[string]func(from, to string) error{
		"moved":  os.Rename,
		"copied": func(from, to string) error { return os.CopyFS(to, os.DirFS(from)) },
	} {
		for first, code := range map[string]program.Code{"install": "target_not_ours", "uninstall": "record_missing"} {
			t.Run(name+", then "+first, func(t *testing.T) {
				old, dir := t.TempDir(), t.TempDir()
				from, to := filepath.Join(old, "home"), filepath.Join(dir, "home")
				a := releaseOf("A")
				put(t, homeIn(t, from), a)
				if err := move(from, to); err != nil {
					t.Fatal(err)
				}
				left := tree(t, old)
				c := homeIn(t, to)
				record, err := os.ReadFile(c.Places.Receipt)
				if err != nil {
					t.Fatal(err)
				}

				outcome, err := words[first](c, releaseOf("B"))
				var e *program.Error
				if !errors.As(err, &e) || e.Code != code {
					t.Errorf("got %s, %v; want %s", outcome, err, code)
				}
				holdsPrograms(t, c, a)
				holds(t, c.Places.Receipt, record)

				for _, word := range []string{first, "install", "uninstall"} {
					byHand(t, to, func() error {
						_, err := words[word](c, releaseOf("B"))
						return err
					})
				}
				if _, err := os.Lstat(c.Places.Root.Path); err == nil {
					t.Errorf("%s is still there", c.Places.Root.Path)
				}
				sameTree(t, left, tree(t, old))
			})
		}
	}
}

// byHand does word until it goes through, each time removing what its error
// names, which must lie in home.
func byHand(t *testing.T, home string, word func() error) {
	t.Helper()
	for range 4 {
		err := word()
		if err == nil {
			return
		}
		var e *program.Error
		if !errors.As(err, &e) {
			t.Fatal(err)
		}
		details, _ := json.Marshal(e.Details) // as the caller gets them
		var named struct{ Path string }
		_ = json.Unmarshal(details, &named) // no path: ""
		if !strings.HasPrefix(named.Path, home+string(filepath.Separator)) {
			t.Fatalf("%v names %q, not in this home", err, named.Path)
		}
		if err := os.Remove(named.Path); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("following the errors leads nowhere")
}
