package lock

import (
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
// Oracle, on synctest's clock: said once, five times in a row — three in a
// row were seen — or for some seconds in turn with a missing directory, the
// try after it still counts; a missing directory alone is waited for as long as the
// caller waits; and what a try answers every time, a place that holds no
// lock, is told as it is within seconds of the caller's minute.
func TestATryThatFailsWhileTheDirectoriesGoIsNotTheLast(t *testing.T) {
	type answer func(try int, waited time.Duration) error // nil: it takes the lock
	rows := map[string]answer{
		"at once": func(int, time.Duration) error { return nil },
		"a missing directory for half a minute": func(_ int, waited time.Duration) error {
			if waited < 30*time.Second {
				return fs.ErrNotExist
			}
			return nil
		},
	}
	for _, err := range going {
		rows["once: "+err.Error()] = func(try int, _ time.Duration) error {
			if try == 1 {
				return err
			}
			return nil
		}
		rows["five times in a row: "+err.Error()] = func(try int, _ time.Duration) error {
			if try <= 5 {
				return err
			}
			return nil
		}
		rows["in turn with a missing directory: "+err.Error()] = func(try int, waited time.Duration) error {
			switch {
			case waited >= 3*time.Second:
				return nil
			case try%2 == 0:
				return fs.ErrNotExist
			}
			return err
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
		t.Run("always: "+always.Error(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				f, err := retry(began.Add(time.Minute), func() (*os.File, error) { return nil, always })
				if f != nil || err != always {
					t.Errorf("got %v, %v; want %v", f, err, always)
				}
				if took := time.Since(began); took > 5*time.Second {
					t.Errorf("it took %s to say so", took)
				}
			})
		})
	}
}
