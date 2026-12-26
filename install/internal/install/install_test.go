package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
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

// newHome is a home of the test's own, with nothing in it.
func newHome(t *testing.T) Config {
	t.Helper()
	dir := t.TempDir()
	places, err := layout.Resolve(basedir.Env{Home: dir, LocalAppData: dir})
	if err != nil {
		t.Fatal(err)
	}
	return Config{Places: places, Words: []contract.Word{{Name: "install", Description: "a word"}},
		Clock: Clock{Now: time.Now, Sleep: time.Sleep}}
}

// releaseOf is a judged release whose two programs are short texts naming
// commit: an install neither runs nor reads them.
func releaseOf(commit string) release.Release {
	file := func(name string) release.File {
		data := []byte(name + " of " + commit + "\n")
		sum := sha256.Sum256(data)
		return release.File{Name: name, Data: data, SHA256: hex.EncodeToString(sum[:])}
	}
	return release.Release{Commit: commit, Root: file("mingos"), Installer: file("mingos-install")}
}

// put installs rel, which must go through, and checks both programs are its.
func put(t *testing.T, c Config, rel release.Release) {
	t.Helper()
	if _, err := Install(c, rel, false); err != nil {
		t.Fatal(err)
	}
	holds(t, c.Places.Root, rel.Root.Data)
	holds(t, c.Places.Installer, rel.Installer.Data)
}

func holds(t *testing.T, path string, want []byte) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%s holds %.80q (%v); want %.80q", path, got, err, want)
	}
}

// words are the two that change a home, install putting the release in place.
var words = map[string]func(Config, release.Release) error{
	"install": func(c Config, rel release.Release) error {
		_, err := Install(c, rel, false)
		return err
	},
	"uninstall": func(c Config, _ release.Release) error {
		_, err := Uninstall(c)
		return err
	},
}

// Intent 2026-12-26 干净的开局 测什么「两个会话同时装不混搭」:「锁一直被占，装与卸都到点报忙」. Oracle: the
// lock held by this test throughout, on synctest's clock: busy, once
// LockWait has gone by and not a second later; and the lock is still held
// where it was.
func TestALockHeldThroughoutEndsBusyAtTheBound(t *testing.T) {
	for name, word := range words {
		t.Run(name, func(t *testing.T) {
			c := newHome(t)
			held, err := lock.Acquire(c.Places.Lock, 0, lock.Clock{Now: time.Now, Sleep: time.Sleep})
			if err != nil {
				t.Fatal(err)
			}
			defer held.Release()
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				err := word(c, releaseOf("B"))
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
	c := newHome(t)
	a := releaseOf("A")
	put(t, c, a)
	aside := t.TempDir()
	old := map[string][]byte{c.Places.Root: a.Root.Data, c.Places.Installer: a.Installer.Data}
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
