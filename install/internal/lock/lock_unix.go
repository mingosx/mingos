//go:build unix

package lock

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// hold opens the lock file and asks for its flock, once: the lock belongs to
// that open file and ends with it. Once taken, the file held is checked to be
// the one at path: one removed or replaced since it was opened would lock
// nothing anyone else looks at (errRemade).
func hold(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	switch {
	case err == nil:
		err = isAt(f, path)
	case errors.Is(err, syscall.EWOULDBLOCK):
		err = ErrBusy
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// isAt returns errRemade unless f is the file now at path.
func isAt(f *os.File, path string) error {
	held, err := f.Stat()
	if err != nil {
		return err
	}
	now, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errRemade
	case err != nil:
		return err
	case !os.SameFile(held, now):
		return errRemade
	}
	return nil
}

// Remove removes the lock file and lets go of the lock, in this order:
// while the lock is held, the file at its path is this one.
func (l *Lock) Remove() error {
	defer l.Release()
	return os.Remove(l.f.Name())
}
