//go:build windows

package cli

import (
	"errors"
	"os"
	"syscall"
)

// The lines of the latest release's own scripts for this system: what installs
// or updates mingos, and what uninstalls it, whatever state the installed one is
// in.
const (
	InstallLine   = "irm https://github.com/mingosx/mingos/releases/latest/download/install.ps1 | iex"
	UninstallLine = "irm https://github.com/mingosx/mingos/releases/latest/download/uninstall.ps1 | iex"
)

// manifest_windows_amd64.syso, which go build links into every program that
// imports this package, tells Windows that the program needs no administrator.
// Without it Windows 11 Home takes any with install, setup or update in its name
// for one that does, and asks the user to let an unknown publisher change the
// computer. mkmanifest.go holds its text and makes it again.

func catchBrokenPipeSignal() {}

// ERROR_NO_DATA is what a write to a pipe whose reader is gone returns.
const errorNoData = syscall.Errno(232)

func isBrokenPipe(err error) bool {
	return errors.Is(err, syscall.ERROR_BROKEN_PIPE) || errors.Is(err, errorNoData)
}

// isTerminal says whether f is a terminal, as the system answers it: nothing
// else has a console mode.
func isTerminal(f *os.File) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}
