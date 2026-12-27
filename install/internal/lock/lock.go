// Package lock is the installer's side lock: one file, held by an open file
// the system lets go of when its holder dies. Whether the lock is taken is
// whether a living process holds it now — not whether the file is there, and
// not what it holds. Only an uninstall removes the file (Remove); whoever
// waits for the lock meanwhile makes it anew.
package lock

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// poll is how long a waiter sleeps between two tries.
const poll = 50 * time.Millisecond

// ErrBusy is returned when another process held the lock for the whole wait.
var ErrBusy = errors.New("lock: held by another process for the whole wait")

// Lock is a held lock.
type Lock struct{ f *os.File }

// Acquire takes the lock at path, making its directory when needed, and
// tries again until wait has passed; then it returns ErrBusy. An uninstall
// may remove the file and its directory at any moment before the lock is
// taken: hold then says fs.ErrNotExist, and both are made again.
func Acquire(path string, wait time.Duration) (*Lock, error) {
	until := time.Now().Add(wait)
	for {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		f, err := hold(path, until)
		switch {
		case err == nil:
			return &Lock{f: f}, nil
		case !errors.Is(err, fs.ErrNotExist) || !time.Now().Before(until):
			return nil, err
		}
		time.Sleep(poll)
	}
}

// Release lets go of the lock.
func (l *Lock) Release() { _ = l.f.Close() } // nothing was written to it: closing it loses nothing

// retry has try called until it takes the lock, and says what the last call
// said when until is past, or before that when it is no use to wait.
func retry(until time.Time, try func() (*os.File, error)) (*os.File, error) { return nil, nil }
