//go:build windows

package cli

import (
	"errors"
	"os"
	"syscall"
)

func ignoreBrokenPipeSignal() {}

// ERROR_NO_DATA is what a write to a pipe whose reader is gone returns.
const errorNoData = syscall.Errno(232)

func isBrokenPipe(err error) bool {
	return errors.Is(err, syscall.ERROR_BROKEN_PIPE) || errors.Is(err, errorNoData)
}

// AbortSignals are the signals by which a caller aborts a command.
var AbortSignals = []os.Signal{os.Interrupt}

// statusControlCExit is STATUS_CONTROL_C_EXIT (0xC000013A), the code Windows
// gives a process ended by Ctrl-C, written as the int32 it wraps to.
const statusControlCExit = -1073741510

// ExitBySignal ends the process the way Windows marks a Ctrl-C abort.
func ExitBySignal(os.Signal) { os.Exit(statusControlCExit) }

// IsTerminal asks the system whether f is a console.
func IsTerminal(f *os.File) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}

// CanColor reports whether colour escapes written to f are drawn as
// colour. A Windows console draws them only after the program turns on its
// escape processing, which this package does not do, so: never.
func CanColor(*os.File) bool { return false }
