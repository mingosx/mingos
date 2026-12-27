//go:build unix

package lock

import (
	"runtime"
	"syscall"
)

// going is what a system says of a directory going away, beside that it is
// not there: that it exists, found and gone again before it was looked at;
// and on macOS, while a name is made in a directory being removed, invalid
// argument (both measured on macOS 27, 2026-12-27, in the test of the lock
// whose directories come and go; Linux was seen to say only that it is not
// there).
var going = map[string][]error{
	"darwin": {syscall.EEXIST, syscall.EINVAL},
	"linux":  {syscall.EEXIST},
}[runtime.GOOS]
