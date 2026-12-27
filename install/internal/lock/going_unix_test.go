//go:build unix

package lock

import (
	"runtime"
	"syscall"
)

// going is what a system says of a directory going away: that it is not
// there; that it exists, found and gone again before it was looked at; and on
// macOS, while a name is made in a directory being removed, invalid argument
// (measured on macOS 27 and Ubuntu 24.04, 2026-12-27, in the test of the lock
// whose directories come and go; Linux was seen to say only the first).
var going = map[string][]error{
	"darwin": {syscall.ENOENT, syscall.EEXIST, syscall.EINVAL},
	"linux":  {syscall.ENOENT, syscall.EEXIST},
}[runtime.GOOS]
