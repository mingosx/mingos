//go:build windows

package lock

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// errorSharingViolation is what opening a file another process holds
// without sharing gives.
const errorSharingViolation = syscall.Errno(32)

// hold opens the lock file sharing it with nobody: while it is open no
// other process can open, rename or remove it, and the system closes it
// when the holder dies. Waiting is trying again; a waiter does not keep
// the file open (it cannot: the holder shares it with nobody).
func hold(path string, until time.Time, c Clock) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	for {
		h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
			syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		switch {
		case err == nil:
			return os.NewFile(uintptr(h), path), nil
		case !errors.Is(err, errorSharingViolation):
			return nil, err
		case !c.Now().Before(until):
			return nil, ErrBusy
		}
		c.Sleep(poll)
	}
}

// Remove lets go of the lock and removes its file, in this order: Windows
// does not remove a file held open without sharing. One that cannot be
// removed is held by the next process already, and is left to it.
func (l *Lock) Remove() error {
	l.Release()
	_ = os.Remove(l.f.Name())
	return nil
}
