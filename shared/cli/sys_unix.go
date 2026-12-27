//go:build unix

package cli

import (
	"errors"
	"os"
	"os/signal"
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

// catchBrokenPipeSignal keeps a write to a broken pipe from killing the
// process: with SIGPIPE delivered to a channel, the write fails with EPIPE
// instead. It is caught, not ignored, on purpose: an ignored signal stays
// ignored across exec, so every program this one starts or becomes would
// lose the default action too; a caught one is reset to the default there.
func catchBrokenPipeSignal() { signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) }

func isBrokenPipe(err error) bool { return errors.Is(err, syscall.EPIPE) }

// isTerminal says whether f is a terminal, as the system answers it: nothing
// else has a window size.
func isTerminal(f *os.File) bool {
	var size [4]uint16
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)))
	return errno == 0
}
