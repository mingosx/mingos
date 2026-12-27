// Package lock is the installer's side lock: one file, held by an open file
// the system lets go of when its holder dies. Whether the lock is taken is
// whether a living process holds it now — not whether the file is there, and
// not what it holds. Only an uninstall removes the file (Remove); whoever
// waits for the lock meanwhile makes it anew.
package lock

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// poll is how long a waiter sleeps between two tries.
const poll = 50 * time.Millisecond

// refusals is how many tries in a row the system may refuse before the place
// is taken for one that holds no lock: two seconds of them. A directory going
// away was seen to give four.
const refusals = 40

// ErrBusy is returned when another process held the lock for the whole wait.
var ErrBusy = errors.New("lock: held by another process for the whole wait")

// errRemade is what a try says that took a lock file no longer the one at its
// path: the uninstall that held it before removed it.
var errRemade = errors.New("lock: the lock file was removed or replaced while it was being taken")

// Lock is a held lock.
type Lock struct{ f *os.File }

// Acquire takes the lock at path, making its directory when needed, and
// tries again until wait has passed; then it returns ErrBusy when another
// process holds it, else what is in the way. An uninstall may remove the file
// and the directories it lies in at any moment before the lock is taken: every
// try makes them again.
func Acquire(path string, wait time.Duration) (*Lock, error) {
	f, err := retry(time.Now().Add(wait), func() (*os.File, error) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		return hold(path)
	})
	if err != nil {
		return nil, err
	}
	return &Lock{f: f}, nil
}

// Release lets go of the lock.
func (l *Lock) Release() { _ = l.f.Close() } // nothing was written to it: closing it loses nothing

// retry has try called until it takes the lock, and says what the last call
// said when until is past, or before that when it is no use to wait. A lock
// that is held and a lock file remade meanwhile are worth the whole wait: there
// is a lock there. Anything else, "not there" too, may be a directory going
// away, which each system words its own way, or a place that never holds a
// lock; only how often it is said in a row tells them apart. What was waited
// before counts for nothing: the two seconds begin with the first refusal of
// the row, not with the wait. Counted from the start of the wait, two sessions
// at work at the same time would fail for no reason: an install that waited
// longer than that for an uninstall would give up at the first refusal, which
// is only the uninstall's directories going away.
func retry(until time.Time, try func() (*os.File, error)) (*os.File, error) {
	for refused := 0; ; time.Sleep(poll) {
		f, err := try()
		switch {
		case err == nil:
			return f, nil
		case errors.Is(err, ErrBusy), errors.Is(err, errRemade):
			refused = 0
		default:
			refused++
		}
		if refused == refusals || !time.Now().Before(until) {
			return nil, err
		}
	}
}
