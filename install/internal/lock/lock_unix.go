//go:build unix

// Package lock keeps two installs or uninstalls from working in one home at a
// time, which would leave half of each. The system lets go of the lock when its
// holder dies.
//
// That two at once never leave a mix is tried by a stress run on hosted
// machines, which no test here repeats: run it again when this lock changes, or
// what is done before it is taken.
package lock

import (
	"errors"
	"os"
	"syscall"
)

// Hold takes the lock of home, or says at once that another process is at work
// there: a lock on the directory itself, which leaves nothing behind. Where it
// is not to be had the work goes on without: two at once are rare and put right
// by the next run, and nobody should be unable to install for want of a lock.
func Hold(home string) (letGo func(), busy bool) {
	dir, err := os.Open(home)
	if err != nil {
		return func() {}, false
	}
	err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	return func() { _ = dir.Close() }, errors.Is(err, syscall.EWOULDBLOCK)
}
