package lock

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// Intent 2026-12-27 搬进一个文件夹 测什么「两个会话同时装不混搭」:「等锁时家里被卸空 → 照样装成」. What the
// system says while the lock's directories go away (going, written out for
// each system) is met by chance only; here each is what a try answers.
// Oracle, on synctest's clock: a missing directory is waited for, half a
// minute here; what else is said, once or five times in a row — four in a row
// were seen — at the start or after that half a minute, or for some seconds
// in turn with the missing directory, the try after it still counts; and what
// a try answers every time from the start or from then on, a place that holds
// no lock, is told as it is within seconds, not at the end of the caller's
// minute.
func TestATryThatFailsWhileTheDirectoriesGoIsNotTheLast(t *testing.T) {
	type answer func(try int, waited time.Duration) error // nil: it takes the lock
	rows := map[string]answer{"nothing": func(int, time.Duration) error { return nil }}
	for _, err := range going {
		rows["in turn with a missing directory, "+err.Error()] = func(try int, waited time.Duration) error {
			switch {
			case waited >= 3*time.Second:
				return nil
			case try%2 == 0:
				return fs.ErrNotExist
			}
			return err
		}
		for _, times := range []int{1, 5} {
			for _, after := range []time.Duration{0, 30 * time.Second} {
				said := 0
				rows[fmt.Sprintf("after %s of a missing directory, %d times %v", after, times, err)] = func(_ int, waited time.Duration) error {
					if waited < after {
						return fs.ErrNotExist
					}
					if said++; said <= times {
						return err
					}
					return nil
				}
			}
		}
	}
	taken := new(os.File)
	for name, answers := range rows {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began, n := time.Now(), 0
				f, err := retry(began.Add(time.Minute), func() (*os.File, error) {
					n++
					if err := answers(n, time.Since(began)); err != nil {
						return nil, &fs.PathError{Op: "open", Path: "install.lock", Err: err}
					}
					return taken, nil
				})
				if f != taken || err != nil {
					t.Errorf("after %d tries got %v, %v; want the lock", n, f, err)
				}
			})
		})
	}
	for _, always := range []error{syscall.EEXIST, syscall.ENOTDIR, syscall.EACCES, syscall.EROFS} {
		for _, after := range []time.Duration{0, 30 * time.Second} {
			t.Run(fmt.Sprintf("after %s of a missing directory, always %v", after, always), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					began := time.Now()
					f, err := retry(began.Add(time.Minute), func() (*os.File, error) {
						if time.Since(began) < after {
							return nil, fs.ErrNotExist
						}
						return nil, always
					})
					if f != nil || err != always {
						t.Errorf("got %v, %v; want %v", f, err, always)
					}
					if took := time.Since(began) - after; took > 5*time.Second {
						t.Errorf("it took %s to say so", took)
					}
				})
			})
		}
	}
}
