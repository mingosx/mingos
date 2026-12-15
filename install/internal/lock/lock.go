// Package lock is the installer's side lock: one file, never renamed or
// removed by the installer, held by an open file the system lets go of
// when its holder dies. Whether the lock is taken is whether a living
// process holds it now — not whether the file is there, and not what it
// holds.
package lock

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Clock is where the waiting reads the time and sleeps.
type Clock struct {
	Now   func() time.Time
	Sleep func(time.Duration)
}

// poll is how long a waiter sleeps between two tries.
const poll = 50 * time.Millisecond

// ErrBusy is returned when another process held the lock for the whole wait.
var ErrBusy = errors.New("lock: held by another process for the whole wait")

// Lock is a held lock.
type Lock struct{ f *os.File }

// Acquire takes the lock at path, making its directory when needed, and
// tries again until wait has passed; then it returns ErrBusy.
func Acquire(path string, wait time.Duration, c Clock) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := hold(path, c.Now().Add(wait), c)
	if err != nil {
		return nil, err
	}
	return &Lock{f: f}, nil
}

// Release lets go of the lock.
func (l *Lock) Release() { _ = l.f.Close() } // closing a file only read from cannot lose data
