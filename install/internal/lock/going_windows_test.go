//go:build windows

package lock

import "syscall"

// going is what a system says of a directory going away: that the path is not
// there; that it exists, found and gone again before it was looked at; and
// Windows, whose files stay in their directory until the last who has
// them open is done, access denied (measured on Windows Server 2025,
// 2026-12-27, making the lock file, in the test of the lock whose
// directories come and go).
var going = []error{syscall.ERROR_PATH_NOT_FOUND, syscall.ERROR_ALREADY_EXISTS, syscall.ERROR_ACCESS_DENIED}
