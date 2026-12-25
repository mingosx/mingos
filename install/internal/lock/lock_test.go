package lock_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mingosx/mingos/install/internal/lock"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// Intent 2026-12-26 怎么做「等锁的一方重试时重新建目录，不然卸载删掉目录会让正在等的安装失败」.
// Oracle: while the second waits — in its first sleep, on a clock of the
// test's own — the holder lets go and the lock file goes with its
// directory, as an uninstall leaves them. The second still takes the lock,
// on a file that is at the path: a third asking finds it held.
func TestAWaiterTakesTheLockThoughItsDirectoryWasRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mingos", "install.lock")
	real := lock.Clock{Now: time.Now, Sleep: time.Sleep}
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
