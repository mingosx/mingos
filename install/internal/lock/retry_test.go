package lock

import (
	"io/fs"
	"os"
	"slices"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// Intent 2026-12-27 搬进一个文件夹 测什么「两个会话同时装不混搭」:「等锁时家里被卸空 → 照样装成」. What the
// system says while the lock's directories go away (going, written out for
// each system) is met by chance only; here each is what a try answers.
// Oracle, on synctest's clock: once it is said, twice, or in turn with the
// others, the try after it still counts; a missing directory is waited for as
// long as the caller waits; and what a try answers every time, a place that
// holds no lock, is told as it is within seconds of the caller's minute.
func TestATryThatFailsWhileTheDirectoriesGoIsNotTheLast(t *testing.T) {
	is := func(err error, times int) []error { return slices.Repeat([]error{err}, times) }
	inTurn := slices.Repeat(append(slices.Clone(going), fs.ErrNotExist), 20) // some ten seconds of them
	type row struct {
		name    string
		answers []error // of each try in turn; after them it takes the lock
	}
	rows := []row{{"at once", nil}, {"a missing directory for half a minute", is(fs.ErrNotExist, 500)}, {"all of them in turn", inTurn}}
	for _, err := range going {
		rows = append(rows, row{"once: " + err.Error(), is(err, 1)}, row{"twice: " + err.Error(), is(err, 2)})
	}
	taken := new(os.File)
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				n := 0
				f, err := retry(time.Now().Add(time.Minute), func() (*os.File, error) {
					if n++; n <= len(r.answers) {
						return nil, &fs.PathError{Op: "open", Path: "install.lock", Err: r.answers[n-1]}
					}
					return taken, nil
				})
				if f != taken || err != nil {
					t.Errorf("after %d tries got %v, %v; want the lock", n, f, err)
				}
			})
		})
	}
	for _, always := range []error{syscall.EEXIST, syscall.ENOTDIR, syscall.EACCES, syscall.EROFS, ErrBusy} {
		t.Run("always: "+always.Error(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				f, err := retry(time.Now().Add(time.Minute), func() (*os.File, error) { return nil, always })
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
