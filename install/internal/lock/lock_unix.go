//go:build unix

package lock

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// hold opens the lock file and keeps it open while it waits for flock:
// the lock belongs to that open file and ends with it. Once taken, the file
// held is checked to be the one at path: one removed or replaced while this
// process waited would lock nothing anyone else looks at, so it opens path
// again.
func hold(path string, until time.Time, c Clock) (*os.File, error) {
	for {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			return nil, err
		}
		if err := flock(f, until, c); err != nil {
			_ = f.Close()
			return nil, err
		}
		same, err := isAt(f, path)
		if same {
			return f, nil
		}
		_ = f.Close()
		if err != nil {
			return nil, err
		}
	}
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

// isAt reports whether f is the file now at path; a path with nothing at
// it is not f.
func isAt(f *os.File, path string) (bool, error) {
	held, err := f.Stat()
	if err != nil {
		return false, err
	}
	now, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return os.SameFile(held, now), nil
}
