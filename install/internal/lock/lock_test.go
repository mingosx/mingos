package lock_test

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// TestHoldTheLock is the process the next test kills: given a path after the
// flags, it takes that lock, says so and stays. Given none it has nothing to
// do.
func TestHoldTheLock(t *testing.T) {
	path := flag.Arg(0)
	if path == "" {
		return
	}
	held, err := lock.Acquire(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	fmt.Println("held")
	_, _ = io.Copy(io.Discard, os.Stdin) // ends when the test that started it does
}

// Intent 2026-12-26 干净的开局 测什么「两个会话同时装不混搭」:「占锁的被杀，下一个拿得到」. Oracle: another process
// holding the lock, seen by asking for it; once that process is killed the
// next to ask gets it.
func TestTheNextToAskGetsTheLockOfAKilledHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mingos", "install.lock")
	holder := exec.Command(os.Args[0], "-test.run=^TestHoldTheLock$", path)
	if _, err := holder.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	out, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		t.Fatalf("the holder said %q (%v); want held", line, err)
	}
	if _, err := lock.Acquire(path, 0); err != lock.ErrBusy {
		t.Errorf("while it is held, asking got %v; want ErrBusy", err)
	}
	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = holder.Wait() // it was killed: that is no news
	next, err := lock.Acquire(path, 10*time.Second)
	if err != nil {
		t.Fatalf("the holder killed, asking got %v", err)
	}
	next.Release()
}

// Intent 2026-12-26 怎么做「等锁的一方重试时重新建目录，不然卸载删掉目录会让正在等的安装失败」.
// Oracle: while the second waits, half its time gone, the holder lets go and
// the lock file goes with its directory, as an uninstall leaves them; the
// second still takes the lock, and it is one: a third finds it held.
func TestAWaiterTakesTheLockThoughItsDirectoryWasRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mingos", "install.lock")
	synctest.Test(t, func(t *testing.T) {
		held, err := lock.Acquire(path, 0)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		defer func() { <-done }() // whatever the second does
		go func() {
			defer close(done)
			time.Sleep(30*time.Second + time.Millisecond) // not at a moment the second asks at
			if err := errors.Join(held.Remove(), os.Remove(filepath.Dir(path))); err != nil {
				t.Error(err)
			}
		}()
		second, err := lock.Acquire(path, time.Minute)
		if err != nil {
			t.Fatalf("the waiter: %v", err)
		}
		defer second.Release()
		if _, err := lock.Acquire(path, 0); err != lock.ErrBusy {
			t.Errorf("a third got %v; want ErrBusy", err)
		}
	})
}

// Intent 2026-12-27 搬进一个文件夹 测什么「两个会话同时装不混搭」:「等锁时家里被卸空 → 照样装成」, at the moments the test
// above does not reach: the directories go while they are being made, and
// while the lock file is being made in them. What a system says then is its
// own: macOS has invalid argument for it, and a directory found and gone
// again is one that exists. Oracle: four who each take the lock and, as an
// uninstall does, take it and its two directories away, for two seconds: none
// is ever told anything but that the lock is its own. No moment is made here, each is met by chance: a lock that takes
// only a missing directory for one going away fails some six times a second
// on macOS. What the systems say is fed one by one in retry_test.go.
func TestTheLockIsTakenWhileItsDirectoriesComeAndGo(t *testing.T) {
	top := filepath.Join(t.TempDir(), "mingos")
	path := filepath.Join(top, "bin", "install.lock")
	var taken atomic.Int32
	var all sync.WaitGroup
	until := time.Now().Add(2 * time.Second)
	work := func() {
		for time.Now().Before(until) && !t.Failed() {
			held, err := lock.Acquire(path, time.Minute)
			if err != nil {
				t.Errorf("after %d times: %v", taken.Load(), err)
				return
			}
			taken.Add(1)
			if err := held.Remove(); err != nil {
				t.Errorf("removing the lock: %v", err)
			}
			_ = os.Remove(filepath.Dir(path)) // the next may be in it already
			_ = os.Remove(top)
		}
	}
	for range 4 {
		all.Go(work)
	}
	all.Wait()
	// Whoever waits asks again every twentieth of a second, however slow the
	// machine: some forty times each.
	if n := taken.Load(); n < 20 && !t.Failed() {
		t.Errorf("control: the lock was taken %d times; want many", n)
	}
}

// Intent 2026-12-27 搬进一个文件夹: what goes away and what is no place for a lock can look the same to
// the system, and only the first is worth a wait. Oracle: something in the
// way that stays there: an error, not busy, within seconds of the minute the
// caller would wait, on synctest's clock.
func TestAPlaceThatHoldsNoLockIsToldOfAtOnce(t *testing.T) {
	for name, block := range map[string]func(path string) error{
		"a file in its directory's place":               func(path string) error { return os.WriteFile(filepath.Dir(path), nil, 0o644) },
		"a file in the place of the directory above it": func(path string) error { return os.WriteFile(filepath.Dir(filepath.Dir(path)), nil, 0o644) },
		"a directory in its own place":                  func(path string) error { return os.MkdirAll(path, 0o755) },
		"a dead link in the place of the directory above it": func(path string) error {
			return os.Symlink(path+"-gone", filepath.Dir(filepath.Dir(path)))
		},
		"a directory it may not write in": func(path string) error { return os.Mkdir(filepath.Dir(path), 0o555) },
	} {
		if runtime.GOOS == "windows" && (strings.HasPrefix(name, "a dead link") || name == "a directory it may not write in") {
			continue // making a link takes a right of its own there, and the mode says nothing
		}
		t.Run(name, func(t *testing.T) {
			top := filepath.Join(t.TempDir(), "mingos")
			path := filepath.Join(top, "bin", "install.lock")
			if !strings.HasSuffix(name, "the directory above it") {
				if err := os.Mkdir(top, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := block(path); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				held, err := lock.Acquire(path, time.Minute)
				if err == nil {
					held.Release()
				}
				if err == nil || err == lock.ErrBusy {
					t.Errorf("got %v; want what is in the way", err)
				}
				if took := time.Since(began); took > 5*time.Second {
					t.Errorf("it took %s to say %v", took, err)
				}
			})
		})
	}
}
