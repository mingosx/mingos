//go:build windows

package cli

import (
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
// Without it mingos cannot be installed on Windows 11 Home (docs/go-stack.md).
// Made in this directory, by
//
//	go run github.com/tc-hib/go-winres@v0.3.3 simply --manifest cli --arch amd64 --out manifest

// isTerminal says whether f is a terminal, as the system answers it: nothing
// else has a console mode.
func isTerminal(f *os.File) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}
