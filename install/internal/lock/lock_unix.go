//go:build unix

package lock

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
	"time"
)

// hold opens the lock file and keeps it open while it waits for flock:
// the lock belongs to that open file and ends with it. Once taken, the file
// held is checked to be the one at path: one removed or replaced while this
// process waited would lock nothing anyone else looks at, and counts as not
// there.
func hold(path string, until time.Time, c Clock) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err = flock(f, until, c); err == nil {
		err = isAt(f, path)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// Remove removes the lock file and lets go of the lock, in this order:
// while the lock is held, the file at its path is this one.
func (l *Lock) Remove() error {
	defer l.Release()
	return os.Remove(l.f.Name())
}

func flock(f *os.File, until time.Time, c Clock) error {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return nil
		case !errors.Is(err, syscall.EWOULDBLOCK):
			return err
		case !c.Now().Before(until):
			return ErrBusy
		}
		c.Sleep(poll)
	}
}

// isAt returns fs.ErrNotExist unless f is the file now at path.
func isAt(f *os.File, path string) error {
	held, err := f.Stat()
	if err != nil {
		return err
	}
	now, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(held, now) {
		return fs.ErrNotExist
	}
	return nil
}
