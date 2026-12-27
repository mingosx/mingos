//go:build unix

package cli

import (
	"os"
	"syscall"
	"unsafe"
)

// The lines of the latest release's own scripts for this system: what installs
// or updates mingos, and what uninstalls it, whatever state the installed one is
// in.
const (
	InstallLine   = "curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/install.sh | sh"
	UninstallLine = "curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/uninstall.sh | sh"
)

// isTerminal says whether f is a terminal, as the system answers it: nothing
// else has a window size.
func isTerminal(f *os.File) bool {
	var size [4]uint16
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)))
	return errno == 0
}
