package lock_test

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

var real = lock.Clock{Now: time.Now, Sleep: time.Sleep}

// TestHoldTheLock is the process the next test kills: given a path after the
// flags, it takes that lock, says so and stays. Given none it has nothing to
// do.
func TestHoldTheLock(t *testing.T) {
	path := flag.Arg(0)
	if path == "" {
		return
	}
	held, err := lock.Acquire(path, 0, real)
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
	if _, err := lock.Acquire(path, 0, real); err != lock.ErrBusy {
		t.Errorf("while it is held, asking got %v; want ErrBusy", err)
	}
	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = holder.Wait() // it was killed: that is no news
	next, err := lock.Acquire(path, 10*time.Second, real)
	if err != nil {
		t.Fatalf("the holder killed, asking got %v", err)
	}
	next.Release()
}

// Intent 2026-12-26 怎么做「等锁的一方重试时重新建目录，不然卸载删掉目录会让正在等的安装失败」.
// Oracle: while the second waits — in its first sleep, on a clock of the
// test's own — the holder lets go and the lock file goes with its
// directory, as an uninstall leaves them. The second still takes the lock,
// on a file that is at the path: a third asking finds it held.
func TestAWaiterTakesTheLockThoughItsDirectoryWasRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mingos", "install.lock")
	held, err := lock.Acquire(path, 0, real)
	if err != nil {
		t.Fatal(err)
	}
	now, slept := time.Unix(0, 0), 0
	second, err := lock.Acquire(path, time.Minute, lock.Clock{
		Now: func() time.Time { return now },
		Sleep: func(d time.Duration) {
			if slept++; slept == 1 {
				held.Release()
				if err := os.RemoveAll(filepath.Dir(path)); err != nil {
					t.Fatal(err)
				}
			}
			now = now.Add(d)
		},
	})
	if slept == 0 {
		t.Fatalf("control: the second never waited")
	}
	if err != nil {
		t.Fatalf("the waiter failed once the lock's directory was removed: %v", err)
	}
	defer second.Release()
	if _, err := lock.Acquire(path, 0, real); err != lock.ErrBusy {
		t.Errorf("a third asking for the lock got %v; want ErrBusy", err)
	}
}
