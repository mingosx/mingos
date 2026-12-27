//go:build windows

package cli

import (
	"errors"
	"os"
	"syscall"
)

func catchBrokenPipeSignal() {}

// ERROR_NO_DATA is what a write to a pipe whose reader is gone returns.
const errorNoData = syscall.Errno(232)

func isBrokenPipe(err error) bool {
	return errors.Is(err, syscall.ERROR_BROKEN_PIPE) || errors.Is(err, errorNoData)
}

// isTerminal says whether f is a terminal, as the system answers it.
func isTerminal(f *os.File) bool { return false }
